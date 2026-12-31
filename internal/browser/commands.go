package browser

import (
	"context"
	"errors"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"
)

type Command struct {
	Kind       string  `json:"kind"`
	URL        string  `json:"url"`
	Approve    bool    `json:"approve"`
	Add        bool    `json:"add"`
	Type       string  `json:"type"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Button     string  `json:"button"`
	Buttons    int     `json:"buttons"`
	DeltaX     float64 `json:"deltaX"`
	DeltaY     float64 `json:"deltaY"`
	ClickCount int     `json:"clickCount"`
	Key        string  `json:"key"`
	Code       string  `json:"code"`
	Text       string  `json:"text"`
	Modifiers  int     `json:"modifiers"`
}

func (v *View) Send(ctx context.Context, cmd Command) {
	m := v.p
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.views[v.ID] != v || ctx.Err() != nil {
		return
	}
	if cmd.Kind == "take" {
		if m.owner != v.ID {
			if owner := m.views[m.owner]; owner != nil {
				owner.clipboard = nil
			}
			m.endInspectorLocked()
		}
		m.owner = v.ID
		m.notifyLocked()
		return
	}
	if m.owner != v.ID {
		return
	}
	if m.child == nil {
		m.state.Error = "Reopen Browser to connect to Chromium."
		m.notifyLocked()
		return
	}
	var err error
	switch cmd.Kind {
	case "mouse", "key", "text":
		child, epoch := m.child, m.targetEpoch
		var response func(any) error
		response, err = m.sendInputLocked(ctx, m.activeTargetLocked().Session, cmd)
		if response != nil {
			// Target and dialog events can be needed to finish a trusted click.
			// The input is already written under the current view's lease.
			m.mu.Unlock()
			err = response(nil)
			m.mu.Lock()
			if m.views[v.ID] != v || m.owner != v.ID || m.child != child || m.targetEpoch != epoch {
				return
			}
		}
	default:
		err = m.commandLocked(ctx, v, cmd)
	}
	if err != nil {
		m.state.Error = err.Error()
	}
	m.notifyLocked()
}

func (m *pane) commandLocked(ctx context.Context, v *View, cmd Command) error {
	session := m.activeTargetLocked().Session
	switch cmd.Kind {
	case "navigate":
		return m.enteredLocked(ctx, v, cmd)
	case "back":
		h, err := m.historyLocked(ctx)
		if err != nil || h.CurrentIndex <= 0 || h.CurrentIndex >= len(h.Entries) {
			return err
		}
		m.state.Error = ""
		return m.child.pipe.call(ctx, session, "Page.navigateToHistoryEntry", map[string]int{"entryId": h.Entries[h.CurrentIndex-1].ID}, nil)
	case "reload":
		m.state.Error = ""
		return m.child.pipe.call(ctx, session, "Page.reload", nil, nil)
	case "return":
		return m.returnLocked(ctx)
	case "resize":
		return m.resizeLocked(ctx, cmd.Width, cmd.Height)
	case "copy":
		v.clipboard = m.copySelection(ctx, session)
		return nil
	default:
		return errors.New("Unknown Browser command")
	}
}

func (m *pane) enteredLocked(ctx context.Context, v *View, cmd Command) error {
	ep, err := parseAddress(cmd.URL)
	if err != nil {
		return err
	}
	if cmd.Approve {
		return m.approveLocked(ctx, v, cmd.URL, ep, cmd.Add)
	}
	v.approval, v.prompt = nil, nil
	if len(m.policy.approved[ep]) != 0 {
		_, err := m.navigateLocked(ctx, cmd.URL)
		return err
	}
	// Leave room for the system resolver to retry after a five-second stall.
	checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dev, ips, err := m.policy.classify(checkCtx, ep)
	if err != nil {
		return err
	}
	if !dev {
		if m.policy.approved != nil {
			if err := m.changeScopeLocked(ctx, nil, "public"); err != nil {
				return err
			}
		}
		_, err := m.navigateLocked(ctx, cmd.URL)
		return err
	}
	v.approval = &pendingApproval{url: cmd.URL, address: ep, ips: ips, expires: time.Now().Add(2 * time.Minute)}
	v.prompt = &Approval{Kind: "approve", URL: cmd.URL, Origin: ep.origin(), CanAdd: m.policy.approved != nil && m.lastURL != "" && len(m.policy.approved) < 8}
	for _, ip := range ips {
		v.prompt.Addresses = append(v.prompt.Addresses, ip.String())
	}
	return nil
}

func (m *pane) approveLocked(ctx context.Context, v *View, raw string, ep endpoint, add bool) error {
	approval := v.approval
	v.approval, v.prompt = nil, nil
	if approval == nil || approval.url != raw || approval.address != ep || time.Now().After(approval.expires) {
		return errors.New("Enter the address again to approve its current network scope")
	}
	allowed := map[endpoint][]netip.Addr{ep: approval.ips}
	profile, address := developmentProfile(ep.origin()), raw
	if add {
		if m.policy.approved == nil || m.lastURL == "" || len(m.policy.approved) >= 8 {
			return errNetwork
		}
		maps.Copy(allowed, m.policy.approved)
		profile, address = m.profile, m.lastURL
	}
	if err := m.changeScopeLocked(ctx, allowed, profile); err != nil {
		return err
	}
	_, err := m.navigateLocked(ctx, address)
	return err
}

func (m *pane) changeScopeLocked(ctx context.Context, allowed map[endpoint][]netip.Addr, profile string) error {
	previousScope, previousProfile, previousURL := m.policy.approved, m.profile, m.lastURL
	m.lastURL = ""
	m.stopLocked()
	m.policy.approved, m.profile = allowed, profile
	for _, view := range m.views {
		view.approval, view.prompt = nil, nil
	}
	if err := m.startLocked(ctx); err != nil {
		m.policy.approved, m.profile, m.lastURL = previousScope, previousProfile, previousURL
		m.state = State{URL: previousURL}
		m.disconnectLocked()
		m.setIdleLocked()
		return err
	}
	return nil
}

func (m *pane) resizeLocked(ctx context.Context, width, height int) error {
	if width < 100 || height < 100 || width > 3840 || height > 2160 || width == m.width && height == m.height {
		return nil
	}
	// Window bounds change the normal page viewport while letting DevTools override it.
	var window struct {
		WindowID int `json:"windowId"`
	}
	if err := m.child.pipe.call(ctx, "", "Browser.getWindowForTarget", map[string]string{"targetId": m.activeTargetLocked().ID}, &window); err != nil {
		return err
	}
	err := m.child.pipe.call(ctx, "", "Browser.setWindowBounds", map[string]any{
		"windowId": window.WindowID, "bounds": map[string]int{"width": width, "height": height},
	}, nil)
	if err == nil {
		m.width, m.height = width, height
	}
	return err
}

func (m *pane) sendInputLocked(ctx context.Context, session string, cmd Command) (func(any) error, error) {
	if cmd.Modifiers < 0 || cmd.Modifiers > 15 || len(cmd.Text) > 16384 {
		return nil, nil
	}
	switch cmd.Kind {
	case "text":
		return m.child.pipe.send(ctx, session, "Input.insertText", map[string]string{"text": cmd.Text})
	case "mouse":
		if !mouseCommand(cmd) {
			return nil, nil
		}
		button := cmd.Button
		if button == "" {
			button = "none"
		}
		return m.child.pipe.send(ctx, session, "Input.dispatchMouseEvent", map[string]any{
			"type": cmd.Type, "x": cmd.X * m.pixelScaleX, "y": cmd.Y * m.pixelScaleY, "button": button, "buttons": cmd.Buttons, "deltaX": cmd.DeltaX,
			"deltaY": cmd.DeltaY, "clickCount": cmd.ClickCount, "modifiers": cmd.Modifiers,
		})
	case "key":
		if !slices.Contains([]string{"keyDown", "rawKeyDown", "keyUp"}, cmd.Type) ||
			len(cmd.Code) > 64 || len(cmd.Key) > 64 || len(cmd.Text) > 64 {
			return nil, nil
		}
		return m.child.pipe.send(ctx, session, "Input.dispatchKeyEvent", map[string]any{
			"type": cmd.Type, "code": cmd.Code, "key": cmd.Key, "text": cmd.Text, "modifiers": cmd.Modifiers,
			"windowsVirtualKeyCode": virtualKey(cmd.Code, cmd.Key),
		})
	}
	return nil, nil
}

func mouseCommand(cmd Command) bool {
	return slices.Contains([]string{"mousePressed", "mouseReleased", "mouseMoved", "mouseWheel"}, cmd.Type) &&
		slices.Contains([]string{"", "none", "left", "right", "middle", "back", "forward"}, cmd.Button) &&
		cmd.X >= 0 && cmd.X <= 8192 && cmd.Y >= 0 && cmd.Y <= 8192 &&
		math.Abs(cmd.DeltaX) <= 8192 && math.Abs(cmd.DeltaY) <= 8192 &&
		cmd.Buttons >= 0 && cmd.Buttons <= 31 && cmd.ClickCount >= 0 && cmd.ClickCount <= 3
}

func virtualKey(code, key string) int {
	if len(code) == 4 && strings.HasPrefix(code, "Key") {
		return int(code[3])
	}
	if len(code) == 6 && strings.HasPrefix(code, "Digit") {
		return int(code[5])
	}
	return keyCodes[key]
}

var keyCodes = map[string]int{
	"Backspace": 8, "Tab": 9, "Enter": 13, "Shift": 16, "Control": 17, "Alt": 18, "Escape": 27, " ": 32,
	"PageUp": 33, "PageDown": 34, "End": 35, "Home": 36, "ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39,
	"ArrowDown": 40, "Insert": 45, "Delete": 46, "Meta": 91,
}
