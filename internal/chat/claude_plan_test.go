package chat

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// planTalk is a conversation of a Claude whose own directory is home.
type planTalk struct {
	t    *testing.T
	home string
	file File
}

func newPlanTalk(t *testing.T) planTalk {
	t.Helper()
	home := t.TempDir()
	talk := planTalk{t, home, File{ID: "c1", Path: filepath.Join(home, "projects", "-shop", "c1.jsonl"), Format: runtime.TranscriptFormatClaude}}
	if err := errors.Join(os.MkdirAll(filepath.Dir(talk.file.Path), 0o700), os.Mkdir(talk.plan(""), 0o700), os.WriteFile(talk.file.Path, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	return talk
}

func (p planTalk) plan(name string) string { return filepath.Join(p.home, "plans", name) }

func (p planTalk) write(name, text string) {
	p.t.Helper()
	if err := os.WriteFile(p.plan(name), []byte(text), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p planTalk) says(lines ...string) {
	p.t.Helper()
	f, err := os.OpenFile(p.file.Path, os.O_APPEND|os.O_WRONLY, 0)
	if err == nil {
		_, err = f.WriteString(strings.Join(lines, "\n") + "\n")
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		p.t.Fatal(err)
	}
}

func (p planTalk) proposed() Proposal {
	p.t.Helper()
	got, err := Proposed(p.file)
	if err != nil {
		p.t.Fatal(err)
	}
	return got
}

func (p planTalk) mode(kind, name string, subagent bool) string {
	raw, err := json.Marshal(map[string]any{"type": "attachment", "attachment": map[string]any{"type": kind, "isSubAgent": subagent, "planFilePath": name}})
	if err != nil {
		p.t.Fatal(err)
	}
	return string(raw)
}

const (
	planAsked   = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"ExitPlanMode","input":{}}]}}`
	otherAsked  = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"ok"}}]}}`
	planRefused = `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"The user doesn't want to proceed with this tool use. The tool use was rejected."}]}}`
)

func sentBack(call, words string) string {
	return `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + call + `","is_error":true,"content":"The user doesn't want to proceed with this tool use. To tell you how to proceed, the user said:\n` + words + `\n\nNote: The user's next message may contain a correction or preference."}]}}`
}

func TestProposedByClaude(t *testing.T) {
	talk := newPlanTalk(t)
	if got := talk.proposed(); got != (Proposal{}) {
		t.Errorf("before there is a plan: %+v", got)
	}
	talk.says(talk.mode("plan_mode", talk.plan("a.md"), false))
	if got := talk.proposed(); got != (Proposal{}) {
		t.Errorf("before the file is there: %+v", got)
	}
	talk.write("a.md", "# A\n\nOne | two\n")
	talk.write("sub.md", "# A subagent's")
	talk.says(talk.mode("plan_mode", talk.plan("sub.md"), true), strings.Replace(talk.mode("plan_mode", talk.plan("sub.md"), false), "{", `{"isSidechain":true,`, 1),
		`{"type":"user","message":{"content":"plan_mode with \"planFilePath\":\"/x\""}}`)
	first := talk.proposed()
	if first.Text != "# A\n\nOne | two\n" || first.File != talk.plan("a.md") || first.ID == "" || first.Cut {
		t.Fatalf("got %+v", first)
	}

	talk.says(planAsked, otherAsked, strings.Repeat("x", 3*searchChunk), `{"type":"us`)
	if got := talk.proposed(); got != first {
		t.Errorf("while the dialog is open: %+v", got)
	}
	talk.write("a.md", "# A\n\nOne, two\n")
	if got := talk.proposed(); got.ID == first.ID || got.Text == first.Text {
		t.Errorf("with another sign in it: %+v", got)
	}
	talk.write("a.md", first.Text)
	if got := talk.proposed(); got != first {
		t.Errorf("as it was: %+v", got)
	}

	// The same text can be asked about again. That is another request.
	ids := map[string]bool{first.ID: true}
	for name, line := range map[string]string{"refused": planRefused, "approved": talk.mode("plan_mode_exit", talk.plan("a.md"), false), "plan mode again": talk.mode("plan_mode", talk.plan("a.md"), false)} {
		talk.says("", line)
		got := talk.proposed()
		if got.Text != first.Text || ids[got.ID] {
			t.Errorf("%s: %+v", name, got)
		}
		ids[got.ID] = true
	}
	talk.write("b.md", "# B")
	talk.says(talk.mode("plan_mode", talk.plan("b.md"), false))
	if got := talk.proposed(); got.Text != "# B" {
		t.Errorf("the next file: %+v", got)
	}
}

func TestProposedByClaudeOnlyFromItsFolder(t *testing.T) {
	for name, file := range map[string]func(talk planTalk) (string, error){
		"outside": func(talk planTalk) (string, error) {
			path := filepath.Join(talk.home, "secret.md")
			return path, os.WriteFile(path, []byte("no"), 0o600)
		},
		"out by dots": func(talk planTalk) (string, error) {
			return talk.plan("") + "/../secret.md", os.WriteFile(filepath.Join(talk.home, "secret.md"), []byte("no"), 0o600)
		},
		"a link": func(talk planTalk) (string, error) {
			path := filepath.Join(talk.home, "secret.md")
			return talk.plan("a.md"), errors.Join(os.WriteFile(path, []byte("no"), 0o600), os.Symlink(path, talk.plan("a.md")))
		},
		"a pipe": func(talk planTalk) (string, error) {
			return talk.plan("a.md"), syscall.Mkfifo(talk.plan("a.md"), 0o600)
		},
		"a directory": func(talk planTalk) (string, error) { return talk.plan("a.md"), os.Mkdir(talk.plan("a.md"), 0o700) },
		"relative":    func(planTalk) (string, error) { return "plans/a.md", nil },
		"too long": func(talk planTalk) (string, error) {
			return talk.plan("a.md"), os.WriteFile(talk.plan("a.md"), []byte(strings.Repeat("x", maxPlanFile+1)), 0o600)
		},
		"no text": func(talk planTalk) (string, error) {
			return talk.plan("a.md"), os.WriteFile(talk.plan("a.md"), []byte{0xff, 0xfe}, 0o600)
		},
		"empty": func(talk planTalk) (string, error) {
			return talk.plan("a.md"), os.WriteFile(talk.plan("a.md"), []byte("\n"), 0o600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			talk := newPlanTalk(t)
			path, err := file(talk)
			if err != nil {
				t.Fatal(err)
			}
			talk.says(talk.mode("plan_mode", path, false))
			if got := talk.proposed(); got != (Proposal{}) {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestSentBack(t *testing.T) {
	talk := newPlanTalk(t)
	talk.says(sentBack("t1", "ok"), planAsked)
	info, err := os.Stat(talk.file.Path)
	if err != nil {
		t.Fatal(err)
	}
	has := func(words string) bool {
		t.Helper()
		ok, err := SentBack(talk.file, info.Size(), words)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	talk.says(otherAsked, `{"type":"user","ok":"ok","message":{"content":"ok"}}`, sentBack("t2", "ok"), planRefused, sentBack("t1", "that is ok"))
	if has("ok") {
		t.Error("found in what is no answer to the plan, or in an earlier one")
	}
	talk.says(sentBack("t1", "ok"), sentBack("t1", `Use \"bricks\",\nnot wood`), sentBack("t1", `\ud83d\udc4d`))
	for words, want := range map[string]bool{"ok": true, `Use "bricks", not wood`: true, "👍": true, "bricks": false, "": false} {
		if has(words) != want {
			t.Errorf("%q: %t", words, !want)
		}
	}
}

func TestAnswerToClaudesPlan(t *testing.T) {
	const at = "2026-01-01T12:00:00Z"
	before, after := time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 13, 0, 0, 0, time.UTC)
	timed := func(line string) string { return strings.Replace(line, "{", `{"timestamp":"`+at+`",`, 1) }
	approved := timed(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"User has approved your plan."}]}}`)
	hook := `{"type":"attachment","attachment":{"type":"hook_success","toolUseID":"t1"}}`
	other := timed(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","is_error":true,"content":"` + claudeRefused + `"}]}}`)
	for name, tc := range map[string]struct {
		lines   []string // MODE and LEFT stand for the start and the end of plan mode
		written time.Time
		want    PlanAnswer
	}{
		"asked for":                         {[]string{planAsked}, before, PlanOpen},
		"asked for, not in the transcript":  {nil, before, PlanOpen},
		"refused":                           {[]string{planAsked, timed(planRefused)}, before, PlanAnswered},
		"approved":                          {[]string{planAsked, approved}, before, PlanAnswered},
		"approved, with a hook after it":    {[]string{planAsked, approved, hook}, before, PlanAnswered},
		"plan mode ended":                   {[]string{planAsked, approved, "LEFT"}, before, PlanAnswered},
		"something else was refused":        {[]string{other, planAsked, hook, other}, before, PlanOpen},
		"written anew after a refusal":      {[]string{planAsked, timed(planRefused)}, after, PlanOpen},
		"asked for again":                   {[]string{planAsked, timed(planRefused), strings.Replace(planAsked, "t1", "t3", 1)}, before, PlanOpen},
		"plan mode goes on after a refusal": {[]string{planAsked, timed(planRefused), "MODE"}, before, PlanAnswerUnknown},
		"plan mode starts again":            {[]string{planAsked, approved, "LEFT", "MODE"}, before, PlanAnswerUnknown},
		"refused, nobody knows when":        {[]string{planAsked, planRefused}, before, PlanAnswerUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			talk := newPlanTalk(t)
			talk.write("a.md", "# A")
			if err := os.Chtimes(talk.plan("a.md"), tc.written, tc.written); err != nil {
				t.Fatal(err)
			}
			mode := talk.mode("plan_mode", talk.plan("a.md"), false)
			talk.says(mode)
			for _, line := range tc.lines {
				switch line {
				case "MODE":
					line = mode
				case "LEFT":
					line = timed(talk.mode("plan_mode_exit", talk.plan("a.md"), false))
				}
				talk.says(line)
			}
			if got, err := AnswerTo(talk.file, talk.proposed()); err != nil || got != tc.want {
				t.Fatalf("got %d, %v", got, err)
			}
		})
	}
}
