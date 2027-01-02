package marker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

type hookRig struct {
	t    *testing.T
	dir  string
	opts Options
	now  time.Time
}

func newHookRig(t *testing.T) *hookRig {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &hookRig{t: t, dir: dir, now: time.Date(2026, 12, 1, 10, 0, 0, 123456789, time.UTC)}
	r.opts = Options{DataDir: filepath.Join(dir, "data"), SessionID: "row-1", ConfigDir: filepath.Join(dir, "cfg"),
		Now: func() time.Time { return r.now }}
	return r
}

func (r *hookRig) report(h store.Harness, payload map[string]any) {
	r.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := Report(h, raw, r.opts); err != nil {
		r.t.Fatal(err)
	}
}

func (r *hookRig) markers() []Marker {
	r.t.Helper()
	list, bad := List(Dir(r.opts.DataDir))
	if bad != 0 {
		r.t.Fatalf("%d unparseable markers", bad)
	}
	return list
}

func (r *hookRig) one() Marker {
	r.t.Helper()
	list := r.markers()
	if len(list) != 1 {
		r.t.Fatalf("markers = %+v", list)
	}
	return list[0]
}

func claude(event string, more map[string]any) map[string]any {
	p := map[string]any{"session_id": "conv-1", "cwd": "/work", "transcript_path": "/t.jsonl", "hook_event_name": event}
	for k, v := range more {
		p[k] = v
	}
	return p
}

func ask(id string, questions ...string) map[string]any {
	var list []any
	for _, q := range questions {
		list = append(list, map[string]any{"question": q})
	}
	return claude("PreToolUse", map[string]any{"tool_name": "AskUserQuestion", "tool_use_id": id, "tool_input": map[string]any{"questions": list}})
}

func notice(kind, message string) map[string]any {
	return claude("Notification", map[string]any{"notification_type": kind, "message": message})
}

func TestQuestionMarker(t *testing.T) {
	r := newHookRig(t)
	r.report(store.HarnessClaude, ask("toolu_1", "Merge now?", "Which one?"))
	m := r.one()
	if m.Asks != Question || m.Prompt != "Merge now? | Which one?" || m.ID != "toolu_1" || m.SessionID != "row-1" ||
		m.ConfigDir != r.opts.ConfigDir || m.Transcript != "/t.jsonl" || !m.WrittenAt.Equal(r.now) {
		t.Fatalf("marker = %+v", m)
	}
	info, err := os.Stat(filepath.Join(Dir(r.opts.DataDir), "conv-1.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("marker file", info, err)
	}
}

func TestNoticesCarryTheQuestionAndStopClearsIt(t *testing.T) {
	r := newHookRig(t)
	r.report(store.HarnessClaude, ask("toolu_1", "Merge now?"))
	asked := r.now
	r.now = r.now.Add(5 * time.Second)
	r.report(store.HarnessClaude, notice("permission_prompt", "Claude needs your permission"))
	m := r.one()
	if m.Asks != Dialog || m.Ask == nil || m.Ask.ID != "toolu_1" || m.Ask.Prompt != "Merge now?" || !m.Ask.At.Equal(asked) {
		t.Fatalf("dialog = %+v %+v", m, m.Ask)
	}
	r.now = r.now.Add(time.Minute)
	r.report(store.HarnessClaude, notice("idle_prompt", "Claude is waiting"))
	if m = r.one(); m.Asks != Message || m.Ask == nil || m.Ask.ID != "toolu_1" {
		t.Fatalf("idle = %+v", m)
	}
	r.report(store.HarnessClaude, claude("Stop", nil))
	if m = r.one(); m.Asks != Message || m.Ask != nil || !m.Ended.Equal(r.now) || m.Noticed() {
		t.Fatalf("after stop = %+v", m)
	}
}

// Claude says a minute after the end of its turn that it waits. That is the same end.
func TestTheLaterNoticeKeepsWhenTheTurnEnded(t *testing.T) {
	r := newHookRig(t)
	r.report(store.HarnessClaude, notice("idle_prompt", "Claude is waiting"))
	if m := r.one(); !m.Ended.IsZero() || !m.Noticed() {
		t.Fatalf("a notice alone = %+v", m)
	}
	r.report(store.HarnessClaude, claude("Stop", nil))
	ended := r.now
	r.now = r.now.Add(time.Minute)
	r.report(store.HarnessClaude, notice("idle_prompt", "Claude is waiting"))
	if m := r.one(); m.Asks != Message || !m.Ended.Equal(ended) || !m.WrittenAt.Equal(r.now) || !m.Noticed() {
		t.Fatalf("the notice after it = %+v", m)
	}
	r.report(store.HarnessClaude, notice("permission_prompt", "Claude needs your permission"))
	if m := r.one(); !m.Ended.IsZero() {
		t.Fatalf("a dialog has the end of a turn: %+v", m)
	}
}

func TestNoticeKinds(t *testing.T) {
	for _, tc := range []struct {
		kind, message string
		want          Kind
	}{
		{"permission_prompt", "", Dialog},
		{"elicitation_dialog", "", Dialog},
		{"agent_needs_input", "", Dialog},
		{"idle_prompt", "", Message},
		{"auth_success", "Claude needs your permission", ""},
		{"", "Claude needs your permission to use Bash", Dialog},
		{"", "Claude is waiting for your input", Message},
		{"", "Logged in", ""},
	} {
		r := newHookRig(t)
		r.report(store.HarnessClaude, notice(tc.kind, tc.message))
		got := Kind("")
		if list := r.markers(); len(list) == 1 {
			got = list[0].Asks
		}
		if got != tc.want {
			t.Errorf("%q %q: %q, want %q", tc.kind, tc.message, got, tc.want)
		}
	}
}

func TestWhatIsNotReported(t *testing.T) {
	r := newHookRig(t)
	for _, payload := range []map[string]any{
		claude("PreToolUse", map[string]any{"tool_name": "Bash"}),
		claude("SessionStart", nil),
		{"session_id": "../etc", "cwd": "/work", "hook_event_name": "Stop"},
		{"session_id": strings.Repeat("a", 65), "cwd": "/work", "hook_event_name": "Stop"},
		{"cwd": "/work", "hook_event_name": "Stop"},
	} {
		r.report(store.HarnessClaude, payload)
	}
	if err := Report(store.HarnessClaude, []byte("not json"), r.opts); err == nil {
		t.Error("a broken payload passed")
	}
	if got := r.markers(); len(got) != 0 {
		t.Fatalf("markers = %+v", got)
	}
}

func TestOutsideSessionsReportOnlyBelowTheHookFolders(t *testing.T) {
	r := newHookRig(t)
	r.opts.SessionID = ""
	code := filepath.Join(r.dir, "code")
	for _, dir := range []string{filepath.Join(code, "repo"), filepath.Join(r.dir, "code-old"), r.opts.DataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(r.dir, "link")
	if err := os.Symlink(filepath.Join(code, "repo"), link); err != nil {
		t.Fatal(err)
	}
	stop := func(cwd string) bool {
		_ = os.RemoveAll(Dir(r.opts.DataDir))
		p := claude("Stop", nil)
		p["cwd"] = cwd
		r.report(store.HarnessClaude, p)
		return len(r.markers()) == 1
	}
	if stop(code) {
		t.Fatal("reported without a list of folders")
	}
	raw, err := json.Marshal(map[string]any{"folders": []string{code}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.opts.DataDir, "hooks.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for cwd, want := range map[string]bool{
		code: true, filepath.Join(code, "repo"): true, link: true,
		filepath.Join(r.dir, "code-old"): false, r.dir: false, "": false, "relative": false,
	} {
		if got := stop(cwd); got != want {
			t.Errorf("%q: reported %v", cwd, got)
		}
	}
}

func TestCodexMarkers(t *testing.T) {
	r := newHookRig(t)
	rollout := filepath.Join(r.dir, "rollout.jsonl")
	write := func(source string) {
		line := `{"type":"session_meta","payload":{"source":` + source + `}}` + "\n"
		if err := os.WriteFile(rollout, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	payload := func(event string) map[string]any {
		return map[string]any{"session_id": "conv-1", "cwd": "/work", "transcript_path": rollout, "hook_event_name": event,
			"tool_name": "shell", "tool_input": map[string]any{"command": "curl -H secret", "description": "fetch the page"}}
	}
	write(`"exec"`)
	r.report(store.HarnessCodex, payload("Stop"))
	write(`{"subagent":"x"}`)
	r.report(store.HarnessCodex, payload("Stop"))
	if len(r.markers()) != 0 {
		t.Fatal("a Codex that is not in a terminal reported")
	}
	write(`"cli"`)
	info, err := os.Stat(rollout)
	if err != nil {
		t.Fatal(err)
	}
	r.report(store.HarnessCodex, payload("Stop"))
	if m := r.one(); m.Asks != Message || m.Size != info.Size() || m.Harness != store.HarnessCodex {
		t.Fatalf("turn end = %+v", m)
	}
	r.report(store.HarnessCodex, payload("PermissionRequest"))
	m := r.one()
	if m.Asks != Dialog || m.Prompt != "Codex asks for permission to use shell: fetch the page" {
		t.Fatalf("dialog = %+v", m)
	}
	raw, err := os.ReadFile(filepath.Join(Dir(r.opts.DataDir), "conv-1.json"))
	if err != nil || strings.Contains(string(raw), "curl") {
		t.Fatal("the command is in the marker", err)
	}
	r.report(store.HarnessCodex, payload("SessionStart"))
	missing := payload("Stop")
	missing["transcript_path"] = filepath.Join(r.dir, "none")
	raw, _ = json.Marshal(missing)
	if Report(store.HarnessCodex, raw, r.opts) == nil {
		t.Error("a missing transcript passed")
	}
}

func TestListAndPrune(t *testing.T) {
	r := newHookRig(t)
	if list, bad := List(Dir(r.opts.DataDir)); len(list) != 0 || bad != 0 {
		t.Fatal("no folder", list, bad)
	}
	for _, id := range []string{"old", "kept", "new"} {
		if id == "new" {
			r.now = r.now.Add(8 * 24 * time.Hour)
		}
		p := claude("Stop", nil)
		p["session_id"] = id
		r.report(store.HarnessClaude, p)
	}
	dir := Dir(r.opts.DataDir)
	for name, content := range map[string]string{"bad.json": "{", "empty.json": "{}", ".bad.json-123": "{"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if list, bad := List(dir); len(list) != 3 || bad != 2 {
		t.Fatal(list, bad)
	}
	removed := Prune(dir, r.now, 7*24*time.Hour, func(m Marker) bool { return m.Conversation == "kept" })
	list, _ := List(dir)
	if removed != 1 || len(list) != 2 {
		t.Fatal(removed, list)
	}
}

func TestPruneKeepsAMarkerWrittenMeanwhile(t *testing.T) {
	r := newHookRig(t)
	r.report(store.HarnessClaude, claude("Stop", nil))
	later := r.now.Add(8 * 24 * time.Hour)
	removed := Prune(Dir(r.opts.DataDir), later, 7*24*time.Hour, func(Marker) bool {
		r.now = later
		r.report(store.HarnessClaude, ask("t", "Still there?"))
		return false
	})
	if removed != 0 || r.one().Asks != Question {
		t.Fatal("the fresh marker is gone", removed)
	}
}

func TestHookFromTheEnvironment(t *testing.T) {
	r := newHookRig(t)
	t.Setenv("SESSIONBAY_DATA_DIR", r.opts.DataDir)
	t.Setenv("SESSIONBAY_SESSION_ID", "row-9")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("HOME", r.dir)
	raw, _ := json.Marshal(claude("Stop", nil))
	Hook([]string{"claude"}, strings.NewReader(string(raw)))
	if m := r.one(); m.SessionID != "row-9" || m.ConfigDir != filepath.Join(r.dir, ".claude") {
		t.Fatalf("marker = %+v", m)
	}
	Hook([]string{"other"}, strings.NewReader("x"))
	Hook(nil, strings.NewReader("x"))
	Hook([]string{"claude"}, strings.NewReader("x"))
}
