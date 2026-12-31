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
	paint := p.refreshPaint
	p.refreshHistory, p.refreshPaint = false, false
	ctx, cancel := context.WithTimeout(p.work, 3*time.Second)
	defer cancel()
	p.mu.Unlock()
	var h history
	err := child.pipe.call(ctx, session, "Page.getNavigationHistory", nil, &h)
	p.mu.Lock()
	if p.child != child || p.targetEpoch != epoch {
		return
	}
	if err == nil {
		p.keepHistoryLocked(h)
		p.notifyLocked()
	}
	if !paint || p.captureRevision != capture {
		return
	}
	p.mu.Unlock()
	data, width, height := readStill(ctx, child, session)
	p.mu.Lock()
	if data != "" && p.child == child && p.targetEpoch == epoch && p.captureRevision == capture {
		p.keepFrameLocked(data, width, height)
		p.notifyLocked()
	}
}

func readStill(ctx context.Context, child *chromium, session string) (string, float64, float64) {
	var layout struct {
		Viewport struct{ ClientWidth, ClientHeight float64 } `json:"cssVisualViewport"`
	}
	if child.pipe.call(ctx, session, "Page.getLayoutMetrics", nil, &layout) != nil {
		return "", 0, 0
	}
	data, err := captureStill(ctx, child, session)
	if err != nil {
		return "", 0, 0
	}
	return data, layout.Viewport.ClientWidth, layout.Viewport.ClientHeight
}
