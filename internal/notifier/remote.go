package notifier

import (
	"encoding/json"
	"slices"
	"time"
)

// RemoteWait is something that waits for the user at another SessionBay, which has announced it there.
type RemoteWait struct {
	// Event has the server's key in front of its own.
	Event Event
	// Old marks one that waited before anybody here asked. It does not alert.
	Old bool
}

// ObserveServer records all that waits now at one server. What is not among it any more is not sent
// again, and neither is anything while the server is away: then nobody knows what still waits.
// It returns the keys of which it had not known.
func (n *Notifier) ObserveServer(server string, waits []RemoteWait) (news []string) {
	news = n.observeServer(server, waits)
	select {
	case n.wake <- struct{}{}:
	default:
	}
	return news
}

func (n *Notifier) observeServer(server string, waits []RemoteWait) (news []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	open := make([]item, 0, len(waits))
	for _, wait := range waits {
		if n.records[wait.Event.Key] == nil {
			news = append(news, wait.Event.Key)
			n.records[wait.Event.Key], n.dirty = &record{Announced: wait.Old}, true
		}
		open = append(open, item{event: wait.Event, alerts: true})
	}
	n.see(server, open)
	return news
}

// thin forgets the oldest waits of a server that rings a lot. It needs the lock.
func (n *Notifier) thin(server string) {
	var closed []string
	for key, r := range n.records {
		if r.Server == server && !r.open {
			closed = append(closed, key)
		}
	}
	if len(closed) <= maxFar {
		return
	}
	slices.SortFunc(closed, func(a, b string) int { return n.records[a].LastSeen.Compare(n.records[b].LastSeen) })
	for _, key := range closed[:len(closed)-maxFar] {
		delete(n.records, key)
	}
	n.dirty = true
}

// Import adds a bell that rang at another server, with the time of that. mark is how far that
// server's bells are taken over, and is kept in the same step: none comes twice or gets lost.
func (a *InApp) Import(server string, mark uint64, b Bell) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().UTC()
	b.ID, b.Server, b.Edge = max(a.last+1, uint64(now.UnixMicro())), server, edgeOf(b.Asks)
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
	a.thin(server)
	return nil
}

// thin removes the oldest bells of a server beyond half of all, so that one that rings a lot leaves
// room for the others. It needs the lock.
func (a *InApp) thin(server string) {
	count := 0
	for i := len(a.bells) - 1; i >= 0; i-- {
		if a.bells[i].Server != server {
			continue
		}
		if count++; count > max(1, a.size/2) {
			a.remove(i)
		}
	}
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
