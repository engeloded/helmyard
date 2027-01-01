package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func limitAt(at time.Time) string {
	return `{"type":"assistant","timestamp":"` + at.UTC().Format(time.RFC3339Nano) +
		`","isApiErrorMessage":true,"error":"rate_limit","apiError":"usage_limit_reached","message":{"model":"<synthetic>"}}`
}

func rateLimitAt(at time.Time) string {
	return `{"type":"assistant","timestamp":"` + at.UTC().Format(time.RFC3339Nano) +
		`","isApiErrorMessage":true,"error":"rate_limit","message":{"model":"<synthetic>"}}`
}

func worksAt(at time.Time) string {
	return `{"type":"assistant","timestamp":"` + at.UTC().Format(time.RFC3339Nano) + `","message":{"model":"m","content":[]}}`
}

func TestAPauseIsNoFinishedTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	start := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := []store.Session{{ID: "s", ConversationID: "c", State: store.StateRunning}, {ID: "new", State: store.StateRunning}}
	snap := watcher.Snapshot{At: start.Add(time.Hour), Asks: []watcher.Ask{{SessionID: "s", Asks: marker.Message}, {SessionID: "other", Asks: marker.Message}}}
	var p pauses
	look := func(started time.Time, line string) watcher.Snapshot {
		t.Helper()
		if err := appendTo(path, line); err != nil {
			t.Fatal(err)
		}
		return p.look(func(store.Session) (string, error) { return path, nil }, rows, []store.Run{{StartedAt: started}, {}}, snap)
	}
	if got := look(start, limitAt(start.Add(time.Minute))); len(got.Paused) != 1 || len(got.Asks) != 1 || got.Asks[0].SessionID != "other" {
		t.Fatalf("%+v", got)
	}
	if got := look(start.Add(2*time.Minute), ""); len(got.Paused) != 0 {
		t.Fatal("it was reopened since, and nobody knows when the limit ends")
	}
	if got := look(start, worksAt(start.Add(3*time.Minute))); len(got.Paused) != 0 || len(got.Asks) != 2 || len(snap.Asks) != 2 {
		t.Fatalf("%+v", got)
	}
	later := start.Add(2 * time.Hour)
	if !holds(harness.Limit{Since: start, Until: &later}, start.Add(time.Minute), snap.At) || holds(harness.Limit{Since: start, Until: &later}, start.Add(time.Minute), later) {
		t.Error("a limit holds until it resets, also after the session was reopened")
	}
}

// A refused request is often over in a moment, so others hear of it only when it lasts.
func TestARateLimitIsToldOnlyWhenItLasts(t *testing.T) {
	since := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "t.jsonl")
	if err := appendTo(path, rateLimitAt(since)); err != nil {
		t.Fatal(err)
	}
	rows := []store.Session{{ID: "s", ConversationID: "c", State: store.StateRunning}}
	var p pauses
	for after, want := range map[time.Duration]int{time.Minute: 0, 10 * time.Minute: 1} {
		got := p.look(func(store.Session) (string, error) { return path, nil }, rows, []store.Run{{StartedAt: since}},
			watcher.Snapshot{At: since.Add(after), Asks: []watcher.Ask{{SessionID: "s", Asks: marker.Message}}})
		if !got.Paused["s"].Rate || len(got.Asks) != 0 {
			t.Fatalf("after %s: %+v", after, got)
		}
		told := waitingNow(got)
		if len(told) != want || want == 1 && told[0].Reason != "rate_limit" {
			t.Errorf("after %s: %+v", after, told)
		}
	}
}

// What happens to a session is told to others, and a limit alerts once and stops nothing.
func TestWhatASessionTells(t *testing.T) {
	r := newRig(t)
	d, stop := r.serve()
	spec, err := r.opts.Config.Resolve(context.Background(), "wrapped")
	r.check(err)
	row, err := d.Supervisor().Launch(context.Background(), supervisor.LaunchRequest{Agent: spec, Cwd: filepath.Join(r.dir, "work"), Prompt: "hello"})
	r.check(err)
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	one := r.starts()[0]
	told := func() string {
		all, _, err := d.Store().Signals(context.Background(), store.SignalFilter{Limit: 100})
		r.check(err)
		out := ""
		for _, s := range all {
			out += string(s.Kind) + ":" + s.Reason + " "
		}
		return out
	}
	transcript := filepath.Join(r.dir, ".claude", "projects", "p", one.Conversation+".jsonl")
	r.check(appendTo(transcript, limitAt(time.Now())))
	r.waitFor("the pause", func() bool { return told() == "started:new needs_you:usage_limit " })
	r.waitFor("the bell", func() bool { return len(d.Bell().Recent(0)) == 1 })
	before, err := os.Stat(transcript)
	r.check(err)

	stop()
	d, _ = r.serve()
	time.Sleep(2 * watchEvery)
	if got := told(); got != "started:new needs_you:usage_limit " || len(d.Bell().Recent(0)) != 1 || len(d.Waits()) != 0 {
		t.Fatalf("after a restart: %s, %d bells", got, len(d.Bell().Recent(0)))
	}
	if after, err := os.Stat(transcript); err != nil || after.Size() != before.Size() || !alive(one.PID) || len(r.starts()) != 1 {
		t.Fatal("the session was touched")
	}
	r.check(appendTo(transcript, worksAt(time.Now())))
	r.waitFor("the end of the pause", func() bool {
		all, _, err := d.Store().Signals(context.Background(), store.SignalFilter{Limit: 100, Standing: true})
		return err == nil && len(all) == 1
	})
	_, err = d.Supervisor().Kill(context.Background(), row.ID, supervisor.KillOptions{})
	r.check(err)
	r.waitFor("the stop", func() bool { return told() == "started:new needs_you:usage_limit stopped:requested " })
}
