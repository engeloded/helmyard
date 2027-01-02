package browser

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"math"
	"time"
)

const maxEncodedJPEGBytes = 6 << 20
const maxJPEGBytes = maxEncodedJPEGBytes * 3 / 4

// A root target can resume after showing a popup. The capture boundary also
// excludes old frames the visual worker already removed from its inbox.
type frameCutoff struct {
	epoch, sequence uint64
	started         time.Time
	latest          compositorCapture
}

type compositorCapture struct {
	Wall      float64 `json:"timestamp"`
	Monotonic float64 `json:"monotonicTimestamp"`
	received  time.Time
}

func (capture compositorCapture) precedes(other compositorCapture) bool {
	return capture.Monotonic > 0 && other.Monotonic > 0 && capture.Monotonic < other.Monotonic
}

func (capture compositorCapture) beforeRestart(started time.Time) bool {
	const horizon = 2 * time.Second
	elapsed := capture.received.Sub(started)
	if started.IsZero() || elapsed < 0 || elapsed > horizon {
		return false
	}
	// Chromium's wall timestamp describes expected presentation. Use it only
	// near a restart and only while the host wall clock agrees with elapsed time.
	wallElapsed := capture.received.Round(0).Sub(started.Round(0))
	if (wallElapsed - elapsed).Abs() > 25*time.Millisecond {
		return false
	}
	receivedWall := float64(capture.received.UnixNano()) / float64(time.Second)
	startedWall := float64(started.UnixNano()) / float64(time.Second)
	return math.Abs(receivedWall-capture.Wall) <= horizon.Seconds() && capture.Wall < startedWall
}

func (cutoff *frameCutoff) accept(epoch uint64, capture compositorCapture) bool {
	if cutoff.epoch != epoch {
		*cutoff = frameCutoff{epoch: epoch}
	}
	if capture.beforeRestart(cutoff.started) || capture.precedes(cutoff.latest) {
		return false
	}
	if capture.Monotonic > 0 {
		cutoff.latest = capture
	}
	return true
}

func (m *Manager) watchFrames(child *chromium) {
	for {
		event, ok := child.pipe.nextBrowserFrame(m.work)
		if !ok {
			return
		}
		m.presentFrame(child, event)
	}
}

func (m *Manager) presentFrame(child *chromium, event cdpEvent) {
	m.mu.Lock()
	process := m.processes[child]
	if process == nil {
		m.mu.Unlock()
		return
	}
	p := process.sessionOwner(event.Session)
	if p == nil || p.activeTargetLocked().Session != event.Session ||
		p.frameCutoff.epoch == p.targetEpoch && event.frameSequence <= p.frameCutoff.sequence {
		m.mu.Unlock()
		return
	}
	epoch := p.targetEpoch
	m.mu.Unlock()

	data, err := base64.StdEncoding.DecodeString(event.image.data)
	if err != nil {
		return
	}
	config, ok := frameConfig(data)
	if !ok {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if p.child == child && p.targetEpoch == epoch && p.frameCutoff.accept(epoch, event.capture) {
		p.captureRevision++
		p.postponeInputStillLocked()
		if p.keepImageLocked(data, config.Width, config.Height, event.image.width, event.image.height) {
			p.notifyLocked()
		}
	}
}

// Publish a still of the current target. Frames the compositor captured before
// it began may arrive later and must not replace it.
func (p *pane) keepStillLocked(started time.Time, data []byte, config image.Config, width, height float64) {
	p.captureRevision++
	if p.frameCutoff.epoch != p.targetEpoch {
		p.frameCutoff = frameCutoff{epoch: p.targetEpoch}
	}
	p.frameCutoff.started = started
	if p.keepImageLocked(data, config.Width, config.Height, width, height) {
		p.notifyLocked()
	}
}

func frameConfig(data []byte) (image.Config, bool) {
	if len(data) == 0 || len(data) > maxJPEGBytes {
		return image.Config{}, false
	}
	dimensions, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || dimensions.Width <= 0 || dimensions.Height <= 0 {
		return image.Config{}, false
	}
	return dimensions, true
}

func decodeStill(encoded string) ([]byte, image.Config, bool) {
	if len(encoded) > maxEncodedJPEGBytes {
		return nil, image.Config{}, false
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, image.Config{}, false
	}
	config, ok := frameConfig(data)
	return data, config, ok
}

func (p *pane) keepImageLocked(data []byte, imageWidth, imageHeight int, width, height float64) bool {
	p.frameViewportWidth, p.frameViewportHeight = width, height
	p.pixelScaleX, p.pixelScaleY = 1, 1
	if width > 0 && height > 0 {
		p.pixelScaleX = width / float64(imageWidth)
		p.pixelScaleY = height / float64(imageHeight)
	}
	if bytes.Equal(p.frame, data) {
		return false
	}
	p.frame = data
	p.sequence++
	return true
}
