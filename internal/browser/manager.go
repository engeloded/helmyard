package browser

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"time"

	browserruntime "github.com/engeloded/sessionbay/internal/browser/runtime"
)

const idlePeriod = 10 * time.Minute
const maxPanes = 16
const maxViews = 16

// Manager owns Chromium processes and login-bound panes. Its mutex protects
// pane state and admission of commands under the active target and input lease.
type Manager struct {
	store        *browserruntime.Store
	assetsMu     sync.Mutex
	assetsDir    string
	assets       map[string][]byte
	dir          string
	mu           sync.Mutex
	closed       bool
	switching    bool
	job          RuntimeJob
	work         context.Context
	cancel       context.CancelFunc
	denied       Denied
	panes        map[string]*pane
	processes    map[*chromium]*browserProcess
	profileJobs  map[string]chan struct{}
	jobs         sync.WaitGroup
	failure      string
	hostGraphics hostGraphicsCheck
}

type pane struct {
	*Manager
	id, login                                string
	inspector                                *Inspector
	inspectorEpoch                           uint64
	child                                    *chromium
	root, secondary                          *pageTarget
	frames                                   map[string]string // iframe session -> owning root or popup session
	policy                                   scope
	profile                                  string
	lastURL                                  string
	views                                    map[string]*View
	owner                                    string
	ownerEpoch, navigationEpoch              uint64
	commandLease                             context.Context
	cancelCommands                           context.CancelFunc
	starting                                 *paneStart
	cancelNavigation                         context.CancelFunc
	motionSlots                              chan struct{}
	idle                                     *time.Timer
	state                                    State
	frame                                    []byte
	frameCutoff                              frameCutoff
	captureRevision                          uint64
	frameViewportWidth, frameViewportHeight  float64
	resizeRefresh                            *resizeRefresh
	inputStill                               *inputStill
	resizeEpoch, documentEpoch               uint64
	resizing                                 bool
	sequence                                 uint64
	targetEpoch                              uint64
	refreshing, refreshHistory, refreshPaint bool
	width, height                            int
	pixelScaleX, pixelScaleY                 float64
}

func New(dataDir string) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{store: browserruntime.New(dataDir), dir: filepath.Join(dataDir, "browser"),
		work: ctx, cancel: cancel, panes: make(map[string]*pane), processes: make(map[*chromium]*browserProcess), profileJobs: make(map[string]chan struct{})}
}

func (m *Manager) newPane(id, login string) *pane {
	return &pane{Manager: m, id: id, login: login, policy: scope{denied: m.denied}, profile: "public",
		views: make(map[string]*View), frames: make(map[string]string), pixelScaleX: 1, pixelScaleY: 1}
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
	p         *pane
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
	m := v.p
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
	m := v.p
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.views[v.ID] == v {
		delete(m.views, v.ID)
		close(v.done)
		if m.owner == v.ID {
			m.owner = ""
			m.ownerEpoch++
			m.invalidateCommandsLocked()
			m.endInspectorLocked()
			for id := range m.views {
				m.owner = id
				break
			}
		}
		if len(m.views) == 0 {
			m.setIdleLocked()
		}
		m.notifyLocked()
	}
	return nil
}

func (m *pane) disconnectLocked() {
	for id, view := range m.views {
		close(view.done)
		delete(m.views, id)
	}
	m.owner = ""
	m.ownerEpoch++
	m.invalidateCommandsLocked()
	m.endInspectorLocked()
}

func (m *pane) notifyLocked() {
	for _, view := range m.views {
		select {
		case view.wake <- struct{}{}:
		default:
		}
	}
}

func (p *pane) setIdleLocked() {
	p.clearIdleLocked()
	var timer *time.Timer
	timer = time.AfterFunc(idlePeriod, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.idle == timer && len(p.views) == 0 && p.panes[p.id] == p {
			p.removeLocked()
		}
	})
	p.idle = timer
}

func (p *pane) clearIdleLocked() {
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
}

func (p *pane) removeLocked() {
	delete(p.panes, p.id)
	p.clearIdleLocked()
	p.disconnectLocked()
	p.stopLocked()
}

func (m *Manager) Close() {
	m.cancel()
	m.mu.Lock()
	m.closed = true
	m.resetPanesLocked()
	m.mu.Unlock()
	m.jobs.Wait()
}

func (m *Manager) resetPanesLocked() {
	for _, p := range m.panes {
		p.removeLocked()
	}
}

func (m *Manager) suspendPanesLocked() {
	for _, p := range m.panes {
		p.disconnectLocked()
		p.stopLocked()
		p.setIdleLocked()
	}
}

var ErrPane = errors.New("Invalid Browser pane")

func validPaneID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(id)
	return err == nil
}

func (m *Manager) Attach(ctx context.Context, login, id string, denied Denied) (*View, error) {
	if login == "" || !validPaneID(id) {
		return nil, ErrPane
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.applyDeniedLocked(denied)
	p := m.panes[id]
	if p != nil && p.login != login {
		return nil, ErrPane
	}
	if p == nil {
		if len(m.panes) >= maxPanes {
			return nil, errors.New("Too many Browser panes are open")
		}
		p = m.newPane(id, login)
		m.panes[id] = p
	}
	if len(p.views) >= maxViews {
		return nil, errors.New("Too many Browser views are open")
	}
	if p.child == nil || p.starting != nil {
		if err := p.startLocked(ctx); err != nil {
			if m.panes[id] == p && p.starting == nil && p.child == nil && len(p.views) == 0 && p.idle == nil {
				p.removeLocked()
			}
			return nil, err
		}
	}
	if m.panes[id] != p || p.child == nil {
		return nil, ErrPane
	}
	if err := ctx.Err(); err != nil {
		if len(p.views) == 0 {
			p.setIdleLocked()
		}
		return nil, err
	}
	if len(p.views) >= maxViews {
		return nil, errors.New("Too many Browser views are open")
	}
	p.clearIdleLocked()
	view := &View{ID: randomSecret(), Login: login, p: p, wake: make(chan struct{}, 1), done: make(chan struct{})}
	p.views[view.ID] = view
	if p.owner == "" {
		p.owner = view.ID
	}
	p.notifyLocked()
	return view, nil
}

func (m *Manager) ClosePane(login, id string) error {
	if login == "" || !validPaneID(id) {
		return ErrPane
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.panes[id]; p != nil {
		if p.login != login {
			return ErrPane
		}
		p.removeLocked()
	}
	return nil
}

func (m *Manager) CloseLogins(logins ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.panes {
		if len(logins) == 0 || slices.Contains(logins, p.login) {
			p.removeLocked()
		}
	}
}

func (m *Manager) ApplyDenied(denied Denied) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applyDeniedLocked(denied)
}

func (m *Manager) applyDeniedLocked(denied Denied) {
	// Keep aliases observed by this daemon even when a client on another alias connects.
	old := m.denied
	for _, name := range denied.Hosts {
		if name = normalizeHost(name); name != "" && !slices.Contains(old.Hosts, name) {
			old.Hosts = append(slices.Clone(old.Hosts), name)
		}
	}
	local := localAddresses()
	slices.SortFunc(local, netip.Addr.Compare)
	if slices.Equal(old.Ports, denied.Ports) && slices.Equal(old.Local, local) && slices.Equal(old.Hosts, m.denied.Hosts) {
		return
	}
	for child := range m.processes {
		child.proxy.close()
	}
	m.resetPanesLocked()
	old.Ports, old.Local = slices.Clone(denied.Ports), local
	m.denied = old
}

func developmentProfile(origin string) string {
	return fmt.Sprintf("dev-%x", sha256.Sum256([]byte(origin)))
}

func (p *pane) activeTargetLocked() *pageTarget {
	if p.secondary != nil {
		return p.secondary
	}
	return p.root
}
