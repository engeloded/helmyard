package servers

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/store"
)

// State is that of a connection.
type State string

const (
	Online     State = "online"
	Connecting State = "connecting"
	Offline    State = "offline"
	// Attention means that only the user can go on.
	Attention State = "attention"
)

const (
	firstPause = time.Second
	lastPause  = time.Minute
	// steady is how long a link has to last before the pauses begin anew.
	steady       = 30 * time.Second
	leaveTimeout = 10 * time.Second
)

var (
	// ErrUnknown is a server that this SessionBay does not have.
	ErrUnknown = errors.New("servers: there is no such server")
	// ErrOffline refuses what needs a server that is not connected.
	ErrOffline = errors.New("servers: this server is not connected")
	// ErrVersion refuses to change things at a server that may understand them otherwise.
	ErrVersion = errors.New("servers: the two SessionBays do not fit each other")
	ErrSelf    = errors.New("servers: that is this SessionBay itself")
)

// Status is what is known of a server now.
type Status struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Address string `json:"address"`
	State   State  `json:"state"`
	// Reason and Problem say why it is not online: a word for programs, and a sentence.
	Reason  string `json:"reason,omitempty"`
	Problem string `json:"problem,omitempty"`
	// SeenAt is when it was last connected, absent while it is.
	SeenAt  *time.Time `json:"seen_at,omitempty"`
	Version string     `json:"version,omitempty"`
	// Update says whose SessionBay is too old for the other, "there" or "here". Until then there is
	// only a look at what runs.
	Update string `json:"update,omitempty"`
	Alerts bool   `json:"alerts"`
	// OwnSSH says that the user's own SSH setup is used: no key was made, and nothing written there.
	OwnSSH bool `json:"own_ssh,omitempty"`
	// MissingHooks are the agents there without the app's hooks, as they were when it connected. It is
	// absent when that is not known.
	MissingHooks []string `json:"missing_hooks,omitzero"`
}

// Ledger is what a Hub needs of store.Store.
type Ledger interface {
	Servers() ([]store.Server, error)
	AddServer(store.Server) error
	RemoveServer(key string) error
	SawServer(key string, at time.Time) error
}

// Config is what a Hub is made of.
type Config struct {
	Ledger Ledger
	// SelfID is this SessionBay's own.
	SelfID string
	// Transport reaches a server.
	Transport func(store.Server) (Transport, error)
	// DataDir holds the private keys.
	DataDir string
	// Alerts takes over what the servers announce. Nil leaves it there.
	Alerts *Alerts

	// These are set by tests only.
	FirstPause, LookAround time.Duration
	Addresses              func() string
	Now                    func() time.Time
}

// Hub keeps a connection to each server, whether or not anybody looks.
type Hub struct {
	cfg Config

	enrolling sync.Mutex // only one browser SSH enrollment at a time
	mu        sync.Mutex
	ctx       context.Context // nil before Run
	over      bool
	members   []*member
	work      sync.WaitGroup
}

type member struct {
	store.Server
	status Status
	link   *peer.Link
	stop   context.CancelFunc
	done   chan struct{}
	wake   chan struct{}
	asked  bool // by the user, who wants to see that it is tried
	// giveUp ends the attempt that began then, nil while there is none.
	giveUp context.CancelFunc
	began  time.Time
	// ended counts the attempts in a row that were given up.
	ended int
}

// New returns a hub of the servers in the ledger. It connects to none before Run.
func New(cfg Config) (*Hub, error) {
	rows, err := cfg.Ledger.Servers()
	if err != nil {
		return nil, err
	}
	if cfg.FirstPause == 0 {
		cfg.FirstPause = firstPause
	}
	if cfg.LookAround == 0 {
		cfg.LookAround = lookAround
	}
	if cfg.Addresses == nil {
		cfg.Addresses = localAddresses
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Alerts != nil { // a stop can have come in the middle of a Remove
		cfg.Alerts.Only(rows)
	}
	h := &Hub{cfg: cfg}
	for _, row := range rows {
		h.members = append(h.members, newMember(row))
	}
	return h, nil
}

func newMember(row store.Server) *member {
	m := &member{Server: row, wake: make(chan struct{}, 1), done: make(chan struct{})}
	m.status = Status{Key: row.Key, Name: row.Name, Address: row.Address, State: Connecting, OwnSSH: row.Credential == store.CredentialUserSSH}
	if !row.SeenAt.IsZero() {
		m.status.SeenAt = &row.SeenAt
	}
	return m
}

// Run connects, and connects again, until ctx ends. All connections have ended when it returns.
func (h *Hub) Run(ctx context.Context) {
	h.mu.Lock()
	h.ctx = ctx
	for _, m := range h.members {
		h.start(m)
	}
	h.mu.Unlock()
	guard.Keep(ctx, "watching the network", h.watch)
	h.mu.Lock()
	h.over = true // nothing starts while the rest is waited for
	h.mu.Unlock()
	h.work.Wait()
}

// start needs the lock.
func (h *Hub) start(m *member) {
	if h.ctx == nil || h.over {
		close(m.done)
		m.stop = func() {}
		return
	}
	var ctx context.Context
	ctx, m.stop = context.WithCancel(h.ctx)
	h.work.Go(func() {
		defer close(m.done)
		h.keep(ctx, m)
	})
}

// keep holds the connection of one server.
func (h *Hub) keep(ctx context.Context, m *member) {
	pause := h.cfg.FirstPause
	for ctx.Err() == nil {
		began := time.Now()
		var problem *Problem
		if err := guard.Do("the connection to a server", func() error { problem = h.once(ctx, m); return nil }); err != nil {
			problem = h.crashed(m, err)
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) >= steady {
			pause = h.cfg.FirstPause
		}
		var again <-chan time.Time
		switch {
		case !problem.NeedsUser:
			again = time.After(pause + rand.N(pause/4+1)) // not all at once after an outage
			pause = min(2*pause, lastPause)
		case problem.Reason == ReasonHostKey: // see needsUser
			again = time.After(lastPause)
		}
		for waits := true; waits; {
			waits = false
			select {
			case <-ctx.Done():
				return
			case <-again:
			case <-m.wake:
				pause = h.cfg.FirstPause
				h.change(m, func(s *Status) {
					if m.asked {
						s.State = Connecting
					} else {
						waits = s.needsUser() // the network changed while a key was refused
					}
					m.asked = false
				})
			}
		}
	}
}

// crashed has the server offline after a panic, which left its state as it was.
func (h *Hub) crashed(m *member, err error) *Problem {
	problem := &Problem{Reason: ReasonFailed, Text: err.Error()}
	h.change(m, func(s *Status) {
		m.link, m.giveUp = nil, nil
		s.State, s.Reason, s.Problem = Offline, problem.Reason, problem.Text
	})
	return problem
}

// once connects, and returns why that failed or ended.
func (h *Hub) once(ctx context.Context, m *member) *Problem {
	problem := h.connected(ctx, m)
	if ctx.Err() != nil {
		return problem
	}
	h.change(m, func(s *Status) {
		if s.State != Offline && s.State != Attention || s.Reason != problem.Reason {
			log.Printf("servers: %s: %s", m.Key, problem.Reason) // no address, and nothing that ssh said
		}
		s.State, s.Reason, s.Problem = Offline, problem.Reason, problem.Text
		if problem.NeedsUser {
			s.State = Attention
		}
		if s.needsUser() {
			m.answered() // a second try would show the refused key again
		}
	})
	return problem
}

// answered forgets what was asked for during an attempt. It needs the hub's lock.
func (m *member) answered() {
	m.asked = false
	select {
	case <-m.wake:
	default:
	}
}

func (h *Hub) connected(ctx context.Context, m *member) *Problem {
	through, err := h.cfg.Transport(m.Server)
	if err != nil {
		return &Problem{Reason: ReasonFailed, Text: err.Error(), NeedsUser: true}
	}
	attempt, giveUp := context.WithCancel(ctx)
	h.change(m, func(*Status) { m.giveUp, m.began = giveUp, time.Now() })
	link, err := Connect(attempt, through)
	h.change(m, func(*Status) {
		m.giveUp = nil
		if attempt.Err() != nil {
			m.ended++
		} else {
			m.ended = 0
		}
	})
	giveUp()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return &Problem{Reason: ReasonUnreachable, Text: "it did not answer yet"}
		}
		var problem *Problem
		if errors.As(err, &problem) {
			return problem
		}
		return &Problem{Reason: ReasonFailed, Text: err.Error()}
	}
	defer link.Close()
	if link.Hello.ServerID != m.ServerID {
		return &Problem{Reason: ReasonOther, NeedsUser: true,
			Text: "another SessionBay than the one you added answers there, or its data was removed. Remove the server and add it again"}
	}
	h.change(m, func(s *Status) {
		m.link = link
		m.answered()
		s.State, s.Reason, s.Problem, s.SeenAt = Online, "", "", nil
		s.Version, s.Alerts, s.Update = link.Hello.Version, link.Hello.Alerts, whoUpdates(link.Hello.Level)
		s.MissingHooks = link.Hello.MissingHooks
	})
	h.saw(m)
	log.Printf("servers: %s: connected", m.Key)
	h.follow(ctx, m, link)
	now := h.saw(m)
	h.change(m, func(s *Status) { m.link, s.SeenAt = nil, &now })
	return &Problem{Reason: ReasonLost, Text: lost}
}

const lost = "the connection was lost"

// follow waits until the link has ended, and takes over the server's alerts meanwhile.
func (h *Hub) follow(ctx context.Context, m *member, link *peer.Link) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var work sync.WaitGroup
	if h.cfg.Alerts != nil {
		work.Go(func() {
			_ = guard.Do("following the alerts of a server", func() error { m.BellMark = h.cfg.Alerts.Follow(ctx, m.Server, link); return nil })
		})
	}
	select {
	case <-ctx.Done():
	case <-link.Done():
		// At once: it takes a moment until ssh has ended too.
		h.change(m, func(s *Status) {
			now := time.Now().UTC()
			m.link = nil
			s.State, s.Reason, s.Problem, s.SeenAt = Offline, ReasonLost, lost, &now
		})
		log.Printf("servers: %s: %s", m.Key, ReasonLost)
	}
	cancel()
	work.Wait()
}

func whoUpdates(level int) string {
	switch {
	case level < peer.APILevel:
		return "there"
	case level > peer.APILevel:
		return "here"
	}
	return ""
}

func (h *Hub) saw(m *member) time.Time {
	now := time.Now().UTC()
	if err := h.cfg.Ledger.SawServer(m.Key, now); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("servers: %v", err)
	}
	return now
}

func (h *Hub) change(m *member, do func(*Status)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	do(&m.status)
}

// Status lists the servers in the order in which they were added.
func (h *Hub) Status() []Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Status, 0, len(h.members))
	for _, m := range h.members {
		out = append(out, m.status)
	}
	return out
}

func (h *Hub) find(key string) (*member, error) {
	for _, m := range h.members {
		if m.Key == key {
			return m, nil
		}
	}
	return nil, ErrUnknown
}

// Add records a server and connects to it.
func (h *Hub) Add(row store.Server) error {
	if row.ServerID == h.cfg.SelfID {
		return ErrSelf
	}
	row.BellMark = store.NoBellMark
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.cfg.Ledger.AddServer(row); err != nil {
		return err
	}
	h.publish(row)
	return nil
}

// publish makes a stored server visible and starts its connection. The hub lock is held.
func (h *Hub) publish(row store.Server) {
	m := newMember(row)
	h.members = append(h.members, m)
	if h.ctx != nil { // else Run starts it
		h.start(m)
	}
}

// Reconnect tries again now.
func (h *Hub) Reconnect(key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	m, err := h.find(key)
	if err != nil {
		return err
	}
	if m.link == nil {
		m.asked = true
		m.status.State = Connecting // with the reason of before
		m.try(patience)
	}
	return nil
}

// Remove ends the connection for good and forgets the server with its key. left says that the other
// machine no longer lets this one in, which it can only be told while it is connected.
func (h *Hub) Remove(ctx context.Context, key string) (left bool, err error) {
	h.mu.Lock()
	m, err := h.find(key)
	if err != nil {
		h.mu.Unlock()
		return false, err
	}
	link := m.link
	h.mu.Unlock()
	if m.Credential == store.CredentialUserSSH {
		left = true // nothing was changed there
	} else if link != nil {
		left = leave(ctx, link)
	}
	if err := h.cfg.Ledger.RemoveServer(key); err != nil && !errors.Is(err, store.ErrNotFound) {
		return left, err
	}
	h.mu.Lock()
	for i, one := range h.members {
		if one == m {
			h.members = append(h.members[:i:i], h.members[i+1:]...)
			break
		}
	}
	if m.stop == nil { // it never ran
		h.start(m)
	}
	m.stop()
	h.mu.Unlock()
	<-m.done
	if h.cfg.Alerts != nil {
		h.cfg.Alerts.Forget(key)
	}
	return left, Forget(h.cfg.DataDir, key)
}

// leave asks a server to forget this one.
func leave(ctx context.Context, link *peer.Link) bool {
	ctx, cancel := context.WithTimeout(ctx, leaveTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodDelete, "http://server"+peer.LeavePath, nil)
	if err != nil {
		return false
	}
	response, err := link.Transport().RoundTrip(request)
	if err != nil {
		return false
	}
	return response.Body.Close() == nil && response.StatusCode == http.StatusNoContent
}

// Open is the way to a server that is connected and fits this one, or to what is there at any level.
func (h *Hub) Open(key string, anyLevel bool) (http.RoundTripper, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m, err := h.find(key)
	switch {
	case err != nil:
		return nil, err
	case m.link == nil:
		return nil, ErrOffline
	case m.status.Update != "" && !anyLevel:
		return nil, ErrVersion
	}
	return m.link.Transport(), nil
}
