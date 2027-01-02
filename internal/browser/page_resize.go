package browser

import (
	"context"
	"math"
	"time"
)

const resizeSettle = 120 * time.Millisecond

// A new document and a late frame of the old size can each overtake a still.
const maxResizeStills = 3

type resizeRefresh struct {
	timer  *time.Timer
	cancel context.CancelFunc
	child  *chromium
	epoch  uint64
	// taking is set once the page is being looked at.
	taking bool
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
	refresh := &resizeRefresh{cancel: cancel, child: p.child, epoch: p.targetEpoch}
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
	refresh.taking = true
	// Give the latest geometry another chance while preserving capture order.
	for range maxResizeStills {
		if !p.captureResizedPageLocked(ctx, refresh, session) {
			return
		}
	}
}

// Request a retry when the page changed meanwhile, or another capture arrived with different dimensions.
// A page that loads right after the resize still needs the refresh: a late frame of the old size can
// stop the still of its load.
func (p *pane) captureResizedPageLocked(ctx context.Context, refresh *resizeRefresh, session string) bool {
	if !p.currentResizeRefreshLocked(refresh) {
		return false
	}
	document, navigation := p.documentEpoch, p.navigationEpoch
	p.mu.Unlock()
	width, height, err := readViewport(ctx, refresh.child, session)
	p.mu.Lock()
	if err != nil || width <= 0 || height <= 0 || !p.currentResizeRefreshLocked(refresh) || p.frameMatchesViewportLocked(width, height) {
		return false
	}
	if p.documentEpoch != document || p.navigationEpoch != navigation {
		return true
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
	if p.captureRevision != revision || p.documentEpoch != document || p.navigationEpoch != navigation {
		return !p.frameMatchesViewportLocked(width, height)
	}
	if !ok {
		return false
	}
	p.keepStillLocked(started, data, config, width, height)
	return false
}

// Right after a resize, Chromium can send the page at its new size but scaled down to the old
// window, and nothing better until the page paints again. A pixel is left for rounding.
func (p *pane) frameMatchesViewportLocked(width, height float64) bool {
	if len(p.frame) == 0 || math.Abs(p.frameViewportWidth-width) > 1 || math.Abs(p.frameViewportHeight-height) > 1 {
		return false
	}
	scale := max(1, width/maxScreencastWidth, height/maxScreencastHeight)
	return p.frameViewportWidth/p.pixelScaleX >= width/scale-1 && p.frameViewportHeight/p.pixelScaleY >= height/scale-1
}

func (p *pane) currentResizeRefreshLocked(refresh *resizeRefresh) bool {
	return p.resizeRefresh == refresh && p.child == refresh.child && p.targetEpoch == refresh.epoch
}
