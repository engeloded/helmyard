package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

var runningClaude = store.Session{ID: "s", Harness: store.HarnessClaude, State: store.StateRunning, ConversationID: "c"}

func TestActivityOf(t *testing.T) {
	shell := store.Session{Harness: store.HarnessShell, State: store.StateRunning}
	stopping := runningClaude
	stopping.State = store.StateStopping
	for name, c := range map[string]struct {
		in   standing
		want watcher.Activity
	}{
		"not running":             {standing{row: stopping, asked: true}, ""},
		"a shell":                 {standing{row: shell, agent: watcher.Working}, ""},
		"agent ended":             {standing{row: runningClaude, ended: true, finished: true}, ""},
		"a question":              {standing{row: runningClaude, asked: true, finished: true, agent: watcher.Working}, watcher.NeedsYou},
		"a question while paused": {standing{row: runningClaude, asked: true, paused: true}, watcher.NeedsYou},
		"paused":                  {standing{row: runningClaude, paused: true, agent: watcher.Working}, watcher.Idle},
		"finished":                {standing{row: runningClaude, finished: true}, watcher.Finished},
		"finished, work runs":     {standing{row: runningClaude, finished: true, background: true}, watcher.Working},
		"seen, work runs":         {standing{row: runningClaude, finished: true, seen: true, background: true}, watcher.Working},
		"paused, work runs":       {standing{row: runningClaude, paused: true, background: true}, watcher.Idle},
		"a question, work runs":   {standing{row: runningClaude, asked: true, background: true}, watcher.NeedsYou},
		"finished and seen":       {standing{row: runningClaude, finished: true, seen: true, agent: watcher.Working}, watcher.Idle},
		"work in the background":  {standing{row: runningClaude, background: true, agent: watcher.Idle}, watcher.Working},
		"what the agent says":     {standing{row: runningClaude, agent: watcher.Idle}, watcher.Idle},
		"nobody can tell":         {standing{row: runningClaude}, ""},
	} {
		if got := activityOf(c.in); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Beside what was left running, it is told whether a turn runs.
func TestWhichSessionsWorkOnlyByWhatTheyLeft(t *testing.T) {
	for status, want := range map[string]bool{"idle": true, "shell": true, "busy": false} {
		r := newActivityRig("")
		r.procs["c"] = harness.ClaudeProcess{Status: status}
		r.a.look([]store.Session{runningClaude}, []store.Run{{}}, watcher.Snapshot{Background: map[string]time.Time{"s": {}}}, nil)
		if now, left := r.a.now()["s"], r.a.leftNow()["s"]; now != watcher.Working || left != want {
			t.Errorf("%s: %q, left running %v", status, now, left)
		}
	}
}

func TestClaudeSays(t *testing.T) {
	for name, c := range map[string]struct {
		p    harness.ClaudeProcess
		want watcher.Activity
	}{
		"busy":       {harness.ClaudeProcess{Status: "busy"}, watcher.Working},
		"idle":       {harness.ClaudeProcess{Status: "idle"}, watcher.Idle},
		"shell":      {harness.ClaudeProcess{Status: "shell"}, watcher.Working},
		"a menu":     {harness.ClaudeProcess{Status: "waiting", WaitingFor: "dialog open"}, watcher.Idle},
		"permission": {harness.ClaudeProcess{Status: "waiting", WaitingFor: "permission prompt"}, ""},
		"input":      {harness.ClaudeProcess{Status: "waiting", WaitingFor: "input needed"}, ""},
		"new":        {harness.ClaudeProcess{Status: "later"}, ""},
		"none":       {harness.ClaudeProcess{}, ""},
	} {
		if got := claudeSays(c.p); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

type activityRig struct {
	a     *activities
	procs map[string]harness.ClaudeProcess
	reads int
	at    time.Time
}

func newActivityRig(path string) *activityRig {
	r := &activityRig{at: time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), procs: map[string]harness.ClaudeProcess{}}
	r.a = newActivities(func(store.Session) string { return "dir" }, func(store.Session) (string, error) { return path, nil })
	r.a.claudeNow = func(string) map[string]harness.ClaudeProcess { return r.procs }
	r.a.codexTurn = func(p string) (bool, time.Time, bool) { r.reads++; return chat.CodexTurn(p) }
	return r
}

func (r *activityRig) look(row store.Session, run store.Run, asks []watcher.Ask, seen map[string]store.SeenTurn) (watcher.Snapshot, watcher.Activity) {
	snap := r.a.look([]store.Session{row}, []store.Run{run}, watcher.Snapshot{At: r.at, Asks: asks}, seen)
	return snap, r.a.now()[row.ID]
}

func TestWhatNothingTellsIsHeldForAWhile(t *testing.T) {
	r := newActivityRig("")
	says := func(status string, after time.Duration, want watcher.Activity) {
		t.Helper()
		r.at = r.at.Add(after)
		r.procs["c"] = harness.ClaudeProcess{Status: status}
		if _, got := r.look(runningClaude, store.Run{}, nil, nil); got != want {
			t.Fatalf("%q after %s: %q, want %q", status, after, got, want)
		}
	}
	says("later", 0, watcher.Working) // nothing before it
	says("later", holdActivity, "")
	says("later", time.Minute, "")
	says("idle", time.Second, watcher.Idle)
	says("waiting", time.Second, watcher.Idle)
	says("waiting", holdActivity-time.Second, watcher.Idle)
	says("waiting", time.Second, "")
	says("busy", time.Second, watcher.Working)
	// After a question nothing is left to answer, so it is not held as one.
	r.look(runningClaude, store.Run{}, []watcher.Ask{{SessionID: "s", Asks: marker.Dialog}}, nil)
	says("waiting", time.Second, watcher.Working)
}

func TestWhatWasSeenIsDroppedAndIdle(t *testing.T) {
	r := newActivityRig("")
	ended := r.at.Add(-time.Minute)
	finished := watcher.Ask{SessionID: "s", Conversation: "c", Asks: marker.Message, TurnEnd: ended}
	outside := watcher.Ask{Conversation: "x", Asks: marker.Message, TurnEnd: ended}
	seen := func(conversation string, at time.Time) map[string]store.SeenTurn {
		return map[string]store.SeenTurn{"s": {ConversationID: conversation, TurnEndedAt: at}}
	}
	for name, c := range map[string]struct {
		ask  watcher.Ask
		seen map[string]store.SeenTurn
		left int
		want watcher.Activity
	}{
		"not seen":             {finished, nil, 2, watcher.Finished},
		"seen":                 {finished, seen("c", ended), 1, watcher.Idle},
		"an earlier turn seen": {finished, seen("c", ended.Add(-time.Second)), 2, watcher.Finished},
		"another conversation": {finished, seen("old", ended), 2, watcher.Finished},
		"interrupted":          {watcher.Ask{SessionID: "s", Conversation: "c", Asks: marker.Message, Stopped: true}, nil, 1, watcher.Idle},
	} {
		asks := []watcher.Ask{c.ask, outside}
		snap, got := r.look(runningClaude, store.Run{}, asks, c.seen)
		if len(snap.Asks) != c.left || got != c.want || len(asks) != 2 {
			t.Errorf("%s: %+v, %q", name, snap.Asks, got)
		}
	}
}

func TestACodexTurnRunsOnlyInThisRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	write := func(kind string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(`{"timestamp":"2030-01-02T03:00:00Z","type":"event_msg","payload":{"type":"`+kind+`"}}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	row := runningClaude
	row.Harness = store.HarnessCodex
	began := time.Date(2030, 1, 2, 3, 0, 0, 0, time.UTC)
	r := newActivityRig(path)
	write("task_started")
	if _, got := r.look(row, store.Run{StartedAt: began.Add(-time.Second)}, nil, nil); got != watcher.Working {
		t.Fatalf("started in this run: %q", got)
	}
	if _, got := r.look(row, store.Run{StartedAt: began.Add(time.Second)}, nil, nil); got != watcher.Idle {
		t.Fatalf("killed in a turn and resumed: %q", got)
	}
	if r.reads != 1 {
		t.Fatalf("an unchanged file was read %d times", r.reads)
	}
	write("task_complete")
	if _, got := r.look(row, store.Run{StartedAt: began}, nil, nil); got != watcher.Idle || r.reads != 2 {
		t.Fatalf("complete: %q after %d reads", got, r.reads)
	}
	row.ConversationID = ""
	if _, got := r.look(row, store.Run{}, nil, nil); got != watcher.Idle {
		t.Fatalf("no conversation yet: %q", got)
	}
}

// What is kept for a while is not known, and the page is told so: it then lets every key
// through.
func TestWhatIsHeldIsMarked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	r := newActivityRig(path)
	row := runningClaude
	row.Harness = store.HarnessCodex
	write := func() {
		t.Helper()
		line := `{"timestamp":"2030-01-02T03:00:00Z","type":"event_msg","payload":{"type":"task_complete"}}` + "\n"
		if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	look := func(want watcher.Activity, held bool) {
		t.Helper()
		if _, got := r.look(row, store.Run{}, nil, nil); got != want || r.a.heldNow()[row.ID] != held {
			t.Errorf("%q, held %t", got, r.a.heldNow()[row.ID])
		}
	}
	write()
	look(watcher.Idle, false)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	look(watcher.Idle, true)
	look(watcher.Idle, true)
	write()
	look(watcher.Idle, false)
}

// Finding a conversation's file means to look through all days, so that is done only when it goes on in another.
func TestTheFileOfACodexIsFoundOnce(t *testing.T) {
	root, searched := t.TempDir(), 0
	const id, part = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	write := func(day, name string) string {
		path := filepath.Join(root, "2026", "12", day, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	a := activities{transcript: func(row store.Session) (string, error) {
		searched++
		return harness.CodexRollout(root, row.ConversationID)
	}}
	row, was := store.Session{ConversationID: id}, ""
	finds := func(what, want string, searches int) {
		t.Helper()
		path, err := a.codexPath(row, was)
		if err != nil || path != want || searched != searches {
			t.Errorf("%s: %q after %d searches, %v", what, path, searched, err)
		}
		was = path
	}
	finds("before its first turn", "", 1)
	first := write("01", "rollout-2026-12-01T10-00-00-"+id+".jsonl")
	finds("at first", first, 2)
	finds("again", first, 2)
	next := write("02", "rollout-2026-12-02T10-00-00-"+id+"_"+part+".jsonl")
	finds("after going back", next, 3)
	finds("and again", next, 3)
	if err := os.Remove(next); err != nil {
		t.Fatal(err)
	}
	finds("when it is gone", first, 4)
}

func TestACodexWithoutAFileIsNotLookedForAtEveryLook(t *testing.T) {
	r := newActivityRig("")
	searched := 0
	var fails error
	r.a.transcript = func(store.Session) (string, error) { searched++; return "", fails }
	row := runningClaude
	row.Harness = store.HarnessCodex
	look := func(after time.Duration, want int, what string) {
		t.Helper()
		r.at = r.at.Add(after)
		if r.look(row, store.Run{}, nil, nil); searched != want {
			t.Errorf("%s: %d searches, want %d", what, searched, want)
		}
	}
	look(0, 1, "at first")
	look(150*time.Millisecond, 1, "soon after")
	look(time.Second, 2, "a second later")
	fails = errors.New("no")
	look(time.Second, 3, "when it fails")
	look(150*time.Millisecond, 3, "soon after that")
}

func TestAMarkedSessionIsFinishedOnceItIsIdle(t *testing.T) {
	r := newActivityRig("")
	row := runningClaude
	mark := r.at.Add(-time.Minute)
	seen := map[string]store.SeenTurn{row.ID: {ConversationID: row.ConversationID, TurnEndedAt: mark, Unread: true}}
	turn := func(at time.Time, change ...func(*watcher.Ask)) []watcher.Ask {
		ask := watcher.Ask{SessionID: row.ID, Conversation: row.ConversationID, Asks: marker.Message, TurnEnd: at, Prompt: "Done."}
		for _, c := range change {
			c(&ask)
		}
		return []watcher.Ask{ask}
	}
	check := func(name, status string, asks []watcher.Ask, want watcher.Activity, marked bool, prompt string) {
		t.Helper()
		r.at = r.at.Add(time.Second)
		r.procs[row.ConversationID] = harness.ClaudeProcess{Status: status}
		snap, got := r.look(row, store.Run{}, asks, seen)
		again := len(snap.Asks) == 1 && snap.Asks[0].ReadAgain
		if got != want || again != marked || marked && snap.Asks[0].Prompt != prompt {
			t.Errorf("%s: %+v, %q", name, snap.Asks, got)
		}
	}
	check("nothing on record", "idle", nil, watcher.Finished, true, "")
	check("its turn", "idle", turn(mark.Add(-time.Second)), watcher.Finished, true, "Done.")
	snap, _ := r.look(row, store.Run{}, turn(mark.Add(-time.Hour)), seen)
	if got := snap.Asks[0]; !got.Since.Equal(mark.Add(-time.Hour)) || !got.TurnEnd.Equal(mark) || got.ID != mark.UTC().Format(time.RFC3339Nano) {
		t.Errorf("since the turn, named by the mark: %+v", got)
	}
	check("interrupted", "idle", turn(mark.Add(time.Second), func(a *watcher.Ask) { a.Stopped = true }), watcher.Finished, true, "")
	check("a newer turn", "idle", turn(mark.Add(time.Second)), watcher.Finished, false, "")
	check("working", "busy", nil, watcher.Working, false, "")
	// What is held of a mark is no finished turn of its own.
	check("marked again", "idle", nil, watcher.Finished, true, "")
	check("not told for a moment", "later", nil, watcher.Finished, true, "")
	seen = nil
	check("cleared while not told", "later", nil, watcher.Idle, false, "")
	seen = map[string]store.SeenTurn{row.ID: {ConversationID: "another", TurnEndedAt: mark, Unread: true}}
	check("another conversation", "idle", nil, watcher.Idle, false, "")
}
