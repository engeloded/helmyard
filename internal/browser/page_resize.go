package browser

import (
	"context"
	"math"
	"time"
)

const resizeSettle = 120 * time.Millisecond

type resizeRefresh struct {
	timer                       *time.Timer
	cancel                      context.CancelFunc
	child                       *chromium
	epoch, navigation, document uint64
}

func (p *pane) cancelResizeRefreshLocked() bool {
	if refresh := p.resizeRefresh; refresh != nil {
		refresh.timer.Stop()
		refresh.cancel()
		p.resizeRefresh = nil
		return true
	}
	return false
}

func (p *pane) scheduleResizeRefreshLocked() {
	p.cancelResizeRefreshLocked()
	ctx, cancel := context.WithCancel(p.work)
	refresh := &resizeRefresh{
		cancel: cancel, child: p.child, epoch: p.targetEpoch,
		navigation: p.navigationEpoch, document: p.documentEpoch,
	}
	session := p.activeTargetLocked().Session
	refresh.timer = time.AfterFunc(resizeSettle, func() {
		p.refreshResizedPage(ctx, refresh, session)
	})
	p.resizeRefresh = refresh
}

func (p *pane) refreshResizedPage(ctx context.Context, refresh *resizeRefresh, session string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() {
		if p.resizeRefresh == refresh {
			p.cancelResizeRefreshLocked()
		}
	}()
	// An old-sized screencast can arrive during the first still. Give the
	// latest geometry one more chance while preserving capture order.
	for range 2 {
		if !p.captureResizedPageLocked(ctx, refresh, session) {
			return
		}
	}
}

// Request a retry only when another capture arrived with different dimensions.
func (p *pane) captureResizedPageLocked(ctx context.Context, refresh *resizeRefresh, session string) bool {
	if !p.currentResizeRefreshLocked(refresh) {
		return false
	}
	p.mu.Unlock()
	width, height, err := readViewport(ctx, refresh.child, session)
	p.mu.Lock()
	if err != nil || width <= 0 || height <= 0 || !p.currentResizeRefreshLocked(refresh) || p.frameMatchesViewportLocked(width, height) {
		return false
	}

	revision := p.captureRevision
	started := time.Now()
	p.mu.Unlock()
	encoded := captureViewportStill(ctx, refresh.child, session, width, height)
	data, config, ok := decodeStill(encoded)
	p.mu.Lock()
	if !p.currentResizeRefreshLocked(refresh) {
		return false
	}
	if p.captureRevision != revision {
		return !p.frameMatchesViewportLocked(width, height)
	}
	if !ok {
		return false
	}
	p.captureRevision++
	if p.frameCutoff.epoch != refresh.epoch {
		p.frameCutoff = frameCutoff{epoch: refresh.epoch}
	}
	p.frameCutoff.started = started
	if p.keepImageLocked(data, config.Width, config.Height, width, height) {
		p.notifyLocked()
	}
	return false
}

func (p *pane) frameMatchesViewportLocked(width, height float64) bool {
	return len(p.frame) != 0 && math.Abs(p.frameViewportWidth-width) <= 1 && math.Abs(p.frameViewportHeight-height) <= 1
}

func (p *pane) currentResizeRefreshLocked(refresh *resizeRefresh) bool {
	return p.resizeRefresh == refresh && p.child == refresh.child && p.targetEpoch == refresh.epoch &&
		p.navigationEpoch == refresh.navigation && p.documentEpoch == refresh.document
}
