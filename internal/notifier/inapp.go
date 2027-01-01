package notifier

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
)

const (
	bellSize = 50
	// listenerRoom is how many bells a listener can be behind before it is dropped.
	listenerRoom = 16
)

// Bell is one entry of the history in the app.
type Bell struct {
	// ID rises across restarts: clock microseconds, never below an earlier one.
	ID uint64 `json:"id"`
	// Key is that of the wait it tells of, so that a page knows when that is over.
	Key        string      `json:"key,omitempty"`
	Timestamp  time.Time   `json:"timestamp"`
	Edge       string      `json:"edge"`
	Title      string      `json:"title"`
	LedgerID   string      `json:"ledger_id,omitempty"`
	SessionID  string      `json:"session_id"`
	Cwd        string      `json:"cwd"`
	TicketKey  string      `json:"ticket_key,omitempty"`
	Asks       marker.Kind `json:"asks"`
	Prompt     string      `json:"prompt,omitempty"`
	Message    string      `json:"message"`
	InTerminal bool        `json:"in_terminal,omitempty"`
	// Server is the key of the SessionBay where it rang, absent for this one. The key of the wait has it
	// in front, and the ids belong to that server.
	Server string `json:"server,omitempty"`
	// Page is the path that it leads to, absent for one of a session.
	Page string `json:"page,omitempty"`
	// Own is set in an answer to the browser whose login it tells of. It is not kept.
	Own bool `json:"own,omitempty"`
}

// History keeps the bells across restarts; the ledger does.
type History interface {
	LoadBell(keep int) ([]uint64, [][]byte, error)
	LastBellID() (uint64, error)
	AddBell(id uint64, body []byte, keep int) error
	AddBellFrom(server string, mark, id uint64, body []byte, keep int) error
	DeleteBell(id uint64) error
	ClearBell() error
}

// edgeOf is how urgent a page takes an alert of this kind: a finished turn does not stay on the screen
// until it is dealt with.
func edgeOf(asks marker.Kind) string {
	if asks == marker.Message {
		return "finished"
	}
	return "needs_human"
}

// InApp is the Transport of the bell. A write of the history that fails is logged: the bell
// still shows the entry until the next restart.
type InApp struct {
	size    int
	history History

	mu        sync.Mutex
	last      uint64
	bells     []Bell // oldest first
	listeners map[chan Bell]struct{}
}

// NewInApp returns the bell with what history holds. A size of 0 takes the usual one.
func NewInApp(size int, history History) (*InApp, error) {
	if size <= 0 {
		size = bellSize
	}
	a := &InApp{size: size, history: history, listeners: map[chan Bell]struct{}{}}
	ids, bodies, err := history.LoadBell(size)
	if err != nil {
		return nil, err
	}
	for i, body := range bodies {
		var b Bell
		if err := json.Unmarshal(body, &b); err != nil {
			log.Printf("notifier: bell %d cannot be read, skipped: %v", ids[i], err)
			continue
		}
		b.ID = ids[i]
		a.bells = append(a.bells, b)
	}
	a.last, err = history.LastBellID()
	return a, err
}

// Send adds a bell and hands it to the listeners, without waiting for any.
func (a *InApp) Send(_ context.Context, ev Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().UTC()
	b := Bell{
		ID: max(a.last+1, uint64(now.UnixMicro())), Key: ev.Key, Timestamp: now, Edge: ev.edge(), Title: ev.Title, LedgerID: ev.LedgerID, SessionID: ev.SessionID,
		Cwd: ev.Cwd, TicketKey: ev.TicketKey, Asks: ev.Asks, Prompt: ev.Prompt, Message: ev.Message,
		InTerminal: ev.InTerminal, Page: ev.Page,
	}
	body, err := json.Marshal(b)
	if err == nil {
		err = a.history.AddBell(b.ID, body, a.size)
	}
	if err != nil {
		log.Printf("notifier: bell history: %v", err)
	}
	a.add(b)
	return nil
}

// add shows a bell and hands it on. It needs the lock.
func (a *InApp) add(b Bell) {
	a.last = b.ID
	if len(a.bells) >= a.size {
		a.bells = slices.Delete(a.bells, 0, len(a.bells)-a.size+1)
	}
	a.bells = append(a.bells, b)
	for listener := range a.listeners {
		select {
		case listener <- b:
		default:
			delete(a.listeners, listener)
			close(listener)
		}
	}
}

// Recent returns up to limit bells, newest first; all of them for 0.
func (a *InApp) Recent(limit int) []Bell {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := slices.Clone(a.bells)
	slices.Reverse(out)
	if limit > 0 && limit < len(out) {
		out = out[:limit]
	}
	return out
}

// Dismiss removes one bell and reports whether there was one.
func (a *InApp) Dismiss(id uint64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.bells, func(b Bell) bool { return b.ID == id })
	if i < 0 {
		return false
	}
	a.remove(i)
	return true
}

func (a *InApp) remove(i int) {
	id := a.bells[i].ID
	a.bells = slices.Delete(a.bells, i, i+1)
	if err := a.history.DeleteBell(id); err != nil {
		log.Printf("notifier: bell history: %v", err)
	}
}

// Clear empties the history.
func (a *InApp) Clear() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.bells = nil
	if err := a.history.ClearBell(); err != nil {
		log.Printf("notifier: bell history: %v", err)
	}
}

// Subscribe returns every later bell. The channel is closed by the returned function, and
// when its reader falls behind.
func (a *InApp) Subscribe() (<-chan Bell, func()) {
	listener := make(chan Bell, listenerRoom)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.listeners[listener] = struct{}{}
	return listener, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if _, ok := a.listeners[listener]; ok {
			delete(a.listeners, listener)
			close(listener)
		}
	}
}
