package daemon

import (
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/watcher"
)

var (
	errNotLooked = errors.New("daemon: it is not known yet what the agents ask")
	errBehind    = errors.New("daemon: the agent may just have asked something")
)

// asked keeps what the watcher saw last, for who is about to type into a session.
type asked struct {
	mu   sync.Mutex
	last watcher.Snapshot
}

func (a *asked) set(snap watcher.Snapshot) {
	snap.Asks = slices.Clone(snap.Asks)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = snap
}

// waits is a supervisor.Questions. That an agent ended its turn is no question.
func (a *asked) waits(conversationID string, written time.Time) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.last.At.IsZero() {
		return false, errNotLooked
	}
	if a.last.PendingDialogs[conversationID] || slices.ContainsFunc(a.last.Asks, func(ask watcher.Ask) bool {
		return ask.Conversation == conversationID && ask.Asks != marker.Message
	}) {
		return true, nil
	}
	if written.After(a.last.At) {
		return false, errBehind
	}
	return false, nil
}
