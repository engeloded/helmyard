package notifier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
)

const (
	// keep is how long a wait that is not seen is remembered, so that one that shows again,
	// such as after a file could not be read, alerts no second time.
	keep = 7 * 24 * time.Hour
	// keepFar is the same for one of another server, which can be away for long while it waits there, and
	// maxFar how many of a server are remembered besides those that wait now.
	keepFar = 90 * 24 * time.Hour
	maxFar  = 200
	// saveSeen is how often the last sighting of a long wait is stored.
	saveSeen = 24 * time.Hour
	// A refused send is retried from retryMin, doubling to retryMax.
	retryMin = time.Minute
	retryMax = 15 * time.Minute
)

// record is what is remembered about one wait. Only this is stored: no text of any session.
type record struct {
	LastSeen  time.Time `json:"last_seen"`
	Announced bool      `json:"announced,omitempty"`
	Server    string    `json:"server,omitempty"` // where it waits, "" for this machine
	// Delivered lists the destinations that accepted it, so a retry repeats none.
	Delivered map[string]bool `json:"delivered,omitempty"`
	// Tried is the switch of an alert whose send has begun and not succeeded everywhere. It is
	// stored, so that turning the kind off drops the retry also after a restart.
	Tried marker.Kind `json:"tried,omitempty"`
	// Muted is the switch that was off, so that nothing was sent. A dialog that turns out to be a plan,
	// or the other way round, is under another switch and is decided again.
	Muted marker.Kind `json:"muted,omitempty"`

	open      bool
	sending   map[string]bool // background destinations that have not answered
	item      item
	firstSeen time.Time
	nextTry   time.Time
	backoff   time.Duration
}

// item is one wait that is open now.
type item struct {
	event  Event
	settle time.Duration
	alerts bool
}

// Notifier holds what waits and announces it. It is safe for concurrent use.
type Notifier struct {
	cfg  Config
	wake chan struct{}
	// sending counts the sends to background transports.
	sending sync.WaitGroup
	// telling counts those of Tell, which can come after Run has ended.
	telling sync.WaitGroup

	mu      sync.Mutex // guards what follows; not held during a send
	records map[string]*record
	waits   []Wait
	paused  map[string]harness.Limit
	dirty   bool
}

// New returns a Notifier that remembers what the one before it announced.
func New(cfg Config) *Notifier {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	n := &Notifier{cfg: cfg, wake: make(chan struct{}, 1), records: map[string]*record{}}
	if err := n.load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("notifier: what was announced cannot be read, starting over: %v", err)
	}
	if cfg.Switches != nil {
		cfg.Switches.dropped = n.drop
	}
	return n
}

func (n *Notifier) observe(open []item, waits []Wait, paused map[string]harness.Limit) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.waits, n.paused = waits, maps.Clone(paused)
	n.see("", open)
}

// see takes open as all that waits at one server, "" for this machine. It needs the lock.
func (n *Notifier) see(server string, open []item) {
	now := n.cfg.Now()
	for _, r := range n.records {
		if r.Server == server {
			r.open = false
		}
	}
	for _, one := range open {
		r := n.records[one.event.Key]
		if r == nil {
			r = &record{}
			n.records[one.event.Key], n.dirty = r, true
		}
		if r.firstSeen.IsZero() {
			r.firstSeen = now
		}
		if now.Sub(r.LastSeen) >= saveSeen {
			r.LastSeen, n.dirty = now, true
		}
		r.Server, r.open, r.item = server, true, one
		if r.Muted != "" && r.Muted != switchOf(one.event.Asks, one.event.SessionID) {
			r.Announced, r.Muted, n.dirty = false, "", true
		}
	}
	for key, r := range n.records {
		if !r.open && (now.Sub(r.LastSeen) >= keepFar || r.Server == "" && now.Sub(r.LastSeen) >= keep) {
			delete(n.records, key)
			n.dirty = true
		}
	}
	if server != "" {
		n.thin(server)
	}
	n.save()
}

// deliver announces one wait that is due, and reports whether it found one.
func (n *Notifier) deliver(ctx context.Context) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.cfg.Now()
	for _, key := range slices.Sorted(maps.Keys(n.records)) {
		r := n.records[key]
		if !r.open || !r.item.alerts || r.Announced || now.Sub(r.firstSeen) < r.item.settle || now.Before(r.nextTry) {
			continue
		}
		if !n.cfg.Switches.Wants(r.item.event.Asks, r.item.event.SessionID) {
			// Dealt with, so that turning the kind on again does not ring for what is old.
			r.Announced, r.Delivered, n.dirty = true, nil, true
			r.Muted = switchOf(r.item.event.Asks, r.item.event.SessionID)
			n.save()
			return true
		}
		r.Tried = switchOf(r.item.event.Asks, r.item.event.SessionID)
		if n.send(ctx, r) {
			r.Announced, r.Delivered, r.Tried = true, nil, ""
		} else {
			r.backoff = min(max(r.backoff*2, retryMin), retryMax)
			r.nextTry = now.Add(r.backoff)
		}
		n.dirty = true
		n.save()
		return true
	}
	return false
}

// drop deals with every alert of a kind that has been tried and would be tried again.
func (n *Notifier) drop(kind marker.Kind) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, r := range n.records {
		if r.Tried == kind && !r.Announced {
			r.Announced, r.Delivered, r.Tried, r.Muted, n.dirty = true, nil, "", kind, true
		}
	}
	n.save()
}

// send reports whether every destination has accepted the alert. It is called with the lock
// held and releases it during each send, so a slow one delays no snapshot. A wait that
// ends meanwhile goes to no further destination.
func (n *Notifier) send(ctx context.Context, r *record) (all bool) {
	all = true
	ev := r.item.event
	try := func(destination string, send func() error) {
		if r.Delivered[destination] {
			return
		}
		if !r.open || r.Announced {
			all = false
			return
		}
		n.mu.Unlock()
		err := guard.Do("sending an alert", send) // a panic would find the lock released
		n.mu.Lock()
		if err != nil {
			log.Printf("notifier: %s: %v", destination, err)
			all = false
			return
		}
		if r.Delivered == nil {
			r.Delivered = map[string]bool{}
		}
		r.Delivered[destination], n.dirty = true, true
		n.save()
	}
	for i, t := range n.cfg.Transports {
		if _, ok := t.(*InApp); ok && ev.Server != "" {
			continue // Import has put it there
		}
		name := fmt.Sprintf("%T#%d", t, i)
		if _, ok := t.(background); ok {
			if !r.Delivered[name] {
				all = false // until its answer is recorded
				n.sendAside(ctx, r, name, t)
			}
			continue
		}
		multi, ok := t.(devices)
		if !ok {
			try(name, func() error { return t.Send(ctx, ev) })
			continue
		}
		for _, d := range multi.Destinations() {
			try(name+":"+d, func() error { return multi.SendTo(ctx, d, ev) })
		}
	}
	return all
}

// sendAside sends to a background transport. It is called with the lock held. Stopping the
// daemon does not cut the send off, which the transport's own timeout bounds.
func (n *Notifier) sendAside(ctx context.Context, r *record, destination string, t Transport) {
	if !r.open || r.Announced || r.sending[destination] {
		return
	}
	if r.sending == nil {
		r.sending = map[string]bool{}
	}
	r.sending[destination] = true
	ev := r.item.event
	ctx = context.WithoutCancel(ctx)
	n.sending.Go(func() {
		err := guard.Do("sending an alert", func() error { return t.Send(ctx, ev) })
		n.mu.Lock()
		defer n.mu.Unlock()
		delete(r.sending, destination)
		if err != nil {
			log.Printf("notifier: %s: %v", destination, err)
			return
		}
		if r.Delivered == nil {
			r.Delivered = map[string]bool{}
		}
		r.Delivered[destination], n.dirty = true, true
		n.save()
	})
}

type stored struct {
	Waits map[string]*record `json:"waits"`
}

func (n *Notifier) load() error {
	if n.cfg.StatePath == "" {
		return nil
	}
	raw, err := os.ReadFile(n.cfg.StatePath)
	if err != nil {
		return err
	}
	var s stored
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	for key, r := range s.Waits {
		if r != nil {
			n.records[key] = r
		}
	}
	return nil
}

// save writes the records in one step when they changed. A failed write is retried with the
// next snapshot.
func (n *Notifier) save() {
	if n.cfg.StatePath == "" || !n.dirty {
		return
	}
	if err := writeState(n.cfg.StatePath, stored{n.records}); err != nil {
		log.Printf("notifier: what was announced is not saved: %v", err)
		return
	}
	n.dirty = false
}

func writeState(path string, s stored) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(raw)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
