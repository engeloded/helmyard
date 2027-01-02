package daemon

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

var (
	temporaryEvery = 15 * time.Second
	// temporaryIdle is how long a temporary session stays after its work, so that whoever started it
	// can read the result and go on with it.
	temporaryIdle = 10 * time.Minute
	// temporaryKeeps is how long a command alone keeps a temporary session after its turn, so that a
	// forgotten dev server does not keep it for ever. It shows as running all that time and after.
	temporaryKeeps = time.Hour
)

// temporaries are the temporary sessions that look done, as of the last look at all sessions.
type temporaries struct {
	mu   sync.Mutex
	done []string
}

func (t *temporaries) set(rows []store.Session, snap watcher.Snapshot) {
	done := temporaryDone(rows, snap)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.done = done
}

func (t *temporaries) get() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.done
}

// temporaryDone picks the temporary sessions whose turn finished, with nothing open: no question, no
// usage limit, no subagent, no command for less than temporaryKeeps and no session of theirs that
// still works. rows are all that have not ended.
func temporaryDone(rows []store.Session, snap watcher.Snapshot) []string {
	finished, asks := map[string]bool{}, map[string]bool{}
	for _, ask := range snap.Asks {
		if ask.Asks == marker.Message {
			finished[ask.SessionID] = true
		} else {
			asks[ask.SessionID] = true
		}
	}
	rests := func(row store.Session) bool {
		_, paused := snap.Paused[row.ID]
		if asks[row.ID] || paused {
			return false
		}
		since, running := snap.Background[row.ID]
		if running && (since.IsZero() || snap.At.Sub(since) < temporaryKeeps) {
			return false
		}
		// A Claude with a command has no finished turn for the watcher.
		return finished[row.ID] || running && row.Harness == store.HarnessClaude
	}
	needed := map[string]bool{}
	for _, row := range rows {
		// A shell has no turns, and an agent that has ended does no more.
		if !row.Harness.IsShell() && !snap.Ended[row.ID] && !rests(row) {
			needed[row.ParentSessionID] = true
		}
	}
	var done []string
	for _, row := range rows {
		if row.Temporary && row.State == store.StateRunning && !snap.Ended[row.ID] && rests(row) && !needed[row.ID] {
			done = append(done, row.ID)
		}
	}
	return done
}

// stopTemporaries stops those that were done long enough. Its loop is its own, since a stop takes a while.
func (d *Daemon) stopTemporaries(ctx context.Context) error {
	var failed error
	for _, id := range d.temporaries.get() {
		if ctx.Err() != nil {
			return failed
		}
		if _, err := d.supervisor.StopIfDone(ctx, id, temporaryIdle); err != nil && !errors.Is(err, store.ErrNotFound) {
			failed = errors.Join(failed, fmt.Errorf("session %s: %w", id, err))
		}
	}
	return failed
}
