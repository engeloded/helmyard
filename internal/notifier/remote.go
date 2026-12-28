package notifier

import (
	"encoding/json"
	"time"
)

// RemoteWait is something that waits for the user at another Helmyard, which has announced it there.
type RemoteWait struct {
	// Event has the server's key in front of its own.
	Event Event
	// Old marks one that was known here before. It alerts only when it is remembered as one that did
	// not get through.
	Old bool
}

// ObserveServer records all that waits now at one server. What is not among it any more is not sent
// again, and neither is anything while the server is away: then nobody knows what still waits.
func (n *Notifier) ObserveServer(server string, waits []RemoteWait) {
	n.mu.Lock()
	open := make([]item, 0, len(waits))
	for _, wait := range waits {
		if wait.Old && n.records[wait.Event.Key] == nil {
			n.records[wait.Event.Key], n.dirty = &record{Announced: true}, true
		}
		open = append(open, item{event: wait.Event, alerts: true})
	}
	n.see(server, open)
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// Import adds a bell that rang at another server, with the time of that. mark is how far that
// server's bells are taken over, and is kept in the same step: none comes twice or gets lost.
func (a *InApp) Import(server string, mark uint64, b Bell) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().UTC()
	b.ID, b.Server, b.Edge = max(a.last+1, uint64(now.UnixMicro())), server, edge
	if b.Timestamp.After(now) { // the clocks differ
		b.Timestamp = now
	}
	body, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if err := a.history.AddBellFrom(server, mark, b.ID, body, a.size); err != nil {
		return err
	}
	a.add(b)
	return nil
}

// Settle removes the bells of a server that are not to be kept.
func (a *InApp) Settle(server string, keep func(Bell) bool) {
	a.mu.Lock()
	var gone []uint64
	for _, b := range a.bells {
		if b.Server == server && !keep(b) {
			gone = append(gone, b.ID)
		}
	}
	a.mu.Unlock()
	for _, id := range gone {
		a.Dismiss(id)
	}
}
