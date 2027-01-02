package daemon

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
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
