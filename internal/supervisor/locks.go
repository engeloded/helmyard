package supervisor

import (
	"context"
	"sync"
)

// sessionLocks lets one operation at a time pick a run of a session and act on its tmux
// session. The name is the same for all runs, so without it a kill could end a run that a
// resume started a moment after the kill looked. The ledger's own lock keeps other
// processes out, so a lock within this one is enough.
type sessionLocks struct {
	mu    sync.Mutex
	locks map[string]*sessionLock
}

// sessionLock is a channel of one place, so that waiting for it can be given up. refs counts
// who holds or awaits it, so an unused one can be dropped.
type sessionLock struct {
	place chan struct{}
	refs  int
}

// acquire waits for the session's place. The caller must call release.
func (l *sessionLocks) acquire(ctx context.Context, id string) (release func(), err error) {
	l.mu.Lock()
	entry, ok := l.locks[id]
	if !ok {
		entry = l.addLocked(id)
	}
	entry.refs++
	l.mu.Unlock()
	select {
	case entry.place <- struct{}{}:
		return l.releaser(id, entry), nil
	case <-ctx.Done():
		l.drop(id, entry)
		return nil, ctx.Err()
	}
}

// tryAcquire is acquire for a caller that must not wait. ok is false when anyone holds the
// place or waits for it.
func (l *sessionLocks) tryAcquire(id string) (release func(), ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, taken := l.locks[id]; taken {
		return nil, false
	}
	entry := l.addLocked(id)
	entry.refs = 1
	entry.place <- struct{}{}
	return l.releaser(id, entry), true
}

func (l *sessionLocks) addLocked(id string) *sessionLock {
	if l.locks == nil {
		l.locks = map[string]*sessionLock{}
	}
	entry := &sessionLock{place: make(chan struct{}, 1)}
	l.locks[id] = entry
	return entry
}

func (l *sessionLocks) releaser(id string, entry *sessionLock) func() {
	return sync.OnceFunc(func() {
		<-entry.place
		l.drop(id, entry)
	})
}

func (l *sessionLocks) drop(id string, entry *sessionLock) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if entry.refs--; entry.refs <= 0 {
		delete(l.locks, id)
	}
}
