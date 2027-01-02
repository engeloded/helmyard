package watcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/engeloded/sessionbay/internal/procfs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

var (
	t0  = time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	now = t0.Add(10 * time.Minute)
)

func at(offset time.Duration) string { return t0.Add(offset).Format(time.RFC3339Nano) }

// Lines in the shapes Claude Code writes them.
func said(offset time.Duration, text string) string {
	return `{"type":"assistant","timestamp":"` + at(offset) + `","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"` + text + `"}]}}`
}

func asked(offset time.Duration, id string) string {
	return `{"type":"assistant","timestamp":"` + at(offset) + `","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"AskUserQuestion"}]}}`
}

func result(offset time.Duration, id string) string {
	return `{"type":"user","timestamp":"` + at(offset) + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"ok"}]}}`
}

type rig struct {
	t        *testing.T
	dir      string
	sessions []Session
	open     map[string]int
	w        *Watcher
	// left are the sessions with work left running.
	left map[string]time.Time
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, dir: t.TempDir(), open: map[string]int{}, left: map[string]time.Time{}}
	r.sessions = []Session{{ID: "row", Conversation: "conv", RunStarted: t0.Add(-time.Hour)}}
	r.w = New(Config{
		Markers: filepath.Join(r.dir, "markers"),
		Lookup: func() harness.Lookup {
			return func(_ store.Harness, _, conv string) (int, error) { return r.open[conv], nil }
		},
		Now: func() time.Time { return now },
		Background: func(s Session) (time.Time, bool, error) {
			since, ok := r.left[s.ID]
			return since, ok, nil
		},
	})
	return r
}

func (r *rig) file(name string, lines ...string) string {
	path := filepath.Join(r.dir, name)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return path
}

func (r *rig) mark(m marker.Marker) {
	if m.Conversation == "" {
		m.Conversation = "conv"
	}
	if m.Harness == "" {
		m.Harness = store.HarnessClaude
	}
	if m.WrittenAt.IsZero() {
		m.WrittenAt = t0
	}
	m.Cwd = "/work"
	raw, err := json.Marshal(m)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.dir, "markers"), 0o700); err != nil {
		r.t.Fatal(err)
	}
	r.file(filepath.Join("markers", m.Conversation+".json"), string(raw))
}

func (r *rig) asks() []Ask { return r.w.Refresh(r.sessions).Asks }

func (r *rig) one() Ask {
	r.t.Helper()
	asks := r.asks()
	if len(asks) != 1 {
		r.t.Fatalf("asks = %+v", asks)
	}
	return asks[0]
}

func (r *rig) none(why string) {
	r.t.Helper()
	if asks := r.asks(); len(asks) != 0 {
		r.t.Fatalf("%s: asks = %+v", why, asks)
	}
}

func question(transcript, id string) marker.Marker {
	return marker.Marker{Transcript: transcript, Asks: marker.Question, ID: id, Prompt: "Merge?", SessionID: "row"}
}

func TestAQuestionWaitsUntilItsResultIsWritten(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", asked(-time.Second, "q1"), result(time.Minute, "other"))
	r.mark(question(path, "q1"))
	got := r.one()
	want := Ask{Conversation: "conv", SessionID: "row", Cwd: "/work", ID: "q1", Asks: marker.Question, Prompt: "Merge?", Since: t0}
	if got != want {
		t.Fatalf("ask = %+v", got)
	}
	// Activity alone answers nothing while the transcript holds the call.
	r.file("t.jsonl", asked(-time.Second, "q1"), said(time.Minute, "still here"))
	r.one()
	r.file("t.jsonl", asked(-time.Second, "q1"), said(time.Minute, "still here"), result(2*time.Minute, "q1"))
	r.none("answered")
}

func TestQuestionsWithoutAMatchingCall(t *testing.T) {
	r := newRig(t)
	for name, tc := range map[string]struct {
		id    string
		lines []string
		open  bool
	}{
		"call not written yet":       {"q1", []string{said(-time.Minute, "hm")}, true},
		"session moved past":         {"q1", []string{said(time.Minute, "done")}, false},
		"a later question":           {"q1", []string{asked(-time.Second, "q1"), asked(time.Minute, "q2")}, false},
		"no id, unanswered":          {"", []string{asked(-time.Second, "q1")}, true},
		"no id, answered":            {"", []string{asked(-time.Second, "q1"), result(time.Second, "q1")}, false},
		"no id, an older one answer": {"", []string{asked(-time.Hour, "q0"), result(-time.Hour, "q0")}, true},
		"no id, later activity":      {"", []string{said(time.Minute, "done")}, false},
	} {
		r.mark(question(r.file(name+".jsonl", tc.lines...), tc.id))
		if got := len(r.asks()) == 1; got != tc.open {
			t.Errorf("%s: open %v", name, got)
		}
	}
	r.mark(question(filepath.Join(r.dir, "missing.jsonl"), "q1"))
	if got := r.one(); got.ID != "q1" {
		t.Fatal("an unreadable transcript answers nothing", got)
	}
}

func TestDialogsAndTurnEndsLastUntilLaterActivity(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", said(-time.Minute, "I need the **token**."))
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message, Prompt: "Claude is waiting"})
	got := r.one()
	if got.Asks != marker.Message || got.Prompt != "I need the **token**." || got.ID != at(0) {
		t.Fatalf("turn end = %+v", got)
	}
	r.mark(marker.Marker{Transcript: path, Asks: marker.Dialog, Prompt: "Claude needs your permission"})
	if got = r.one(); got.Asks != marker.Dialog || got.Prompt != "Claude needs your permission" {
		t.Fatalf("dialog = %+v", got)
	}
	r.file("t.jsonl", said(-time.Minute, "I need the **token**."), result(time.Minute, "b1"))
	r.none("the session went on")
	r.mark(marker.Marker{Transcript: path})
	r.none("a stop asks nothing")
}

func TestANoticeKeepsTheQuestion(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", asked(-time.Second, "q1"))
	m := marker.Marker{Transcript: path, Asks: marker.Dialog, Prompt: "permission", WrittenAt: t0.Add(5 * time.Second),
		Ask: &marker.Asked{ID: "q1", Prompt: "Merge?", At: t0}}
	r.mark(m)
	if got := r.one(); got.Asks != marker.Question || got.ID != "q1" || got.Prompt != "Merge?" || !got.Since.Equal(t0) {
		t.Fatalf("ask = %+v", got)
	}
	// Answered, and then idle: the turn end counts.
	r.file("t.jsonl", asked(-time.Second, "q1"), result(time.Second, "q1"), said(2*time.Second, "ok"))
	m.Asks, m.WrittenAt = marker.Message, t0.Add(time.Minute)
	r.mark(m)
	if got := r.one(); got.Asks != marker.Message {
		t.Fatalf("ask = %+v", got)
	}
}

func TestWhichSessionAMarkerSpeaksFor(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", said(-time.Minute, "x"))
	wait := func(conv, session string) marker.Marker {
		return marker.Marker{Conversation: conv, SessionID: session, Transcript: path, Asks: marker.Dialog}
	}
	// An agent that the session's agent started inherits its id.
	r.mark(wait("nested", "row"))
	r.open["nested"] = 4
	r.none("a nested agent")
	// After /clear the ledger is behind until the next reconcile.
	r.sessions[0].Conversation = "nested"
	if got := r.one(); got.SessionID != "row" || got.Conversation != "nested" {
		t.Fatalf("after /clear: %+v", got)
	}
	r.sessions[0].RunStarted = t0.Add(time.Second)
	r.none("a marker of an earlier run")
	r.sessions[0].RunStarted, r.sessions[0].Ended = t0.Add(-time.Hour), true
	r.none("an ended agent")

	// Outside the app only what is open counts.
	r.sessions = nil
	r.mark(wait("nested", ""))
	if got := r.one(); got.SessionID != "" {
		t.Fatalf("outside: %+v", got)
	}
	delete(r.open, "nested")
	r.none("closed")
}

// Claude is called again when its work ends, so its turn's end is no wait, with or without a marker.
// Codex is not, and its turn's end is one wait all the same.
func TestWorkLeftRunningIsTold(t *testing.T) {
	r := newRig(t)
	told := func(when string, running bool, asks int) {
		t.Helper()
		snap := r.w.Refresh(r.sessions)
		if _, ok := snap.Background["row"]; ok != running || len(snap.Asks) != asks {
			t.Fatalf("%s: %+v", when, snap)
		}
	}
	r.left["row"] = t0
	told("without a marker", true, 0)
	path := r.file("t.jsonl", said(-3*time.Hour, "waiting for it"))
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message})
	told("a turn that ended long ago", true, 0)
	r.mark(marker.Marker{Transcript: path, Asks: marker.Dialog})
	told("a dialog goes before it", true, 1)
	codex := r.file("c.jsonl", `{"type":"session_meta","payload":{}}`, `{"type":"event_msg","payload":{"type":"task_complete"}}`)
	r.mark(marker.Marker{Harness: store.HarnessCodex, Transcript: codex, Asks: marker.Message, SessionID: "row"})
	told("a Codex", true, 1)
	delete(r.left, "row")
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message})
	told("it has ended", false, 1)
	r.left["row"], r.sessions[0].Ended = t0, true
	told("an ended agent has none", false, 0)
}

func TestCodexWaits(t *testing.T) {
	r := newRig(t)
	event := func(kind string) string { return `{"type":"event_msg","payload":{"type":"` + kind + `"}}` }
	item := `{"type":"response_item","payload":{"type":"function_call_output"}}`
	for name, tc := range map[string]struct {
		asks  marker.Kind
		after []string
		waits bool
	}{
		"turn over":                 {marker.Message, []string{event("task_complete")}, true},
		"end not written yet":       {marker.Message, nil, false},
		"another hook goes on":      {marker.Message, []string{item}, false},
		"next turn":                 {marker.Message, []string{event("task_complete"), event("task_started")}, false},
		"dialog open":               {marker.Dialog, []string{event("exec_command_end")}, true},
		"dialog answered":           {marker.Dialog, []string{item}, false},
		"dialog aborted":            {marker.Dialog, []string{event("turn_aborted")}, false},
		"dialog gone with the turn": {marker.Dialog, []string{event("task_complete")}, false},
	} {
		head := `{"type":"session_meta","payload":{}}` + "\n"
		path := r.file(name+".jsonl", append([]string{strings.TrimSuffix(head, "\n")}, tc.after...)...)
		r.mark(marker.Marker{Harness: store.HarnessCodex, Transcript: path, Asks: tc.asks, Size: int64(len(head)), SessionID: "row"})
		if got := len(r.asks()) == 1; got != tc.waits {
			t.Errorf("%s: waits %v", name, got)
		}
	}
	r.mark(marker.Marker{Harness: store.HarnessCodex, Transcript: filepath.Join(r.dir, "none"), Asks: marker.Message})
	r.one()
}

func TestTheTranscriptIsFoundWhenTheHookGaveNone(t *testing.T) {
	r := newRig(t)
	r.file("unused", "")
	config := filepath.Join(r.dir, "cfg")
	if err := os.MkdirAll(filepath.Join(config, "projects", "p"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.file("cfg/projects/p/conv.jsonl", said(time.Minute, "later"))
	r.mark(marker.Marker{Asks: marker.Dialog, ConfigDir: config})
	r.none("the found transcript shows activity")
}

func TestUnparseableFilesAreCounted(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", "{broken", said(-time.Second, "x"))
	r.mark(marker.Marker{Transcript: path, Asks: marker.Dialog})
	r.file("markers/other.json", "{")
	snap := r.w.Refresh(r.sessions)
	if len(snap.Asks) != 1 || snap.Unparseable != 2 || !snap.At.Equal(now) {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestOnlyNewLinesAreRead(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", asked(-time.Second, "q1"))
	r.mark(question(path, "q1"))
	r.one()
	// A line still being written says nothing yet.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	line := result(time.Second, "q1")
	if _, err := f.WriteString(line[:10]); err != nil {
		t.Fatal(err)
	}
	r.one()
	read := r.w.cache[path].offset
	if _, err := f.WriteString(line[10:] + "\n"); err != nil {
		t.Fatal(err)
	}
	r.none("answered")
	if r.w.cache[path].offset <= read {
		t.Fatal("offset did not move")
	}
	// A shorter file is another one.
	r.file("t.jsonl", asked(-time.Second, "q1"))
	r.one()
	r.sessions = nil
	r.mark(marker.Marker{Transcript: path})
	r.asks()
	if len(r.w.cache) != 0 {
		t.Fatal("an unused transcript is still cached")
	}
}

func TestPrune(t *testing.T) {
	r := newRig(t)
	old := now.Add(-8 * 24 * time.Hour)
	for _, conv := range []string{"conv", "gone", "open"} {
		r.mark(marker.Marker{Conversation: conv, WrittenAt: old})
	}
	r.open["open"] = 1
	if got := r.w.Prune(r.sessions); got != 1 {
		t.Fatal("removed", got)
	}
}

// One pass may hold many markers of sessions outside the app, and looking through /proc for
// each of them would cost a scan per marker and second for a week.
func TestAPassLooksAtTheProcessesOnce(t *testing.T) {
	r := newRig(t)
	made := 0
	r.w.cfg.Lookup = func() harness.Lookup {
		made++
		return func(store.Harness, string, string) (int, error) { return 1, nil }
	}
	for _, conv := range []string{"out1", "out2", "out3"} {
		r.mark(marker.Marker{Conversation: conv, Asks: marker.Question, ID: "q"})
	}
	if got := r.asks(); len(got) != 3 || made != 1 {
		t.Fatalf("%d asks, %d lookups", len(got), made)
	}
	r.asks()
	if made != 2 {
		t.Fatalf("a later pass must look again: %d", made)
	}
}

func TestAMarkerOfAnEndedAppSessionIsDropped(t *testing.T) {
	r := newRig(t)
	r.open["gone-conv"] = 1
	r.mark(marker.Marker{Conversation: "gone-conv", SessionID: "gone", Asks: marker.Question, ID: "q"})
	r.none("its session has ended")
}

// Going back to an earlier message ends what the marker says, though the file it names never
// changes again.
func TestCodexWaitEndsWhenTheUserGoesBack(t *testing.T) {
	const talk, part = "01a2b272-8103-7951-81d3-c0a920abe46a", "01a2b274-9981-77d2-86f7-6a42c36d6422"
	r := newRig(t)
	day := "sessions/2026/12/26/"
	if err := os.MkdirAll(filepath.Join(r.dir, day), 0o700); err != nil {
		t.Fatal(err)
	}
	path := r.file(day+"rollout-2026-12-26T15-02-58-"+talk+".jsonl", `{"type":"event_msg","payload":{"type":"task_complete"}}`)
	r.mark(marker.Marker{Harness: store.HarnessCodex, Transcript: path, Asks: marker.Message, SessionID: "row"})
	r.one()
	at := now
	r.w.cfg.Now = func() time.Time { return at }
	r.file(day+"rollout-2026-12-26T15-05-15-"+talk+"_"+part+".jsonl", `{"type":"session_meta","payload":{}}`)
	r.one() // the folders are not looked through at every look
	at = at.Add(time.Second)
	r.none("the user went back")
}

func TestASessionThatBreaksALookLeavesTheOthers(t *testing.T) {
	r := newRig(t)
	r.sessions = append(r.sessions, Session{ID: "broken", Conversation: "a-broken", RunStarted: t0.Add(-time.Hour)})
	r.w.cfg.Screen = func(id, _ string) harness.Held {
		if id == "broken" {
			panic("the words on the screen")
		}
		return harness.HeldTaken
	}
	r.mark(marker.Marker{Conversation: "a-broken", SessionID: "broken", Asks: marker.Dialog})
	r.mark(marker.Marker{SessionID: "row", Asks: marker.Dialog})
	for range 2 { // also at the next look
		snap := r.w.Refresh(r.sessions)
		if len(snap.Asks) != 1 || snap.Asks[0].SessionID != "row" {
			t.Fatalf("asks = %+v", snap.Asks)
		}
		// It may ask something, so nothing is typed into it.
		if !snap.PendingDialogs["a-broken"] || snap.PendingDialogs["conv"] || snap.Unparseable != 1 {
			t.Errorf("held %v, %d not understood", snap.PendingDialogs, snap.Unparseable)
		}
	}
}

// What cannot be found out about a session's background work hides no question of it.
func TestAPanicOverBackgroundWorkHidesNoQuestion(t *testing.T) {
	r := newRig(t)
	path := r.file("t.jsonl", asked(-time.Second, "q1"))
	r.w.cfg.Background = func(Session) (time.Time, bool, error) { panic("made up") }
	r.mark(question(path, "q1"))
	snap := r.w.Refresh(r.sessions)
	if len(snap.Asks) != 1 || snap.Asks[0].ID != "q1" || snap.PendingDialogs["conv"] || snap.Unparseable != 1 {
		t.Errorf("a question: %+v", snap)
	}
	// Whether the turn is over is not known then.
	r.mark(marker.Marker{Transcript: path, Asks: marker.Message, WrittenAt: t0.Add(time.Second)})
	r.file("t.jsonl", said(-time.Second, "done"))
	unknown := func(why string, unparseable int) {
		t.Helper()
		snap = r.w.Refresh(r.sessions)
		if len(snap.Asks) != 0 || !snap.PendingDialogs["conv"] || !snap.Unknown["row"] || snap.Unparseable != unparseable {
			t.Errorf("%s: %+v", why, snap)
		}
	}
	unknown("the end of a turn", 1)
	r.w.cfg.Background = func(Session) (time.Time, bool, error) { return time.Time{}, false, errors.New("made up") }
	unknown("a look that fails", 0)
}

// A Claude that the app did not start says itself that it is not done.
func TestAClaudeOutsideTheAppThatIsNotDone(t *testing.T) {
	r := newRig(t)
	r.sessions, r.open["conv"] = nil, os.Getpid()
	config := filepath.Join(r.dir, "claude")
	if err := os.MkdirAll(filepath.Join(config, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	stat, err := procfs.ReadStat(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	r.mark(marker.Marker{ConfigDir: config, Transcript: r.file("t.jsonl", said(-time.Second, "done")), Asks: marker.Message})
	for status, waits := range map[string]int{"idle": 1, "busy": 0, "shell": 0} {
		body := fmt.Sprintf(`{"sessionId":"conv","procStart":%q,"status":%q}`, harness.ClaudeStart(stat.Process), status)
		if err := os.WriteFile(filepath.Join(config, "sessions", fmt.Sprintf("%d.json", os.Getpid())), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := r.asks(); len(got) != waits {
			t.Errorf("%s: %+v", status, got)
		}
	}
}
