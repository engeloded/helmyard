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

func (m *Manager) captureLocked(ctx context.Context, tgt *pageTarget) error {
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
	if m.child != child {
		return
	}
	m.stopLocked()
	m.disconnectLocked()
}

func (m *Manager) onEvent(child *chromium, event cdpEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.child != child {
		return
	}
	ctx, cancel := context.WithTimeout(m.work, 3*time.Second)
	defer cancel()
	active := m.activeTargetLocked()
	switch event.Method {
	case "Target.attachedToTarget":
		m.onAttachLocked(ctx, event)
	case "Target.detachedFromTarget":
		var value struct {
			Session string `json:"sessionId"`
		}
		_ = json.Unmarshal(event.Params, &value)
		if m.secondary != nil && m.secondary.Session == value.Session {
			m.showPrimaryLocked(ctx)
		} else if m.child.root.Session == value.Session {
			m.stopLocked()
			m.disconnectLocked()
		}
	case "Page.screencastFrame":
		m.onFrameLocked(ctx, active, event)
	case "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.loadEventFired":
		if active.Session == event.Session {
			m.readHistoryLocked(ctx)
			if event.Method == "Page.loadEventFired" {
				m.state.Loading = false
				m.firstPaintLocked(ctx, active.Session)
			}
		}
	case "Browser.downloadWillBegin":
		m.state.Error = "Downloads are disabled in Browser."
	case "Page.fileChooserOpened":
		m.state.Error = "File selection is disabled in Browser."
	case "Page.javascriptDialogOpening":
		// The streamed surface includes web content only, so native dialogs
		// would otherwise leave the viewer stuck.
		_ = child.pipe.call(ctx, event.Session, "Page.handleJavaScriptDialog", map[string]any{"accept": false}, nil)
	default:
		return
	}
	m.notifyLocked()
}

func (m *Manager) onAttachLocked(ctx context.Context, event cdpEvent) {
	var a attachment
	if json.Unmarshal(event.Params, &a) != nil {
		return
	}
	if a.Info.Type == "iframe" && event.Session != "" {
		if err := m.child.prepareTarget(ctx, a); err != nil {
			m.stopLocked()
			m.disconnectLocked()
		}
		return
	}
	if a.Info.Type != "page" || event.Session != "" || a.Info.TargetID == m.child.root.ID {
		return
	}
	if m.secondary != nil || a.Info.OpenerID != m.child.root.ID {
		_ = m.child.pipe.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": a.Info.TargetID}, nil)
		return
	}
	if err := m.child.prepareTarget(ctx, a); err != nil {
		_ = m.child.pipe.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": a.Info.TargetID}, nil)
		return
	}
	_ = m.child.pipe.call(ctx, m.child.root.Session, "Page.stopScreencast", nil, nil)
	m.endInspectorLocked()
	m.targetEpoch++
	m.secondary = &pageTarget{ID: a.Info.TargetID, Session: a.Session}
	m.frame = nil
	m.sequence++
	_ = m.captureLocked(ctx, m.secondary)
	m.readHistoryLocked(ctx)
}

func (m *Manager) showPrimaryLocked(ctx context.Context) {
	m.endInspectorLocked()
	m.secondary = nil
	m.targetEpoch++
	m.frame = nil
	m.sequence++
	_ = m.captureLocked(ctx, m.child.root)
	m.readHistoryLocked(ctx)
}

func (m *Manager) returnLocked(ctx context.Context) error {
	if m.secondary == nil {
		return nil
	}
	if err := m.child.pipe.call(ctx, "", "Target.closeTarget", map[string]string{"targetId": m.secondary.ID}, nil); err != nil {
		return err
	}
	m.showPrimaryLocked(ctx)
	return nil
}

func (m *Manager) onFrameLocked(ctx context.Context, active *pageTarget, event cdpEvent) {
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
func (m *Manager) firstPaintLocked(ctx context.Context, session string) {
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

func (m *Manager) keepFrameLocked(encoded string, width, height float64) {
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

func (m *Manager) historyLocked(ctx context.Context) (history, error) {
	var h history
	err := m.child.pipe.call(ctx, m.activeTargetLocked().Session, "Page.getNavigationHistory", nil, &h)
	return h, err
}

func (m *Manager) readHistoryLocked(ctx context.Context) {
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

func (m *Manager) navigateLocked(ctx context.Context, raw string) (bool, error) {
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
