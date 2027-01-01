package daemon

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/github"
	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func TestALoopGoesOnAfterAPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var runs atomic.Int32
	every(ctx, time.Millisecond, "a loop", func(context.Context) error {
		if runs.Add(1) == 3 {
			cancel()
		}
		panic("the words of a file")
	})
	if runs.Load() != 3 {
		t.Errorf("%d runs", runs.Load())
	}
}

type breakingSessions struct{}

func (breakingSessions) Note(context.Context) error      { return nil }
func (breakingSessions) Reconcile(context.Context) error { panic("the words of a file") }

func TestAPanicWhileCatchingUpDoesNotStopTheStart(t *testing.T) {
	if err := catchUp(t.Context(), breakingSessions{}, breakingSessions{}); err != nil {
		t.Error(err)
	}
}

// The daemon serves on although no session can be looked at.
func TestTheDaemonServesWhenWatchingPanics(t *testing.T) {
	r := newRig(t)
	d, err := Start(t.Context(), r.opts)
	r.check(err)
	d.watcher = nil // each look panics from now on
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	time.Sleep(2 * watchEvery) // a look or more
	res, err := http.Get("http://" + d.Addr() + "/api/healthz")
	r.check(err)
	r.check(res.Body.Close())
	if res.StatusCode != http.StatusOK {
		t.Errorf("status %d", res.StatusCode)
	}
	cancel()
	r.check(<-done)
}

// What a panic holds can be the text of a pull request, so it is not in the log either.
func TestTheDaemonServesWhenReadingPullRequestsPanics(t *testing.T) {
	const private = "the title of a pull request"
	r := newRig(t)
	d, err := Start(t.Context(), r.opts)
	r.check(err)
	asked := make(chan struct{}, 1)
	d.pulls = github.NewCache(github.Options{
		Client: &github.Client{Program: func() (string, error) {
			select {
			case asked <- struct{}{}:
			default:
			}
			panic(private)
		}},
		File: filepath.Join(r.dir, "pulls.json"), On: true,
	})
	var said bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&said)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the pull requests were not read")
	}
	res, err := http.Get("http://" + d.Addr() + "/api/healthz")
	r.check(err)
	r.check(res.Body.Close())
	if res.StatusCode != http.StatusOK {
		t.Errorf("status %d", res.StatusCode)
	}
	cancel()
	r.check(<-done)
	if strings.Contains(said.String(), private) {
		t.Error("the log has the text of a pull request")
	}
}

func TestTheDaemonServesWhenTheLoopOfPullRequestsPanics(t *testing.T) {
	r := newRig(t)
	d, err := Start(t.Context(), r.opts)
	r.check(err)
	d.pulls = nil // the loop panics at once
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	time.Sleep(200 * time.Millisecond)
	res, err := http.Get("http://" + d.Addr() + "/api/healthz")
	r.check(err)
	r.check(res.Body.Close())
	if res.StatusCode != http.StatusOK {
		t.Errorf("status %d", res.StatusCode)
	}
	cancel()
	r.check(<-done)
}

// One session that breaks each look keeps nothing from the others.
func TestASessionThatBreaksALookLeavesTheOthers(t *testing.T) {
	at := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := appendTo(path, limitAt(at)); err != nil {
		t.Fatal(err)
	}
	rows := []store.Session{
		{ID: "broken", ConversationID: "b", Harness: store.HarnessCodex, State: store.StateRunning},
		{ID: "fine", ConversationID: "f", Harness: store.HarnessClaude, State: store.StateRunning},
	}
	runs := []store.Run{{ID: "1", StartedAt: at}, {ID: "2", StartedAt: at}}
	snap := watcher.Snapshot{At: at.Add(2 * startFlash)}
	transcript := func(row store.Session) (string, error) {
		if row.ID == "broken" {
			panic("the words of a file")
		}
		return path, nil
	}

	var starting startups
	asks, err := starting.look(t.Context(), func(_ context.Context, id string) (harness.StartScreen, bool, error) {
		if id == "broken" {
			panic("the words on the screen")
		}
		return harness.StartScreen{Wait: harness.StartWait{Kind: "trust", Says: "trust it?"}}, true, nil
	}, rows, runs, snap)
	if !guard.IsCrash(err) || len(asks) != 1 || asks[0].SessionID != "fine" {
		t.Errorf("starts: %+v, %v", asks, err)
	}

	var limits pauses
	ended := snap
	ended.Asks = []watcher.Ask{{SessionID: "broken", Asks: marker.Message}, {SessionID: "broken", Asks: marker.Question}}
	got := limits.look(transcript, rows, runs, ended)
	if _, paused := got.Paused["fine"]; !paused {
		t.Error("the limit of the other is not seen")
	}
	if len(got.Asks) != 1 || got.Asks[0].Asks != marker.Question {
		t.Errorf("a limit may have stopped it, so its turn is not known to be finished: %+v", got.Asks)
	}

	a := newActivities(func(store.Session) string { return "dir" }, transcript)
	a.claudeNow = func(string) map[string]harness.ClaudeProcess {
		return map[string]harness.ClaudeProcess{"f": {Status: "idle"}}
	}
	a.look(rows, runs, snap, nil)
	if got := a.now()["fine"]; got != watcher.Idle {
		t.Errorf("the other is %q", got)
	}
	snap.At = snap.At.Add(holdActivity)
	a.look(rows, runs, snap, nil)
	if got, ok := a.now()["broken"]; ok {
		t.Errorf("the broken one is %q, which nobody knows", got)
	}
}
