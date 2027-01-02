package browser

import (
	"context"
	"time"
)

// Navigation events arrive in bursts, often with several iframe events. One
// worker per pane refreshes history and captures a still when a static page
// completes without producing a screencast frame.
func (p *pane) refreshPageLocked(paint bool) {
	p.refreshHistory = true
	p.refreshPaint = p.refreshPaint || paint
	// A still that is being taken shows the page before it was loaded. It must not count as the
	// picture of the loaded one, so another follows.
	// The same goes for the one after a resize.
	if still := p.inputStill; paint && still != nil && still.capturing {
		p.armInputStillLocked(still.session)
	}
	if paint && p.resizeRefresh != nil {
		p.scheduleResizeRefreshLocked()
	}
	if !p.refreshing {
		p.refreshing = true
		go p.refreshPage()
	}
}

func (p *pane) refreshPage() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.child != nil && p.refreshHistory {
		p.refreshDocumentLocked()
	}
	p.refreshing, p.refreshHistory, p.refreshPaint = false, false, false
}

func (p *pane) refreshDocumentLocked() {
	child, session := p.child, p.activeTargetLocked().Session
	epoch, capture := p.targetEpoch, p.captureRevision
	document, navigation, resize := p.documentEpoch, p.navigationEpoch, p.resizeEpoch
	paint := p.refreshPaint
	p.refreshHistory, p.refreshPaint = false, false
	ctx, cancel := context.WithTimeout(p.work, 3*time.Second)
	defer cancel()
	p.mu.Unlock()
	var h history
	err := child.pipe.call(ctx, session, "Page.getNavigationHistory", nil, &h)
	p.mu.Lock()
	if p.child != child || p.targetEpoch != epoch || p.documentEpoch != document {
		return
	}
	if err == nil {
		p.keepHistoryLocked(h)
		p.notifyLocked()
	}
	if !paint || p.captureRevision != capture || p.resizing ||
		p.navigationEpoch != navigation || p.resizeEpoch != resize {
		return
	}
	p.mu.Unlock()
	encoded, width, height := readStill(ctx, child, session)
	data, config, ok := decodeStill(encoded)
	p.mu.Lock()
	if ok && p.child == child && p.targetEpoch == epoch && p.captureRevision == capture &&
		p.documentEpoch == document && p.navigationEpoch == navigation && p.resizeEpoch == resize && !p.resizing {
		p.captureRevision++
		if p.keepImageLocked(data, config.Width, config.Height, width, height) {
			p.notifyLocked()
		}
	}
}

func readViewport(ctx context.Context, child *chromium, session string) (float64, float64, error) {
	var layout struct {
		Viewport struct{ ClientWidth, ClientHeight float64 } `json:"cssVisualViewport"`
	}
	err := child.pipe.call(ctx, session, "Page.getLayoutMetrics", nil, &layout)
	return layout.Viewport.ClientWidth, layout.Viewport.ClientHeight, err
}

func readStill(ctx context.Context, child *chromium, session string) (string, float64, float64) {
	width, height, err := readViewport(ctx, child, session)
	if err != nil {
		return "", 0, 0
	}
	return captureViewportStill(ctx, child, session, width, height), width, height
}

// DevTools can override the viewport between separate layout and capture
// commands. Compare CSS dimensions on both sides of the still, since the
// JPEG raster may use a different device scale.
func captureViewportStill(ctx context.Context, child *chromium, session string, width, height float64) string {
	data, err := captureStill(ctx, child, session)
	if err != nil {
		return ""
	}
	afterWidth, afterHeight, err := readViewport(ctx, child, session)
	if err != nil || width != afterWidth || height != afterHeight {
		return ""
	}
	return data
}
