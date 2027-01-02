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

// CommandGuard binds queued input to the view's current lease and target.
type CommandGuard struct {
	owner, target uint64
	view          *View
}

func (v *View) CommandGuard() CommandGuard {
	p := v.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.views[v.ID] != v || p.owner != v.ID {
		return CommandGuard{}
	}
	return CommandGuard{owner: p.ownerEpoch, target: p.targetEpoch, view: v}
}

func (v *View) Send(ctx context.Context, cmd Command) {
	v.send(ctx, nil, cmd)
}

func (v *View) SendGuarded(ctx context.Context, guard CommandGuard, cmd Command) {
	v.send(ctx, &guard, cmd)
}

func (v *View) send(ctx context.Context, guard *CommandGuard, cmd Command) {
	p := v.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.views[v.ID] != v || ctx.Err() != nil {
		return
	}
	if cmd.Kind == "take" {
		if p.owner != v.ID {
			if owner := p.views[p.owner]; owner != nil {
				owner.clipboard = nil
			}
			p.endInspectorLocked()
			p.ownerEpoch++
			p.invalidateCommandsLocked()
			p.owner = v.ID
		}
		p.notifyLocked()
		return
	}
	entered := cmd.Kind == "navigate" && !cmd.Approve
	if !v.canSendLocked(guard, entered) {
		return
	}
	if p.child == nil {
		p.state.Error = "Reopen Browser to connect to Chromium."
		p.notifyLocked()
		return
	}
	c := paneCommand{v: v, request: ctx, child: p.child, target: p.activeTargetLocked(), owner: p.ownerEpoch, epoch: p.targetEpoch}
	switch cmd.Kind {
	case "navigate", "reload", "back", "return":
		if p.cancelNavigation != nil {
			p.cancelNavigation()
		}
		defer c.keepInputStillLocked()()
		p.navigationEpoch++
		c.navigation = p.navigationEpoch
	}
	c.bindLocked()
	if guard != nil && cmd.Kind == "mouse" && (cmd.Type == "mouseWheel" || cmd.Type == "mouseMoved") {
		c.sendMotionLocked(cmd)
		return
	}
	defer func() {
		c.cancel()
		if c.navigation != 0 && p.navigationEpoch == c.navigation {
			p.cancelNavigation = nil
		}
	}()
	err := c.runLocked(cmd)
	if c.currentLocked() && ctx.Err() == nil {
		if err != nil {
			p.state.Error = err.Error()
		}
		p.notifyLocked()
	}
}

func (v *View) canSendLocked(guard *CommandGuard, entered bool) bool {
	p := v.p
	return p.views[v.ID] == v && p.owner == v.ID &&
		(guard == nil || guard.view == v && guard.owner == p.ownerEpoch && (entered || guard.target == p.targetEpoch))
}

// A command can release the state lock while waiting for Chromium or DNS.
// Recheck its lease, target and navigation intent before using the result.
type paneCommand struct {
	v                        *View
	ctx, request             context.Context
	cancel                   context.CancelFunc
	child                    *chromium
	target                   *pageTarget
	owner, epoch, navigation uint64
	leaves                   bool // Chromium was asked for another page, which brings its own picture
}

// Pending CDP writes share this context. Transfer or target replacement
// cancels them synchronously before admitting commands for the new lease.
func (p *pane) invalidateCommandsLocked() {
	if p.cancelCommands != nil {
		p.cancelCommands()
		p.commandLease, p.cancelCommands = nil, nil
	}
}

func (c *paneCommand) bindLocked() {
	p := c.v.p
	if p.commandLease == nil {
		p.commandLease, p.cancelCommands = context.WithCancel(p.work)
	}
	c.ctx, c.cancel = commandContext(p.commandLease, c.request)
	if c.navigation != 0 {
		p.cancelNavigation = c.cancel
	}
}

func commandContext(lease, request context.Context) (context.Context, context.CancelFunc) {
	var ctx context.Context
	var cancel context.CancelFunc
	if deadline, ok := request.Deadline(); ok {
		ctx, cancel = context.WithDeadline(lease, deadline)
	} else {
		ctx, cancel = context.WithCancel(lease)
	}
	stop := context.AfterFunc(request, cancel)
	if request.Err() != nil {
		cancel()
	}
	return ctx, func() {
		stop()
		cancel()
	}
}

func (c *paneCommand) currentLocked() bool {
	p := c.v.p
	return p.views[c.v.ID] == c.v && p.owner == c.v.ID && p.ownerEpoch == c.owner &&
		p.child == c.child && p.targetEpoch == c.epoch && (c.navigation == 0 || p.navigationEpoch == c.navigation)
}

func (c *paneCommand) callLocked(session, method string, params, out any) error {
	if !c.currentLocked() || c.ctx.Err() != nil || c.request.Err() != nil {
		return context.Canceled
	}
	response, err := c.child.pipe.send(c.ctx, session, method, params)
	if err != nil {
		return err
	}
	return c.waitLocked(response, out)
}

func (c *paneCommand) waitLocked(response func(any) error, out any) error {
	p := c.v.p
	p.mu.Unlock()
	err := response(out)
	p.mu.Lock()
	if !c.currentLocked() || c.ctx.Err() != nil || c.request.Err() != nil {
		return context.Canceled
	}
	return err
}

func (c *paneCommand) runLocked(cmd Command) error {
	p := c.v.p
	session := c.target.Session
	switch cmd.Kind {
	case "navigate":
		return c.enteredLocked(cmd)
	case "back":
		var h history
		err := c.callLocked(session, "Page.getNavigationHistory", nil, &h)
		if err != nil || h.CurrentIndex <= 0 || h.CurrentIndex >= len(h.Entries) {
			return err
		}
		p.state.Error, c.leaves = "", true
		return c.callLocked(session, "Page.navigateToHistoryEntry", map[string]int{"entryId": h.Entries[h.CurrentIndex-1].ID}, nil)
	case "reload":
		p.state.Error, c.leaves = "", true
		return c.callLocked(session, "Page.reload", nil, nil)
	case "return":
		if p.secondary == nil {
			return nil
		}
		var result struct{ Success bool }
		if err := c.callLocked("", "Target.closeTarget", map[string]string{"targetId": c.target.ID}, &result); err != nil {
			return err
		}
		if !result.Success {
			return errors.New("Chromium could not close this page")
		}
		// Returning replaces the command lease. Resume streaming under
		// the manager lifetime after the replacement cancels this command.
		captureCtx, cancel := context.WithTimeout(p.work, 3*time.Second)
		defer cancel()
		p.showPrimaryLocked(captureCtx)
		return nil
	case "resize":
		return c.resizeLocked(cmd.Width, cmd.Height)
	case "copy":
		clipboard := copySelection(session, c.callLocked)
		if c.currentLocked() && c.ctx.Err() == nil {
			c.v.clipboard = clipboard
		}
		return nil
	case "mouse", "key", "text":
		response, err := p.sendInputLocked(c.ctx, session, cmd)
		if response != nil {
			err = c.waitLocked(response, nil)
		}
		return err
	default:
		return errors.New("Unknown Browser command")
	}
}

func (c *paneCommand) enteredLocked(cmd Command) error {
	m, v := c.v.p, c.v
	ep, err := parseAddress(cmd.URL)
	if err != nil {
		return err
	}
	if cmd.Approve {
		return c.approveLocked(cmd.URL, ep, cmd.Add)
	}
	v.approval, v.prompt = nil, nil
	if len(m.policy.approved[ep]) != 0 {
		return c.navigateLocked(cmd.URL)
	}
	// Leave room for the system resolver to retry after a five-second stall.
	checkCtx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	policy := m.policy
	m.mu.Unlock()
	dev, ips, err := policy.classify(checkCtx, ep)
	m.mu.Lock()
	if !c.currentLocked() || c.ctx.Err() != nil || c.request.Err() != nil {
		return context.Canceled
	}
	if err != nil {
		return err
	}
	if !dev {
		if m.policy.approved != nil {
			return c.changeScopeLocked(nil, "public", cmd.URL)
		}
		return c.navigateLocked(cmd.URL)
	}
	v.approval = &pendingApproval{url: cmd.URL, address: ep, ips: ips, expires: time.Now().Add(2 * time.Minute)}
	v.prompt = &Approval{Kind: "approve", URL: cmd.URL, Origin: ep.origin(), CanAdd: m.policy.approved != nil && m.lastURL != "" && len(m.policy.approved) < 8}
	for _, ip := range ips {
		v.prompt.Addresses = append(v.prompt.Addresses, ip.String())
	}
	return nil
}

func (c *paneCommand) approveLocked(raw string, ep endpoint, add bool) error {
	m, v := c.v.p, c.v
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
	return c.changeScopeLocked(allowed, profile, address)
}

func (c *paneCommand) changeScopeLocked(allowed map[endpoint][]netip.Addr, profile, address string) error {
	p := c.v.p
	policy := p.policy
	policy.approved = allowed
	ctx, cancel := context.WithTimeout(c.ctx, 35*time.Second)
	defer cancel()
	p.jobs.Add(1)
	defer p.jobs.Done()
	process, target, err := p.prepareScopeLocked(ctx, profile, policy)
	if err != nil {
		return err
	}
	if !c.currentLocked() || ctx.Err() != nil || c.request.Err() != nil {
		p.discardScopeLocked(process, target)
		return context.Canceled
	}
	// Admit the initial navigation before taking down the working page. The
	// replacement gets its own lease so retiring the old target cannot cancel it.
	nextLease, cancelLease := context.WithCancel(p.work)
	nextCtx, cancelNext := commandContext(nextLease, c.request)
	response, err := process.child.pipe.send(nextCtx, target.Session, "Page.navigate", map[string]string{"url": address})
	if err != nil {
		cancelNext()
		cancelLease()
		p.discardScopeLocked(process, target)
		return navigationCommandError(err)
	}
	p.lastURL = ""
	p.stopLocked()
	p.policy, p.profile = policy, profile
	p.child, p.root = process.child, target
	process.panes[p] = struct{}{}
	delete(process.prepared, target.ID)
	p.failure = ""
	for _, view := range p.views {
		view.approval, view.prompt = nil, nil
	}
	c.child, c.target, c.epoch = p.child, target, p.targetEpoch
	c.cancel()
	p.commandLease, p.cancelCommands = nextLease, cancelLease
	c.ctx, c.cancel = nextCtx, cancelNext
	p.cancelNavigation = cancelNext
	return c.awaitNavigationLocked(response, nil)
}

func (c *paneCommand) navigateLocked(raw string) error {
	if !c.currentLocked() || c.ctx.Err() != nil || c.request.Err() != nil {
		return context.Canceled
	}
	response, err := c.child.pipe.send(c.ctx, c.target.Session, "Page.navigate", map[string]string{"url": raw})
	return c.awaitNavigationLocked(response, err)
}

func (c *paneCommand) awaitNavigationLocked(response func(any) error, err error) error {
	p := c.v.p
	p.state.Loading, c.leaves = true, true
	p.state.Error = ""
	p.notifyLocked()
	var result struct{ ErrorText string }
	if err == nil {
		err = c.waitLocked(response, &result)
	}
	if !c.currentLocked() {
		return context.Canceled
	}
	switch {
	case err != nil:
		p.state.Loading = false
		return navigationCommandError(err)
	case result.ErrorText != "" && result.ErrorText != "net::ERR_ABORTED":
		p.state.Loading = false
		return navigationError(result.ErrorText)
	}
	return nil
}

func (c *paneCommand) resizeLocked(width, height int) error {
	p := c.v.p
	if width < 100 || height < 100 || width > 3840 || height > 2160 || width == p.width && height == p.height && !p.resizing {
		return nil
	}
	p.resizeEpoch++
	epoch := p.resizeEpoch
	p.resizing = true
	defer c.keepInputStillLocked()()
	hadRefresh := p.cancelResizeRefreshLocked()
	err := c.setWindowSizeLocked(epoch, width, height)
	if p.resizeEpoch == epoch {
		p.resizing = false
		if c.currentLocked() && (err == nil || hadRefresh) {
			p.scheduleResizeRefreshLocked()
		}
	}
	return err
}

func (c *paneCommand) setWindowSizeLocked(epoch uint64, width, height int) error {
	// Window bounds change the normal page viewport while letting DevTools override it.
	var window struct {
		WindowID int `json:"windowId"`
	}
	if err := c.callLocked("", "Browser.getWindowForTarget", map[string]string{"targetId": c.target.ID}, &window); err != nil {
		return err
	}
	p := c.v.p
	if p.resizeEpoch != epoch {
		return context.Canceled
	}
	err := c.callLocked("", "Browser.setWindowBounds", map[string]any{
		"windowId": window.WindowID, "bounds": map[string]int{"width": width, "height": height},
	}, nil)
	if err == nil && p.resizeEpoch == epoch {
		p.width, p.height = width, height
	}
	return err
}

func (m *pane) sendInputLocked(ctx context.Context, session string, cmd Command) (func(any) error, error) {
	response, err := m.dispatchInputLocked(ctx, session, cmd)
	if response != nil && inputArmsStill(cmd) {
		m.armInputStillLocked(session)
	}
	return response, err
}

func (m *pane) dispatchInputLocked(ctx context.Context, session string, cmd Command) (func(any) error, error) {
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
