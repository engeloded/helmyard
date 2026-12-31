package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
	"strings"
	"time"
)

func (m *pane) captureLocked(ctx context.Context, tgt *pageTarget) error {
	return m.child.pipe.call(ctx, tgt.Session, "Page.startScreencast", map[string]any{
		"format": "jpeg", "quality": 75, "maxWidth": 2400, "maxHeight": 1600, "everyNthFrame": 1,
	}, nil)
}

func browserEvent(e cdpEvent) bool {
	switch e.Method {
	case "Target.attachedToTarget", "Target.detachedFromTarget",
		"Page.screencastFrame", "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.loadEventFired",
		"Browser.downloadWillBegin", "Page.fileChooserOpened", "Page.javascriptDialogOpening":
		return true
	}
	return false
}

func (m *Manager) watch(child *chromium) {
	for {
		select {
		case <-child.done:
			m.childEnded(child)
			return
		case event, ok := <-child.events:
			if !ok {
				m.childEnded(child)
				return
			}
			m.onEvent(child, event)
		}
	}
}

func (m *Manager) childEnded(child *chromium) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if process := m.processes[child]; process != nil {
		for p := range process.panes {
			p.disconnectLocked()
			p.stopLocked()
			p.setIdleLocked()
		}
	}
}

func (m *Manager) onEvent(child *chromium, event cdpEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	process := m.processes[child]
	if process == nil {
		return
	}
	ctx, cancel := context.WithTimeout(m.work, 3*time.Second)
	defer cancel()
	switch event.Method {
	case "Target.attachedToTarget":
		process.onAttachLocked(ctx, event)
	case "Target.detachedFromTarget":
		var value struct {
			Session string `json:"sessionId"`
		}
		if json.Unmarshal(event.Params, &value) == nil {
			if p := process.sessionOwner(value.Session); p != nil {
				p.onDetachLocked(ctx, value.Session)
			}
		}
	case "Browser.downloadWillBegin":
		var value struct {
			Frame string `json:"frameId"`
		}
		if json.Unmarshal(event.Params, &value) == nil {
			for p := range process.panes {
				if p.activeTargetLocked().ID == value.Frame {
					p.state.Error = "Downloads are disabled in Browser."
					p.notifyLocked()
				}
			}
		}
	default:
		if p := process.sessionOwner(event.Session); p != nil {
			p.onPageEventLocked(ctx, event)
		}
	}
}

func (process *browserProcess) sessionOwner(session string) *pane {
	for p := range process.panes {
		if p.root.Session == session || p.secondary != nil && p.secondary.Session == session || p.frames[session] != "" {
			return p
		}
	}
	return nil
}

func (process *browserProcess) onAttachLocked(ctx context.Context, event cdpEvent) {
	var a attachment
	if json.Unmarshal(event.Params, &a) != nil {
		return
	}
	child := process.child
	if a.Info.Type == "iframe" && event.Session != "" {
		if p := process.sessionOwner(event.Session); p != nil {
			if err := child.prepareTarget(ctx, a); err != nil {
				// A frame may already have navigated away. If it's still present,
				// leaving it paused keeps the protections in force.
				return
			}
			root := p.frames[event.Session]
			if root == "" {
				root = event.Session
			}
			p.frames[a.Session] = root
		}
		return
	}
	if a.Info.Type != "page" || event.Session != "" {
		return
	}
	var opener *pane
	for p := range process.panes {
		if p.root.ID == a.Info.TargetID || p.secondary != nil && p.secondary.ID == a.Info.TargetID {
			return
		}
		if p.root.ID == a.Info.OpenerID {
			opener = p
		}
	}
	if opener == nil || opener.secondary != nil || child.prepareTarget(ctx, a) != nil {
		_ = child.closeTarget(ctx, a.Info.TargetID)
		return
	}
	opener.showPopupLocked(ctx, &pageTarget{ID: a.Info.TargetID, Session: a.Session})
}

func (p *pane) onDetachLocked(ctx context.Context, session string) {
	switch {
	case p.secondary != nil && p.secondary.Session == session:
		p.showPrimaryLocked(ctx)
	case p.root.Session == session:
		p.disconnectLocked()
		p.stopLocked()
		p.setIdleLocked()
	default:
		delete(p.frames, session)
	}
	p.notifyLocked()
}

func (p *pane) onPageEventLocked(ctx context.Context, event cdpEvent) {
	active := p.activeTargetLocked()
	switch event.Method {
	case "Page.screencastFrame":
		p.onFrameLocked(ctx, active, event)
	case "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.loadEventFired":
		if active.Session == event.Session {
			p.readHistoryLocked(ctx)
			if event.Method == "Page.loadEventFired" {
				p.state.Loading = false
				p.firstPaintLocked(ctx, active.Session)
			}
		}
	case "Page.fileChooserOpened":
		if active.Session == event.Session || p.frames[event.Session] == active.Session {
			p.state.Error = "File selection is disabled in Browser."
		}
	case "Page.javascriptDialogOpening":
		// Native dialogs are outside the streamed surface.
		_ = p.child.pipe.call(ctx, event.Session, "Page.handleJavaScriptDialog", map[string]any{"accept": false}, nil)
	}
	p.notifyLocked()
}

func (p *pane) showPopupLocked(ctx context.Context, target *pageTarget) {
	_ = p.child.pipe.call(ctx, p.root.Session, "Page.stopScreencast", nil, nil)
	p.endInspectorLocked()
	p.targetEpoch++
	p.secondary = target
	p.width, p.height = 0, 0
	p.frame = nil
	p.sequence++
	_ = p.captureLocked(ctx, target)
	p.readHistoryLocked(ctx)
	p.notifyLocked()
}

func (m *pane) showPrimaryLocked(ctx context.Context) {
	m.endInspectorLocked()
	for session, parent := range m.frames {
		if parent == m.secondary.Session {
			delete(m.frames, session)
		}
	}
	m.secondary = nil
	m.width, m.height = 0, 0
	m.targetEpoch++
	m.frame = nil
	m.sequence++
	_ = m.captureLocked(ctx, m.root)
	m.readHistoryLocked(ctx)
}

func (m *pane) returnLocked(ctx context.Context) error {
	if m.secondary == nil {
		return nil
	}
	if err := m.child.closeTarget(ctx, m.secondary.ID); err != nil {
		return err
	}
	m.showPrimaryLocked(ctx)
	return nil
}

func (m *pane) onFrameLocked(ctx context.Context, active *pageTarget, event cdpEvent) {
	var frame struct {
		ID       int    `json:"sessionId"`
		Data     string `json:"data"`
		Metadata struct{ DeviceWidth, DeviceHeight float64 }
	}
	if json.Unmarshal(event.Params, &frame) != nil {
		return
	}
	_ = m.child.pipe.call(ctx, event.Session, "Page.screencastFrameAck", map[string]int{"sessionId": frame.ID}, nil)
	if event.Session != active.Session || len(frame.Data) > 6<<20 {
		return
	}
	m.keepFrameLocked(frame.Data, frame.Metadata.DeviceWidth, frame.Metadata.DeviceHeight)
}

// A navigation can complete without another screencast frame for a static page.
func (m *pane) firstPaintLocked(ctx context.Context, session string) {
	var layout struct {
		Viewport struct{ ClientWidth, ClientHeight float64 } `json:"cssVisualViewport"`
	}
	if m.child.pipe.call(ctx, session, "Page.getLayoutMetrics", nil, &layout) != nil {
		return
	}
	data, err := captureStill(ctx, m.child, session)
	if err == nil {
		m.keepFrameLocked(data, layout.Viewport.ClientWidth, layout.Viewport.ClientHeight)
	}
}

func captureStill(ctx context.Context, child *chromium, session string) (string, error) {
	var result struct{ Data string }
	err := child.pipe.call(ctx, session, "Page.captureScreenshot", map[string]any{
		"format": "jpeg", "quality": 75, "captureBeyondViewport": false,
	}, &result)
	return result.Data, err
}

func (m *pane) keepFrameLocked(encoded string, width, height float64) {
	if len(encoded) > 6<<20 {
		return
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return
	}
	m.pixelScaleX, m.pixelScaleY = 1, 1
	if width > 0 && height > 0 {
		m.pixelScaleX = width / float64(config.Width)
		m.pixelScaleY = height / float64(config.Height)
	}
	m.frame = data
	m.sequence++
}

type history struct {
	CurrentIndex int `json:"currentIndex"`
	Entries      []struct {
		ID    int
		URL   string
		Title string
	} `json:"entries"`
}

func (m *pane) historyLocked(ctx context.Context) (history, error) {
	var h history
	err := m.child.pipe.call(ctx, m.activeTargetLocked().Session, "Page.getNavigationHistory", nil, &h)
	return h, err
}

func (m *pane) readHistoryLocked(ctx context.Context) {
	h, err := m.historyLocked(ctx)
	if err != nil || h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
		return
	}
	entry := h.Entries[h.CurrentIndex]
	m.state.Back = h.CurrentIndex > 0
	m.state.Title = entry.Title
	if _, err := parseAddress(entry.URL); err == nil {
		m.state.URL = entry.URL
		if m.secondary == nil {
			m.lastURL = entry.URL
		}
	} else if entry.URL == "about:blank" {
		m.state.URL = ""
	}
}

func (m *pane) navigateLocked(ctx context.Context, raw string) (bool, error) {
	m.state.Loading = true
	m.state.Error = ""
	var result struct{ ErrorText string }
	if err := m.child.pipe.call(ctx, m.activeTargetLocked().Session, "Page.navigate", map[string]string{"url": raw}, &result); err != nil {
		m.state.Loading = false
		return false, navigationCommandError(err)
	}
	if result.ErrorText != "" && result.ErrorText != "net::ERR_ABORTED" {
		m.state.Loading = false
		return false, navigationError(result.ErrorText)
	}
	m.readHistoryLocked(ctx)
	return true, nil
}

func navigationCommandError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Chromium timed out waiting for this address")
	case errors.Is(err, errCDPClosed):
		return errCDPClosed
	default:
		return errors.New("Chromium could not navigate to this address")
	}
}

func navigationError(detail string) error {
	switch {
	case detail == "net::ERR_NAME_NOT_RESOLVED":
		return errLookup
	case detail == "net::ERR_TIMED_OUT", detail == "net::ERR_CONNECTION_TIMED_OUT":
		return errors.New("Chromium timed out connecting to this address")
	case strings.Contains(detail, "ERR_CERT"), strings.Contains(detail, "ERR_SSL"):
		return errors.New("Chromium rejected this site's TLS connection")
	case strings.Contains(detail, "PROXY"), strings.Contains(detail, "TUNNEL"):
		return errNetwork
	default:
		return errors.New("Chromium could not load this address")
	}
}
