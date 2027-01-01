package notifier

import (
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func TestAPauseAlertsOnce(t *testing.T) {
	r := newRig(t)
	r.sessions = append(r.sessions, store.Session{ID: "helper", ParentSessionID: "row", State: store.StateRunning})
	at := time.Date(2030, 1, 2, 3, 0, 0, 0, time.Local)
	limit := func(until time.Time, since time.Duration) harness.Limit {
		return harness.Limit{Window: harness.LimitFiveHour, Until: &until, Since: at.Add(since)}
	}
	see := func(paused map[string]harness.Limit) {
		t.Helper()
		if waits := r.n.Observe(watcher.Snapshot{Paused: paused, At: at}, r.sessions); len(waits) != 0 {
			t.Fatal("a pause is no wait", waits)
		}
		for r.n.deliver(t.Context()) {
		}
	}
	first := limit(at.Add(time.Hour), 0)
	see(map[string]harness.Limit{"row": first, "helper": first})
	got := r.want(1, "a pause, its helper's included")[0]
	zone := at.Format("MST")
	if got.Title != "my work is paused" || got.Message != "Paused by its 5-hour usage limit until 04:00 "+zone || got.LedgerID != "row" {
		t.Fatalf("%+v", got)
	}
	if public := got.Public(); public.Message != "Stopped by a usage or rate limit" || public.Name != "" {
		t.Fatalf("%+v", public)
	}
	if len(r.n.Paused()) != 2 {
		t.Fatal(r.n.Paused())
	}
	// It is the same pause after a try before the reset, and after a restart.
	r.n = New(r.cfg)
	see(map[string]harness.Limit{"row": limit(at.Add(time.Hour), time.Minute)})
	r.want(1, "the same pause")
	see(nil)
	see(map[string]harness.Limit{"row": limit(at.Add(25*time.Hour), time.Hour)})
	if got := r.want(2, "the next pause")[1]; got.Message != "Paused by its 5-hour usage limit until Thu 3 Jan 04:00 "+zone {
		t.Fatal(got.Message)
	}
	see(map[string]harness.Limit{"helper": first})
	if got := r.want(3, "a helper on its own")[2]; got.Asks != Limited || got.Asks == marker.Message {
		t.Fatalf("%+v", got)
	}
}

func TestARateLimitAlertsOnlyWhenItLasts(t *testing.T) {
	r := newRig(t)
	since := time.Date(2030, 1, 2, 3, 0, 0, 0, time.Local)
	see := func(after time.Duration, paused map[string]harness.Limit) {
		t.Helper()
		r.n.Observe(watcher.Snapshot{Paused: paused, At: since.Add(after)}, r.sessions)
		for r.n.deliver(t.Context()) {
		}
	}
	stopped := map[string]harness.Limit{"row": {Rate: true, Since: since}}
	see(0, stopped)
	see(harness.RateSettle-time.Second, stopped)
	r.want(0, "it can be over in a moment")
	if len(r.n.Paused()) != 1 {
		t.Fatal("the page shows it at once")
	}
	see(harness.RateSettle, nil)
	r.want(0, "it went on")
	see(harness.RateSettle, stopped)
	see(harness.RateSettle+time.Hour, stopped)
	if got := r.want(1, "it lasts")[0]; got.Title != "my work has stopped" || got.Message != "Stopped by a rate limit" || got.Asks != Limited {
		t.Fatalf("%+v", got)
	}
}
