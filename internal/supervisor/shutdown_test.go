package supervisor

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestAnEndCountsOnceNobodyAskedTheDaemonToEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		asked := make(chan struct{})
		stopping := stoppingWhenAsked(asked)
		check := func(what string, ctx context.Context, want bool, wantErr error, wait time.Duration) {
			t.Helper()
			began := time.Now()
			if got, err := stopping(ctx); got != want || !errors.Is(err, wantErr) || time.Since(began) != wait {
				t.Errorf("%s: %v, %v after %v; want %v, %v after %v", what, got, err, time.Since(began), want, wantErr, wait)
			}
		}
		ctx := context.Background()
		check("what ended before this daemon started", ctx, false, nil, 0)
		time.Sleep(time.Hour)
		check("one agent", ctx, false, nil, askedWithin)
		check("the next of the same pass", ctx, false, nil, 0)
		time.Sleep(time.Minute)
		cancelled, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		check("a caller that goes away", cancelled, false, context.DeadlineExceeded, time.Second)
		time.AfterFunc(2*time.Second, func() { close(asked) })
		check("a shutdown that ends an agent first", ctx, true, nil, 2*time.Second)
		check("while the daemon ends", ctx, true, nil, 0)
	})
}

func TestADaemonAskedToEndRightAfterItsStart(t *testing.T) {
	asked := make(chan struct{})
	close(asked)
	if got, err := stoppingWhenAsked(asked)(context.Background()); err != nil || !got {
		t.Errorf("%v, %v", got, err)
	}
}
