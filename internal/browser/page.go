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
	return m.eventCallLocked(ctx, tgt.Session, "Page.startScreencast", screencastOptions())
}

func screencastOptions() map[string]any {
	return map[string]any{"format": "jpeg", "quality": 75, "maxWidth": 2400, "maxHeight": 1600, "everyNthFrame": 1}
}

func (m *Manager) watch(child *chromium) {
	for {
		event, ok := child.pipe.nextBrowserEvent(m.work)
		if !ok {
			m.childEnded(child)
			return
		}
		if event.frameACK != nil {
			ctx, cancel := context.WithTimeout(m.work, 3*time.Second)
			_ = child.pipe.call(ctx, event.Session, "Page.screencastFrameAck", map[string]int{"sessionId": *event.frameACK}, nil)
			cancel()
			if event.Params == nil {
				continue
			}
		}
		m.onEvent(child, event)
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
		m.onAttachLocked(ctx, process, event)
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

func (m *Manager) onAttachLocked(ctx context.Context, process *browserProcess, event cdpEvent) {
	var a attachment
	if json.Unmarshal(event.Params, &a) != nil {
		return
	}
	if a.Info.Type == "iframe" && event.Session != "" {
		process.attachFrameLocked(ctx, event.Session, a)
		return
	}
	if a.Info.Type != "page" || event.Session != "" {
		return
	}
	if _, ready := process.prepared[a.Info.TargetID]; ready {
		return
	}
	child := process.child
	var opener *pane
	for p := range process.panes {
		if p.root.ID == a.Info.TargetID || p.secondary != nil && p.secondary.ID == a.Info.TargetID {
			return
		}
		if p.root.ID == a.Info.OpenerID {
			opener = p
		}
	}
	if opener == nil && process.creating > 0 {
		if process.unclaimed == nil {
			process.unclaimed = make(map[string]struct{})
		}
		process.unclaimed[a.Info.TargetID] = struct{}{}
		return
	}
	if opener == nil || opener.secondary != nil {
		m.closeUnclaimedPageLocked(ctx, child, a.Info.TargetID)
		return
	}
	root := opener.root
	m.mu.Unlock()
	err := child.prepareTarget(ctx, a)
	m.mu.Lock()
	if err != nil || opener.child != child || opener.root != root || opener.secondary != nil {
		m.closeUnclaimedPageLocked(ctx, child, a.Info.TargetID)
		return
	}
	opener.showPopupLocked(ctx, &pageTarget{ID: a.Info.TargetID, Session: a.Session})
}

func (process *browserProcess) attachFrameLocked(ctx context.Context, parent string, a attachment) {
	p := process.sessionOwner(parent)
	if p == nil {
		return
	}
	root := p.frames[parent]
	if root == "" {
		root = parent
	}
	child := process.child
	p.mu.Unlock()
	err := child.prepareTarget(ctx, a)
	p.mu.Lock()
	if err != nil || p.child != child || process.sessionOwner(parent) != p {
		// A frame may already have navigated away. If it's still present,
		// leaving it paused keeps the protections in force.
		return
	}
	p.frames[a.Session] = root
}

func (m *Manager) closeUnclaimedPageLocked(ctx context.Context, child *chromium, id string) {
	m.mu.Unlock()
	_ = child.closeTarget(ctx, id)
	m.mu.Lock()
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
		p.onFrameLocked(active, event)
	case "Page.frameNavigated", "Page.navigatedWithinDocument", "Page.loadEventFired":
		if active.Session == event.Session {
			paint := event.Method == "Page.loadEventFired"
			if paint {
				p.state.Loading = false
			}
			p.refreshPageLocked(paint)
		}
	case "Page.fileChooserOpened":
		if active.Session == event.Session || p.frames[event.Session] == active.Session {
			p.state.Error = "File selection is disabled in Browser."
		}
	case "Page.javascriptDialogOpening":
		// Native dialogs are outside the streamed surface.
		_ = p.eventCallLocked(ctx, event.Session, "Page.handleJavaScriptDialog", map[string]any{"accept": false})
	}
	p.notifyLocked()
}

func (p *pane) showPopupLocked(ctx context.Context, target *pageTarget) {
	p.endInspectorLocked()
	p.targetEpoch++
	p.invalidateCommandsLocked()
	p.secondary = target
	p.width, p.height = 0, 0
	p.frame = nil
	p.sequence++
	p.refreshPageLocked(false)
	p.notifyLocked()
	epoch, child := p.targetEpoch, p.child
	_ = p.eventCallLocked(ctx, p.root.Session, "Page.stopScreencast", nil)
	if p.child == child && p.targetEpoch == epoch {
		_ = p.captureLocked(ctx, target)
	}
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
	m.invalidateCommandsLocked()
	m.frame = nil
	m.sequence++
	m.refreshPageLocked(false)
	m.notifyLocked()
	_ = m.captureLocked(ctx, m.root)
}

func (m *pane) onFrameLocked(active *pageTarget, event cdpEvent) {
	if event.Session != active.Session {
		return
	}
	var frame struct {
		Data     string `json:"data"`
		Metadata struct{ DeviceWidth, DeviceHeight float64 }
	}
	if json.Unmarshal(event.Params, &frame) != nil {
		return
	}
	m.keepFrameLocked(frame.Data, frame.Metadata.DeviceWidth, frame.Metadata.DeviceHeight)
}

// Send event-triggered commands before releasing the state lock, so a
// concurrent target switch cannot reorder capture and cleanup commands.
func (p *pane) eventCallLocked(ctx context.Context, session, method string, params any) error {
	response, err := p.child.pipe.send(ctx, session, method, params)
	if err != nil {
		return err
	}
	p.mu.Unlock()
	defer p.mu.Lock()
	return response(nil)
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

func (m *pane) keepHistoryLocked(h history) {
	if h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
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
