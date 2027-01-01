package browser

import (
	"context"
	"image"
	"time"
)

// Chromium can leave the screencast behind the page for good after input: it
// sends no frame for the final state. Once the frames of a page that was sent
// input have been quiet for this long, one still shows where it ended up.
const inputQuiet = 250 * time.Millisecond

// A busy page can send a frame that is behind as well while its still is taken.
// The limit ends this for a capture that causes a frame each time.
const maxInputStills = 3

// inputStill is the one still a pane may owe its viewers after input. Only
// input creates it, so the frame a capture can cause never asks for another.
type inputStill struct {
	timer                     *time.Timer
	cancel                    context.CancelFunc
	child                     *chromium
	session                   string
	epoch, navigation, resize uint64
	quietSince                time.Time
	capturing                 bool
	taken                     int
}

// Hovering changes little and moves often, so a move counts only while a
// button is held.
func inputArmsStill(cmd Command) bool {
	return cmd.Kind != "mouse" || cmd.Type != "mouseMoved" || cmd.Buttons != 0
}

func (p *pane) cancelInputStillLocked() {
	if still := p.inputStill; still != nil {
		still.timer.Stop()
		still.cancel()
		p.inputStill = nil
	}
}

// Input and frames both restart the quiet period of a waiting still.
func (p *pane) postponeInputStillLocked() {
	if p.inputStill != nil {
		p.inputStill.quietSince = time.Now()
	}
}

func (p *pane) armInputStillLocked(session string) {
	if still := p.inputStill; still != nil && !still.capturing && p.currentInputStillLocked(still) {
		p.postponeInputStillLocked()
		return
	}
	// A still taken before this input may not show its effect.
	p.cancelInputStillLocked()
	ctx, cancel := context.WithCancel(p.work)
	still := &inputStill{
		cancel: cancel, child: p.child, session: session, epoch: p.targetEpoch,
		navigation: p.navigationEpoch, resize: p.resizeEpoch, quietSince: time.Now(),
	}
	still.timer = time.AfterFunc(inputQuiet, func() { p.takeInputStill(ctx, still) })
	p.inputStill = still
}

func (p *pane) currentInputStillLocked(still *inputStill) bool {
	return p.inputStill == still && p.child == still.child && p.targetEpoch == still.epoch &&
		p.navigationEpoch == still.navigation && p.resizeEpoch == still.resize && !p.resizing
}

func (p *pane) takeInputStill(ctx context.Context, still *inputStill) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inputStill != still {
		return
	}
	// A page that keeps sending frames is fresh and needs no still yet.
	if wait := inputQuiet - time.Since(still.quietSince); wait > 0 {
		still.timer.Reset(wait)
		return
	}
	if p.currentInputStillLocked(still) && len(p.views) != 0 {
		still.capturing = true
		still.taken++
		overtaken := p.captureInputStillLocked(ctx, still)
		still.capturing = false
		if overtaken && still.taken < maxInputStills && p.inputStill == still {
			still.quietSince = time.Now()
			still.timer.Reset(inputQuiet)
			return
		}
	}
	if p.inputStill == still {
		p.cancelInputStillLocked()
	}
}

// A frame or a new document during the capture makes the still obsolete, which is
// what it reports.
func (p *pane) captureInputStillLocked(ctx context.Context, still *inputStill) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	revision, document := p.captureRevision, p.documentEpoch
	p.mu.Unlock()
	var data []byte
	var config image.Config
	var ok bool
	var started time.Time
	width, height, err := readViewport(ctx, still.child, still.session)
	if err == nil && width > 0 && height > 0 {
		started = time.Now()
		data, config, ok = decodeStill(captureViewportStill(ctx, still.child, still.session, width, height))
	}
	p.mu.Lock()
	if p.captureRevision != revision || p.documentEpoch != document {
		return true
	}
	if ok && p.currentInputStillLocked(still) {
		p.keepStillLocked(started, data, config, width, height)
	}
	return false
}
