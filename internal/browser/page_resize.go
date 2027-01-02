package browser

import (
	"context"
	"math"
	"time"
)

const resizeSettle = 120 * time.Millisecond

// A page can change its address all the time. The limit ends the refreshes that each change puts off.
const maxResizeRefreshes = 5

type resizeRefresh struct {
	timer                       *time.Timer
	cancel                      context.CancelFunc
	child                       *chromium
	epoch, navigation, document uint64
	putOff                      int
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
		if p.resizeRefresh != refresh {
			return
		}
		p.cancelResizeRefreshLocked()
		// A page that loaded meanwhile needs its picture at the new size as well.
		if p.child == refresh.child && p.targetEpoch == refresh.epoch &&
			(p.navigationEpoch != refresh.navigation || p.documentEpoch != refresh.document) {
			if putOff := refresh.putOff + 1; putOff < maxResizeRefreshes {
				p.scheduleResizeRefreshLocked()
				p.resizeRefresh.putOff = putOff
			}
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
	p.keepStillLocked(started, data, config, width, height)
	return false
}

// Right after a resize, Chromium can send the page at its new size but scaled down to the old
// window, and nothing better until the page paints again.
func (p *pane) frameMatchesViewportLocked(width, height float64) bool {
	scale := max(1, width/maxScreencastWidth, height/maxScreencastHeight)
	return len(p.frame) != 0 && math.Abs(p.frameViewportWidth-width) <= 1 && math.Abs(p.frameViewportHeight-height) <= 1 &&
		max(p.pixelScaleX, p.pixelScaleY) <= scale*1.01
}

func (p *pane) currentResizeRefreshLocked(refresh *resizeRefresh) bool {
	return p.resizeRefresh == refresh && p.child == refresh.child && p.targetEpoch == refresh.epoch &&
		p.navigationEpoch == refresh.navigation && p.documentEpoch == refresh.document
}
