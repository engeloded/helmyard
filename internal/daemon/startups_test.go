package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func TestStartupsAreLookedAtUntilTheInputBoxStays(t *testing.T) {
	start := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	row := store.Session{ID: "s", State: store.StateRunning, Cwd: "/w"}
	run := store.Run{ID: "r", StartedAt: start}
	trust, login := harness.StartWait{Kind: "trust", Says: "trust it?"}, harness.StartWait{Kind: "login", Says: "log in"}
	box, loggedOut := harness.StartScreen{Box: true}, harness.StartScreen{Box: true, Wait: login}
	looks := 0
	var all startups
	at := func(after time.Duration, screen harness.StartScreen, snap watcher.Snapshot) string {
		t.Helper()
		snap.At = start.Add(after)
		asks, err := all.look(context.Background(), func(context.Context, string) (harness.StartScreen, bool, error) {
			looks++
			return screen, true, nil
		}, []store.Session{row}, []store.Run{run}, snap)
		if err != nil || len(asks) > 1 {
			t.Fatal(asks, err)
		}
		if len(asks) == 0 {
			return ""
		}
		if a := asks[0]; a.SessionID != "s" || a.Asks != marker.Dialog || a.Prompt == "" || a.Since.After(snap.At) || !strings.HasPrefix(a.ID, "r|") {
			t.Fatalf("ask = %+v", a)
		}
		return strings.TrimPrefix(asks[0].ID, "r|")
	}
	none := watcher.Snapshot{}
	told := watcher.Snapshot{Asks: []watcher.Ask{{SessionID: "s"}}}
	for i, step := range []struct {
		after  time.Duration
		screen harness.StartScreen
		snap   watcher.Snapshot
		want   string
	}{
		{0, harness.StartScreen{}, none, ""},
		{1, loggedOut, none, ""}, // only for a moment
		{2, box, none, ""},
		{3, harness.StartScreen{Wait: trust}, none, ""},
		{4, harness.StartScreen{Wait: trust}, none, "trust"},
		{5, harness.StartScreen{Wait: trust}, told, ""}, // a hook tells more
		{60, harness.StartScreen{Wait: trust}, none, "trust"},
		{61, loggedOut, none, "login"}, // long after the start it is no flash
		{62, box, none, ""},
		{72, box, none, ""}, // the box stayed
	} {
		if got := at(step.after*time.Second, step.screen, step.snap); got != step.want {
			t.Fatalf("step %d: %q, want %q", i, got, step.want)
		}
	}
	if before := looks; at(time.Hour, loggedOut, none) != "" || looks != before {
		t.Error("it was looked at after its start")
	}
	run.ID = "r2"
	run.StartedAt = start.Add(2 * time.Hour)
	if at(2*time.Hour, harness.StartScreen{Wait: trust}, watcher.Snapshot{Ended: map[string]bool{"s": true}}) != "" {
		t.Error("an agent that ended asks nothing")
	}
	_, err := all.look(context.Background(), func(context.Context, string) (harness.StartScreen, bool, error) {
		return harness.StartScreen{}, false, errors.New("no tmux")
	}, []store.Session{row}, []store.Run{run}, watcher.Snapshot{At: run.StartedAt})
	if err == nil {
		t.Error("an unread screen is not told")
	}
}

// An agent that asks whether to trust the folder has no conversation yet. It is listed all the
// same, needs the user, and is answered by nobody else. A login is for its terminal.
func TestAnAgentThatAsksAtItsStart(t *testing.T) {
	for name, c := range map[string]struct{ agent, question, says string }{
		"claude": {"wrapped", strings.Repeat("─", 60) + "\n Trust this folder?\n\n ❯ No, exit\n   Yes, I trust this folder\n\n enter to confirm · esc to cancel\n", "trust this folder"},
		"codex":  {"wrapped-codex", " Welcome to Codex\n\n> 1. Sign in with ChatGPT\n  2. Sign in with Device Code\n\n  Press enter to continue\n", "log in"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.check(os.WriteFile(filepath.Join(r.dir, startQuestion), []byte(c.question), 0o600))
			d, _ := r.serve()
			u := &user{rig: r, daemon: d}
			spec, err := r.opts.Config.Resolve(t.Context(), c.agent)
			r.check(err)
			row, err := d.Supervisor().Launch(t.Context(), supervisor.LaunchRequest{Agent: spec, Cwd: filepath.Join(r.dir, "work"), Prompt: "hello"})
			r.check(err)
			r.waitFor("needs you", func() bool { return len(u.snapshot().NeedsYou) == 1 })
			got := u.snapshot()
			if wait := got.NeedsYou[0]; wait.LedgerID != row.ID || wait.Outside || wait.InTerminal != (name == "codex") || !strings.Contains(wait.Message, c.says) {
				t.Errorf("wait = %+v", wait)
			}
			if len(got.Sessions) != 1 || got.Sessions[0].ID != row.ID || got.Sessions[0].State != store.StateRunning {
				t.Errorf("sessions = %+v", got.Sessions)
			}
			if path, err := d.Supervisor().TranscriptPath(d.sessionOf(t, row.ID)); err != nil || path != "" {
				t.Errorf("it has a conversation file: %q %v", path, err)
			}
			r.waitFor("the bell", func() bool { return u.bells() == 1 })
			if _, why, _ := d.Supervisor().Deliver(t.Context(), row.ID, "a message", nil); why == "" {
				t.Error("a message was delivered to the question")
			}
			if refusal, err := d.Supervisor().PressDialogKey(t.Context(), row.ID, "Enter", supervisor.Seen{Text: c.question}); refusal == "" && err == nil {
				t.Error("a key was pressed in the question")
			}
			time.Sleep(2 * watchEvery)
			answers := func() string {
				raw, err := os.ReadFile(filepath.Join(r.dir, "start-answers"))
				r.check(err)
				return string(raw)
			}
			if got := answers(); got != "asked\n" {
				t.Fatalf("somebody answered: %q", got)
			}
			u.typeIn(row.ID, "yes")
			r.waitFor("the answer", func() bool { return len(u.snapshot().NeedsYou) == 0 && len(r.starts()) == 1 })
			if got := answers(); got != "asked\nyes\n" || u.bells() != 1 {
				t.Errorf("answers %q, %d alerts", got, u.bells())
			}
		})
	}
}

func (d *Daemon) sessionOf(t *testing.T, id string) store.Session {
	t.Helper()
	row, err := d.store.GetSession(id)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// An input box that went away has to stay as long again when it is back.
func TestAStartIsNotOverWhileTheInputBoxComesAndGoes(t *testing.T) {
	start := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	box, none := harness.StartScreen{Box: true}, harness.StartScreen{}
	var s startup
	for i, step := range []struct {
		after  time.Duration
		screen harness.StartScreen
		over   bool
	}{
		{0, box, false},
		{time.Second, none, false},
		{startSettle + time.Second, box, false},
		{2*startSettle + time.Second, box, true},
	} {
		if s = s.after(step.screen, start, start.Add(step.after)); s.over != step.over {
			t.Fatalf("step %d: over = %v", i, s.over)
		}
	}
}

// The sessions are looked at many times a second while something changes. What an agent shows only for a moment
// at its start is no question all the same.
func TestManyLooksShowNoQuestionThatIsGoneAtOnce(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	rows := []store.Session{{ID: "s", Harness: store.HarnessClaude, State: store.StateRunning}}
	runs := []store.Run{{ID: "r", SessionID: "s", StartedAt: start}}
	var all startups
	for after := time.Duration(0); after < 3*time.Second; after += 150 * time.Millisecond {
		screen := harness.StartScreen{}
		if after < 800*time.Millisecond {
			screen.Wait = harness.StartWait{Kind: "trust", Says: "trust it?"}
		}
		asks, err := all.look(t.Context(), func(context.Context, string) (harness.StartScreen, bool, error) { return screen, true, nil },
			rows, runs, watcher.Snapshot{At: start.Add(after)})
		if err != nil || len(asks) != 0 {
			t.Fatalf("after %s: %+v %v", after, asks, err)
		}
	}
}
