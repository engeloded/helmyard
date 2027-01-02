package browser

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	browserruntime "github.com/engeloded/sessionbay/internal/browser/runtime"
)

type browserProcess struct {
	child           *chromium
	scratch         string
	profile         string
	path            string
	panes           map[*pane]struct{}
	graphics        graphicsMode
	graphicsProbing bool
	graphicsNext    time.Time
	creating        int
	unclaimed       map[string]struct{}
	prepared        map[string]struct{}
}

type paneStart struct {
	done   chan struct{}
	cancel context.CancelFunc
	err    error
}

func (p *pane) startLocked(ctx context.Context) error {
	if start := p.starting; start != nil {
		p.mu.Unlock()
		defer p.mu.Lock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-start.done:
			return start.err
		}
	}
	if p.closed || p.switching || p.job.Running && p.job.Action == "remove" || p.panes[p.id] != p {
		return errors.New("Browser is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	start := &paneStart{done: make(chan struct{}), cancel: cancel}
	p.starting = start
	p.jobs.Add(1)
	defer p.jobs.Done()
	defer cancel()
	defer close(start.done)

	start.err = p.openLocked(ctx, start)
	if p.starting == start {
		p.starting = nil
	}
	return start.err
}

func (p *pane) openLocked(ctx context.Context, start *paneStart) error {
	process, target, err := p.acquirePageLocked(ctx, p.profile, p.policy)
	if err != nil {
		return err
	}
	p.child, p.root = process.child, target
	process.panes[p] = struct{}{}
	session, raw := target.Session, p.lastURL
	p.mu.Unlock()
	err = process.child.pipe.call(ctx, session, "Page.startScreencast", screencastOptions(), nil)
	p.mu.Lock()
	if p.starting != start || p.child != process.child {
		return context.Canceled
	}
	if err != nil || ctx.Err() != nil {
		p.releaseTargetsLocked()
		return errors.New("Chromium could not start streaming")
	}
	p.failure = ""
	if raw != "" {
		p.restorePageLocked(process.child, session, raw)
	}
	return nil
}

// Keep a candidate page separate until its stream is ready and its initiating
// command still owns the pane. A shared Chromium process may already own other pages.
func (p *pane) prepareScopeLocked(ctx context.Context, profile string, policy scope) (*browserProcess, *pageTarget, error) {
	process, target, err := p.acquirePageLocked(ctx, profile, policy)
	if err != nil {
		return nil, nil, err
	}
	if process.prepared == nil {
		process.prepared = make(map[string]struct{})
	}
	process.prepared[target.ID] = struct{}{}
	p.mu.Unlock()
	err = process.child.pipe.call(ctx, target.Session, "Page.startScreencast", screencastOptions(), nil)
	p.mu.Lock()
	if err != nil {
		p.discardScopeLocked(process, target)
		return nil, nil, errors.New("Chromium could not start streaming")
	}
	return process, target, nil
}

func (p *pane) discardScopeLocked(process *browserProcess, target *pageTarget) {
	delete(process.prepared, target.ID)
	if !p.retireIfUnusedLocked(process) {
		p.closeTargetsLocked(process.child, target.ID)
	}
}

func (p *pane) restorePageLocked(child *chromium, session, raw string) {
	response, sendErr := child.pipe.send(p.work, session, "Page.navigate", map[string]string{"url": raw})
	if sendErr != nil {
		return
	}
	p.state.Loading = true
	epoch, navigation := p.targetEpoch, p.navigationEpoch
	go func() {
		var result struct{ ErrorText string }
		err := response(&result)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.child == child && p.targetEpoch == epoch && p.navigationEpoch == navigation &&
			(err != nil || result.ErrorText != "" && result.ErrorText != "net::ERR_ABORTED") {
			p.state.Loading = false
			p.notifyLocked()
		}
	}()
}

func (p *pane) acquirePageLocked(ctx context.Context, profile string, policy scope) (*browserProcess, *pageTarget, error) {
	pair, err := p.store.Active()
	if err != nil {
		return nil, nil, errors.New("Install Chromium in Settings to open Browser")
	}
	profiles := filepath.Join(p.dir, "profiles")
	base := filepath.Join(profiles, pair.Version, profile)
	for ctx.Err() == nil {
		path := base
		if len(policy.approved) > 1 {
			path = scopedProfile(base, policy.approved)
		}
		for child, process := range p.processes {
			if process.profile == profile && maps.EqualFunc(child.proxy.policy.approved, policy.approved, slices.Equal) {
				return p.createPageLocked(ctx, process)
			}
			if process.path == path {
				// A different set of pinned addresses already owns the legacy profile.
				path = scopedProfile(base, policy.approved)
			}
		}
		if busy := p.profileJobs[path]; busy != nil {
			p.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-busy:
			}
			p.mu.Lock()
			continue
		}
		if err := markProfilesActive(profiles, pair.Version); err != nil {
			return nil, nil, errors.New("Could not open the active Browser profiles")
		}
		return p.launchLocked(ctx, pair, path, profile, policy)
	}
	return nil, nil, context.Canceled
}

func (p *pane) createPageLocked(ctx context.Context, process *browserProcess) (*browserProcess, *pageTarget, error) {
	process.creating++
	p.mu.Unlock()
	target, err := process.child.createPage(ctx)
	p.mu.Lock()
	process.creating--
	if target != nil {
		delete(process.unclaimed, target.ID)
	}
	if process.creating == 0 && p.processes[process.child] == process {
		for id := range process.unclaimed {
			p.closeTargetsLocked(process.child, id)
		}
		process.unclaimed = nil
	}
	if p.processes[process.child] != process || ctx.Err() != nil || err != nil {
		if target != nil && p.processes[process.child] == process {
			p.closeTargetsLocked(process.child, target.ID)
		}
		p.retireIfUnusedLocked(process)
		if ctx.Err() != nil {
			return nil, nil, context.Canceled
		}
		return nil, nil, errors.New("Chromium could not open a page")
	}
	return process, target, nil
}

func (p *pane) launchLocked(ctx context.Context, pair browserruntime.Pair, path, profile string, policy scope) (*browserProcess, *pageTarget, error) {
	release := p.reserveProfileLocked(path)
	defer release()
	p.mu.Unlock()
	scratch, err := newChromiumScratch()
	var child *chromium
	if err == nil {
		child, err = launchChromium(ctx, pair, path, scratch, policy)
	}
	p.mu.Lock()
	if ctx.Err() != nil {
		p.mu.Unlock()
		if child != nil {
			child.close()
		}
		_ = os.RemoveAll(scratch)
		p.mu.Lock()
		return nil, nil, context.Canceled
	}
	if err != nil {
		_ = os.RemoveAll(scratch)
		p.failure = "Chromium could not start. Try reconnecting or check Browser in Settings."
		return nil, nil, errors.New(p.failure)
	}
	process := &browserProcess{child: child, scratch: scratch, profile: profile, path: path, panes: make(map[*pane]struct{})}
	p.processes[child] = process
	go p.Manager.watch(child)
	return process, child.root, nil
}

func (m *Manager) reserveProfileLocked(path string) func() {
	done := make(chan struct{})
	m.profileJobs[path] = done
	return func() {
		delete(m.profileJobs, path)
		close(done)
	}
}

func scopedProfile(base string, allowed map[endpoint][]netip.Addr) string {
	origins := make(map[string][]netip.Addr, len(allowed))
	for ep, ips := range allowed {
		origins[ep.origin()] = ips
	}
	encoded, _ := json.Marshal(origins)
	return fmt.Sprintf("%s-%x", base, sha256.Sum256(encoded))
}

func (p *pane) stopLocked() {
	p.endInspectorLocked()
	if p.starting != nil {
		p.starting.cancel()
		p.starting = nil
	}
	p.releaseTargetsLocked()
	p.targetEpoch++
	p.invalidateCommandsLocked()
}

func (p *pane) releaseTargetsLocked() {
	p.cancelResizeRefreshLocked()
	p.cancelInputStillLocked()
	if child := p.child; child != nil {
		process := p.processes[child]
		delete(process.panes, p)
		if !p.retireIfUnusedLocked(process) {
			ids := []string{p.root.ID}
			if p.secondary != nil {
				ids = append(ids, p.secondary.ID)
			}
			p.closeTargetsLocked(child, ids...)
		}
	}
	p.child, p.root, p.secondary = nil, nil, nil
	clear(p.frames)
	p.width, p.height = 0, 0
	p.pixelScaleX, p.pixelScaleY = 1, 1
	p.frame = nil
	p.sequence++
	p.state = State{URL: p.lastURL}
}

func (m *Manager) retireIfUnusedLocked(process *browserProcess) bool {
	if m.processes[process.child] != process || len(process.panes) != 0 || process.creating != 0 || len(process.prepared) != 0 {
		return false
	}
	delete(m.processes, process.child)
	process.child.proxy.cancel()
	release := m.reserveProfileLocked(process.path)
	m.jobs.Add(1)
	go func() {
		defer m.jobs.Done()
		process.child.close()
		_ = os.RemoveAll(process.scratch)
		m.mu.Lock()
		release()
		m.mu.Unlock()
	}()
	return true
}

func (m *Manager) closeTargetsLocked(child *chromium, ids ...string) {
	m.jobs.Add(1)
	go func() {
		defer m.jobs.Done()
		ctx, cancel := context.WithTimeout(m.work, 3*time.Second)
		defer cancel()
		for _, id := range ids {
			_ = child.closeTarget(ctx, id)
		}
	}()
}
