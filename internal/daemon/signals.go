package daemon

import (
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// keepSignals is how long an event can be read that no longer says how its session stands.
const keepSignals = 30 * 24 * time.Hour

// waitingNow is what the app's own sessions wait for, as others are told of it. What was asked is left out.
func waitingNow(snap watcher.Snapshot) []store.Waiting {
	var out []store.Waiting
	for _, ask := range snap.Asks {
		if ask.SessionID == "" {
			continue
		}
		one := store.Waiting{SessionID: ask.SessionID, Key: notifier.Key(ask), Kind: store.SignalNeedsYou, Reason: string(ask.Asks)}
		if ask.Asks == marker.Message {
			one.Kind, one.Reason = store.SignalFinished, ""
		}
		out = append(out, one)
	}
	for id, limit := range snap.Paused {
		if !notifier.LimitLasts(limit, snap.At) {
			continue
		}
		reason := "usage_limit"
		if limit.Rate {
			reason = "rate_limit"
		}
		out = append(out, store.Waiting{SessionID: id, Key: notifier.LimitKey(id, limit), Kind: store.SignalNeedsYou, Reason: reason})
	}
	return out
}

// signals records what waits when that changed. last is nil until the first time, which always
// records: something can have ended while no daemon ran.
type signals struct{ last []string }

func (s *signals) note(ledger *store.Store, snap watcher.Snapshot) error {
	waiting := waitingNow(snap)
	keys := make([]string, 0, len(waiting))
	for _, w := range waiting {
		keys = append(keys, w.Key)
	}
	slices.Sort(keys)
	if s.last != nil && slices.Equal(s.last, keys) {
		return nil
	}
	if err := ledger.NoteWaiting(waiting); err != nil {
		return err
	}
	s.last = keys
	return nil
}
