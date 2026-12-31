package browser

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	browserruntime "github.com/engeloded/helmyard/internal/browser/runtime"
)

const idlePeriod = 10 * time.Minute

// Manager owns one Chromium process, one network scope, and a set of authenticated views.
type Manager struct {
	store                    *browserruntime.Store
	assetsMu                 sync.Mutex
	assetsDir                string
	assets                   map[string][]byte
	dir                      string
	mu                       sync.Mutex
	closed                   bool
	switching                bool
	inspector                *Inspector
	job                      RuntimeJob
	work                     context.Context
	cancel                   context.CancelFunc
	child                    *chromium
	scratch                  string
	policy                   scope
	profile                  string
	lastURL                  string
	secondary                *pageTarget
	views                    map[string]*View
	owner                    string
	idle                     *time.Timer
	state                    State
	frame                    []byte
	sequence                 uint64
	targetEpoch              uint64
	width, height            int
	pixelScaleX, pixelScaleY float64
	failure                  string
}

func New(dataDir string) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{store: browserruntime.New(dataDir), dir: filepath.Join(dataDir, "browser"), work: ctx, cancel: cancel, views: make(map[string]*View)}
}

// State describes the focused document. View and Control are specific to a viewer.
type State struct {
	Kind      string `json:"kind"`
	URL       string `json:"url"`
	Title     string `json:"title"`
	Back      bool   `json:"back"`
	Loading   bool   `json:"loading"`
	Error     string `json:"error,omitempty"`
	Control   bool   `json:"control"`
	Secondary bool   `json:"secondary"`
	View      string `json:"view"`
	Target    uint64 `json:"target"`
}

type Approval struct {
	Kind      string   `json:"kind"`
	URL       string   `json:"url"`
	Origin    string   `json:"origin"`
	Addresses []string `json:"addresses"`
	CanAdd    bool     `json:"canAdd,omitempty"`
}

type pendingApproval struct {
	url     string
	address endpoint
	ips     []netip.Addr
	expires time.Time
}

// View is a stream with its own lifetime, approval prompts and input lease.
type View struct {
	ID        string
	Login     string
	m         *Manager
	wake      chan struct{}
	done      chan struct{}
	approval  *pendingApproval
	prompt    *Approval
	clipboard *Clipboard
	sequence  uint64
}

func (v *View) Updates() <-chan struct{} { return v.wake }
func (v *View) Done() <-chan struct{}    { return v.done }

func (v *View) Snapshot() (State, []byte, *Approval, *Clipboard) {
	m := v.m
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.state
	state.Kind, state.View, state.Control = "state", v.ID, m.owner == v.ID
	state.Secondary = m.secondary != nil
	state.Target = m.targetEpoch
	var frame []byte
	if v.sequence != m.sequence {
		frame = m.frame
		v.sequence = m.sequence
	}
	prompt := v.prompt
	v.prompt = nil
	clipboard := v.clipboard
	v.clipboard = nil
	return state, frame, prompt, clipboard
}

func (v *View) Close() error {
	m := v.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.views[v.ID] == v {
		delete(m.views, v.ID)
		close(v.done)
		if m.owner == v.ID {
			m.owner = ""
			m.endInspectorLocked()
		}
		if len(m.views) == 0 && m.child != nil {
			m.idle = time.AfterFunc(idlePeriod, m.idleStop)
		}
		m.notifyLocked()
	}
	return nil
}

func (m *Manager) idleStop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.views) == 0 {
		m.stopLocked()
	}
}

func (m *Manager) Close() {
	m.cancel()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.disconnectLocked()
	m.stopLocked()
}

func (m *Manager) disconnectLocked() {
	for id, view := range m.views {
		close(view.done)
		delete(m.views, id)
	}
	m.owner = ""
	m.endInspectorLocked()
}

func (m *Manager) notifyLocked() {
	for _, view := range m.views {
		select {
		case view.wake <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) stopLocked() {
	m.endInspectorLocked()
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	if m.child != nil {
		m.child.close()
		m.child = nil
	}
	if m.scratch != "" {
		_ = os.RemoveAll(m.scratch)
		m.scratch = ""
	}
	m.secondary = nil
	m.targetEpoch++
	m.width, m.height = 0, 0
	m.pixelScaleX, m.pixelScaleY = 1, 1
	m.frame = nil
	m.sequence++
	m.state = State{URL: m.lastURL}
}

func (m *Manager) startLocked(ctx context.Context) error {
	if m.closed || m.switching || m.job.Running && m.job.Action == "remove" {
		return errors.New("Browser is unavailable")
	}
	pair, err := m.store.Active()
	if err != nil {
		return errors.New("Install Chromium in Settings to open Browser")
	}
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return err
	}
	profiles := filepath.Join(m.dir, "profiles")
	if err := markProfilesActive(profiles, pair.Version); err != nil {
		return errors.New("Could not open the active Browser profiles")
	}
	scratch, err := newChromiumScratch()
	if err != nil {
		return err
	}
	if m.profile == "" {
		m.profile = "public"
	}
	profile := filepath.Join(profiles, pair.Version, m.profile)
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	child, err := launchChromium(ctx, pair, profile, scratch, m.policy)
	if err != nil {
		_ = os.RemoveAll(scratch)
		m.failure = "Chromium could not start. Try reconnecting or check Browser in Settings."
		return errors.New(m.failure)
	}
	m.child, m.scratch, m.failure = child, scratch, ""
	if err := m.captureLocked(ctx, child.root); err != nil {
		m.stopLocked()
		return errors.New("Chromium could not start streaming")
	}
	if m.lastURL != "" {
		_, _ = m.navigateLocked(ctx, m.lastURL)
	}
	go m.watch(child)
	return nil
}

func (m *Manager) Attach(ctx context.Context, login string, denied Denied) (*View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applyDeniedLocked(denied)
	if len(m.views) >= 16 {
		return nil, errors.New("Too many Browser views are open")
	}
	if m.child == nil {
		if err := m.startLocked(ctx); err != nil {
			return nil, err
		}
	}
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	view := &View{ID: randomSecret(), Login: login, m: m, wake: make(chan struct{}, 1), done: make(chan struct{})}
	m.views[view.ID] = view
	if len(m.views) == 1 {
		m.owner = view.ID
	}
	m.notifyLocked()
	return view, nil
}

func (m *Manager) ApplyDenied(denied Denied) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applyDeniedLocked(denied)
}

func (m *Manager) applyDeniedLocked(denied Denied) {
	// Keep aliases observed by this daemon even when a client on another alias connects.
	old := m.policy.denied
	for _, name := range denied.Hosts {
		if name = normalizeHost(name); name != "" && !slices.Contains(old.Hosts, name) {
			old.Hosts = append(slices.Clone(old.Hosts), name)
		}
	}
	local := localAddresses()
	slices.SortFunc(local, netip.Addr.Compare)
	if slices.Equal(old.Ports, denied.Ports) && slices.Equal(old.Local, local) && slices.Equal(old.Hosts, m.policy.denied.Hosts) {
		return
	}
	m.stopLocked()
	old.Ports, old.Local = slices.Clone(denied.Ports), local
	m.policy.denied = old
	m.policy.approved = nil
	m.lastURL, m.profile, m.state = "", "public", State{}
	m.disconnectLocked()
	for _, view := range m.views {
		view.approval, view.prompt = nil, nil
	}
	m.notifyLocked()
}

func developmentProfile(origin string) string {
	return fmt.Sprintf("dev-%x", sha256.Sum256([]byte(origin)))
}

func (m *Manager) activeTargetLocked() *pageTarget {
	if m.secondary != nil {
		return m.secondary
	}
	return m.child.root
}
