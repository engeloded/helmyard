package daemon

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func TestWhichTemporarySessionsLookDone(t *testing.T) {
	t1 := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	finished := func(id string) watcher.Ask { return watcher.Ask{SessionID: id, Asks: marker.Message} }
	session := store.Session{ID: "a", Harness: store.HarnessClaude, State: store.StateRunning, Temporary: true}
	codex := session
	codex.Harness = store.HarnessCodex
	child := store.Session{ID: "b", Harness: store.HarnessCodex, State: store.StateRunning, ParentSessionID: "a"}
	normal, shell := session, child
	normal.Temporary = false
	shell.Harness = store.HarnessShell
	for name, tc := range map[string]struct {
		rows []store.Session
		snap watcher.Snapshot
		want bool
	}{
		"its turn finished":      {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, true},
		"it is a normal one":     {[]store.Session{normal}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, false},
		"it works":               {[]store.Session{session}, watcher.Snapshot{}, false},
		"it asks as well":        {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a"), {SessionID: "a", Asks: marker.Question}}}, false},
		"a limit stopped it":     {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Paused: map[string]harness.Limit{"a": {}}}, false},
		"its background works":   {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Background: map[string]time.Time{"a": {}}}, false},
		"a command for 59 min":   {[]store.Session{session}, watcher.Snapshot{At: t1, Background: map[string]time.Time{"a": t1.Add(-59 * time.Minute)}}, false},
		"a command for 61 min":   {[]store.Session{session}, watcher.Snapshot{At: t1, Background: map[string]time.Time{"a": t1.Add(-61 * time.Minute)}}, true},
		"a Codex in a long turn": {[]store.Session{codex}, watcher.Snapshot{At: t1, Background: map[string]time.Time{"a": t1.Add(-2 * time.Hour)}}, false},
		"a Codex left a command": {[]store.Session{codex}, watcher.Snapshot{At: t1, Asks: []watcher.Ask{finished("a")}, Background: map[string]time.Time{"a": t1.Add(-2 * time.Hour)}}, true},
		"a subagent for long":    {[]store.Session{session}, watcher.Snapshot{At: t1, Asks: []watcher.Ask{finished("a")}, Background: map[string]time.Time{"a": {}}}, false},
		"a command, but it asks": {[]store.Session{session}, watcher.Snapshot{At: t1, Asks: []watcher.Ask{{SessionID: "a", Asks: marker.Question}}, Background: map[string]time.Time{"a": t1.Add(-2 * time.Hour)}}, false},
		"its agent has ended":    {[]store.Session{session}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Ended: map[string]bool{"a": true}}, false},
		"its helper works":       {[]store.Session{session, child}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, false},
		"its helper is done":     {[]store.Session{session, child}, watcher.Snapshot{Asks: []watcher.Ask{finished("a"), finished("b")}}, true},
		"its helper has ended":   {[]store.Session{session, child}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}, Ended: map[string]bool{"b": true}}, true},
		"it has a shell":         {[]store.Session{session, shell}, watcher.Snapshot{Asks: []watcher.Ask{finished("a")}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := slices.Contains(temporaryDone(tc.rows, tc.snap), "a"); got != tc.want {
				t.Errorf("done %v, want %v", got, tc.want)
			}
		})
	}
}

// The daemon itself stops it: from the command line to the end of the agent, and back.
func TestTheDaemonStopsATemporarySession(t *testing.T) {
	every, idle := temporaryEvery, temporaryIdle
	t.Cleanup(func() { temporaryEvery, temporaryIdle = every, idle })
	temporaryEvery, temporaryIdle = 20*time.Millisecond, 100*time.Millisecond

	goEnv := os.Environ() // before the rig moves the home, where Go keeps its caches
	r := newRig(t)
	u := &user{rig: r, program: buildProgram(t, r, goEnv)}
	u.cli("hooks", "install", "--claude-settings", filepath.Join(r.dir, ".claude", "settings.json"),
		"--codex-hooks", filepath.Join(r.dir, ".codex", "hooks.json"))
	u.daemon, _ = r.serve()
	launch := func(args ...string) string {
		before := len(r.starts())
		id, _, _ := strings.Cut(u.cli(append([]string{"launch", "--agent", "wrapped"}, args...)...), "\n")
		r.waitFor("the agent", func() bool { return len(r.starts()) == before+1 })
		return id
	}
	goesOn := func(id, why string) {
		t.Helper()
		time.Sleep(20 * temporaryEvery)
		if state := u.session(id).State; state != store.StateRunning {
			t.Fatalf("%s, and the session is %s", why, state)
		}
	}
	waits := func(id string, kind marker.Kind) bool {
		return slices.ContainsFunc(u.daemon.Waits(), func(w notifier.Wait) bool { return w.LedgerID == id && w.Asks == kind })
	}
	looksDone := func(id string) {
		t.Helper()
		r.waitFor("the watcher to see its end", func() bool { return slices.Contains(u.daemon.temporaries.get(), id) })
	}

	normal := launch("--", "hello")
	u.typeIn(normal, "finish")
	r.waitFor("the end of its turn", func() bool { return waits(normal, marker.Message) })
	id := launch("--temporary", "--", "hello")
	agent := r.starts()[1]
	u.typeIn(id, "ask")
	r.waitFor("the question", func() bool { return waits(id, marker.Question) })
	goesOn(id, "it asks something")
	u.typeIn(id, "answer")
	u.typeIn(id, "finish queued")
	looksDone(id)
	goesOn(id, "a message is queued")
	u.typeIn(id, "finish") // the turn that read it
	r.waitFor("the stop", func() bool { return u.session(id).State == store.StateDead })
	r.waitFor("the end of the agent", func() bool { return !alive(agent.PID) })
	signals, _, err := u.daemon.Store().Signals(context.Background(), store.SignalFilter{Limit: 100})
	r.check(err)
	if !slices.ContainsFunc(signals, func(s store.Signal) bool {
		return s.SessionID == id && s.Kind == store.SignalStopped && s.Reason == "temporary_done"
	}) {
		t.Errorf("nobody was told why: %+v", signals)
	}
	goesOn(normal, "it is a normal one")

	u.cli("resume", id)
	r.waitFor("the agent again", func() bool { return len(r.starts()) == 3 })
	if again := r.starts()[2]; again.Conversation != agent.Conversation {
		t.Errorf("resumed %s, want %s", again.Conversation, agent.Conversation)
	}
	u.typeIn(id, "finish")
	r.waitFor("the end of its turn", func() bool { return waits(id, marker.Message) })
	goesOn(id, "it was resumed")
}
