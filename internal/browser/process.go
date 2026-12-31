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
}

func (p *pane) startLocked(ctx context.Context) error {
	if p.closed || p.switching || p.job.Running && p.job.Action == "remove" {
		return errors.New("Browser is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	process, target, err := p.acquirePageLocked(ctx)
	if err != nil {
		return err
	}
	p.child, p.root = process.child, target
	process.panes[p] = struct{}{}
	if err := p.captureLocked(ctx, target); err != nil {
		p.stopLocked()
		return errors.New("Chromium could not start streaming")
	}
	if p.lastURL != "" {
		_, _ = p.navigateLocked(ctx, p.lastURL)
	}
	p.failure = ""
	return nil
}

func (p *pane) acquirePageLocked(ctx context.Context) (*browserProcess, *pageTarget, error) {
	pair, err := p.store.Active()
	if err != nil {
		return nil, nil, errors.New("Install Chromium in Settings to open Browser")
	}
	profiles := filepath.Join(p.dir, "profiles")
	path := filepath.Join(profiles, pair.Version, p.profile)
	if len(p.policy.approved) > 1 {
		path = scopedProfile(path, p.policy.approved)
	}
	for child, process := range p.processes {
		if process.profile == p.profile && maps.EqualFunc(child.proxy.policy.approved, p.policy.approved, slices.Equal) {
			target, err := child.createPage(ctx)
			if err != nil {
				return nil, nil, errors.New("Chromium could not open a page")
			}
			return process, target, nil
		}
		if process.path == path {
			// A different set of pinned addresses already owns the legacy profile.
			path = scopedProfile(path, p.policy.approved)
		}
	}
	if err := markProfilesActive(profiles, pair.Version); err != nil {
		return nil, nil, errors.New("Could not open the active Browser profiles")
	}
	scratch, err := newChromiumScratch()
	if err != nil {
		return nil, nil, err
	}
	child, err := launchChromium(ctx, pair, path, scratch, p.policy)
	if err != nil {
		_ = os.RemoveAll(scratch)
		p.failure = "Chromium could not start. Try reconnecting or check Browser in Settings."
		return nil, nil, errors.New(p.failure)
	}
	process := &browserProcess{child: child, scratch: scratch, profile: p.profile, path: path, panes: make(map[*pane]struct{})}
	p.processes[child] = process
	go p.Manager.watch(child)
	return process, child.root, nil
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
	if child := p.child; child != nil {
		process := p.processes[child]
		delete(process.panes, p)
		if len(process.panes) == 0 {
			p.closeProcessLocked(process)
		} else {
			ctx, cancel := context.WithTimeout(p.work, 3*time.Second)
			if p.secondary != nil {
				_ = child.closeTarget(ctx, p.secondary.ID)
			}
			_ = child.closeTarget(ctx, p.root.ID)
			cancel()
		}
	}
	p.child, p.root, p.secondary = nil, nil, nil
	clear(p.frames)
	p.targetEpoch++
	p.width, p.height = 0, 0
	p.pixelScaleX, p.pixelScaleY = 1, 1
	p.frame = nil
	p.sequence++
	p.state = State{URL: p.lastURL}
}

func (m *Manager) closeProcessLocked(process *browserProcess) {
	delete(m.processes, process.child)
	process.child.close()
	_ = os.RemoveAll(process.scratch)
}
