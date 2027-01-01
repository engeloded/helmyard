package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestInputLeaseMovesBetweenViews(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.Close)
	m := manager.newPane(randomSecret(), "login")
	manager.panes[m.id] = m
	first := &View{ID: "first", p: m, done: make(chan struct{})}
	second := &View{ID: "second", p: m, done: make(chan struct{})}
	m.views[first.ID], m.views[second.ID], m.owner = first, second, first.ID

	second.Send(t.Context(), Command{Kind: "reload"})
	if state, _, _, _ := first.Snapshot(); !state.Control || state.Error != "" {
		t.Fatalf("a passive view affected the owner: %+v", state)
	}
	second.Send(t.Context(), Command{Kind: "take"})
	if state, _, _, _ := first.Snapshot(); state.Control {
		t.Fatal("the previous view retained control")
	}
	if state, _, _, _ := second.Snapshot(); !state.Control {
		t.Fatal("the second view did not receive control")
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-second.Done():
	default:
		t.Fatal("the closed view is still live")
	}
	second.Send(t.Context(), Command{Kind: "take"})
	if state, _, _, _ := second.Snapshot(); state.Control {
		t.Fatal("the closed view reacquired control")
	}
}

func TestLaunchFailureKeepsBrowserAvailableForReconnect(t *testing.T) {
	data := t.TempDir()
	manager := New(data)
	t.Cleanup(manager.Close)
	m := manager.newPane(randomSecret(), "login")
	manager.panes[m.id] = m
	status := m.Status()
	if !status.Supported {
		t.Skip("runtime catalog has no entry for this host")
	}
	stageInvalidManagerRuntime(t, data, status.Offered)
	first := &View{ID: "first", p: m, done: make(chan struct{})}
	m.views[first.ID], m.owner = first, first.ID
	m.profile, m.lastURL = "public", "https://example.invalid/"
	ep, err := parseAddress("http://127.0.0.1:5173/")
	if err != nil {
		t.Fatal(err)
	}
	m.child, m.root = &chromium{}, &pageTarget{}
	t.Cleanup(func() { m.child = nil })
	first.approval = &pendingApproval{
		url: "http://127.0.0.1:5173/", address: ep, ips: []netip.Addr{netip.MustParseAddr("127.0.0.1")},
		expires: time.Now().Add(time.Minute),
	}
	first.Send(t.Context(), Command{Kind: "navigate", URL: first.approval.url, Approve: true})
	if state, _, _, _ := first.Snapshot(); state.Error == "" {
		t.Fatal("the unusable fixture executable launched")
	}
	if status := m.Status(); !status.Installed || !status.Usable || status.Reason == "" {
		t.Fatalf("temporary launch failure hid the reconnect path: %+v", status)
	}
	if m.policy.approved != nil || m.profile != "public" || m.lastURL != "https://example.invalid/" {
		t.Fatal("a failed scope change replaced the previous browsing state")
	}
	select {
	case <-first.Done():
		t.Fatal("failed scope change disconnected an existing page")
	default:
	}
}

func stageInvalidManagerRuntime(t *testing.T, data, version string) {
	t.Helper()
	store := filepath.Join(data, "browser", "runtime")
	name := "release-" + version + "-fixture"
	paired := filepath.Join(store, name)
	executable := filepath.Join(paired, "chrome")
	if runtime.GOOS == "darwin" {
		executable = filepath.Join(paired, "Chromium.app", "Contents", "MacOS", "Chromium")
	}
	if err := os.MkdirAll(filepath.Dir(executable), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("fixture without an executable format"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paired, "devtools.tar.gz"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(name, filepath.Join(store, "active")); err != nil {
		t.Fatal(err)
	}
}

func TestPaneCloseAndLogoutOwnership(t *testing.T) {
	m := New(t.TempDir())
	t.Cleanup(m.Close)
	a, b := m.newPane(randomSecret(), "login-a"), m.newPane(randomSecret(), "login-b")
	m.panes[a.id], m.panes[b.id] = a, b
	view := &View{ID: "fixture", Login: a.login, p: a, wake: make(chan struct{}, 1), done: make(chan struct{})}
	a.views[view.ID], a.owner = view, view.ID
	if err := m.ClosePane(b.login, a.id); err == nil || m.panes[a.id] != a {
		t.Fatal("another login closed the pane")
	}
	_ = view.Close()
	if a.idle == nil {
		t.Fatal("disconnect did not start the pane's idle timer")
	}
	m.CloseLogins(a.login)
	if m.panes[a.id] != nil || a.idle != nil || m.panes[b.id] != b {
		t.Fatal("logout did not release only the ended login's pane")
	}
}

func TestSlowAddressLookupDoesNotHoldBrowserManager(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.Close)
	a, b := manager.newPane(randomSecret(), "a"), manager.newPane(randomSecret(), "b")
	manager.panes[a.id], manager.panes[b.id] = a, b
	a.child = &chromium{} // The classified development address only produces a prompt.
	t.Cleanup(func() { a.child = nil })
	a.root = &pageTarget{Session: "a"}
	first := &View{ID: "first", p: a, wake: make(chan struct{}, 1), done: make(chan struct{})}
	second := &View{ID: "second", p: b, wake: make(chan struct{}, 1), done: make(chan struct{})}
	successor := &View{ID: "successor", p: a, wake: make(chan struct{}, 1), done: make(chan struct{})}
	a.views[first.ID], a.views[successor.ID], a.owner = first, successor, first.ID
	b.views[second.ID], b.owner = second, second.ID

	resolving, release := make(chan struct{}), make(chan struct{})
	var started sync.Once
	a.policy.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		started.Do(func() { close(resolving) })
		<-release
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	navigationDone := make(chan struct{})
	go func() {
		defer close(navigationDone)
		first.Send(t.Context(), Command{Kind: "navigate", URL: "http://slow.test:5173/"})
	}()
	defer func() {
		close(release)
		<-navigationDone
		if _, _, approval, _ := first.Snapshot(); approval != nil {
			t.Error("a command from an expired lease published an approval")
		}
	}()
	<-resolving

	controlDone := make(chan struct{})
	go func() {
		defer close(controlDone)
		second.Snapshot()
		successor.Send(t.Context(), Command{Kind: "take"})
	}()
	select {
	case <-controlDone:
	case <-time.After(time.Second):
		t.Fatal("a pending lookup blocked another pane or a control transfer")
	}
	// A lease transfer must invalidate the old command even if control returns
	// before its lookup completes.
	first.Send(t.Context(), Command{Kind: "take"})
}

func TestPendingNavigationDoesNotBlockInput(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.Close)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, responseWrite := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	child := &chromium{pipe: pipe}
	first := managerFixtureView(manager, "first", child)
	second := managerFixtureView(manager, "second", child)
	ep, err := parseAddress("http://fixture.test:5173/")
	if err != nil {
		t.Fatal(err)
	}
	first.p.policy.approved = map[endpoint][]netip.Addr{ep: {netip.MustParseAddr("127.0.0.1")}}
	defer func() { first.p.child, second.p.child = nil, nil }()

	navigationDone := make(chan struct{})
	go func() {
		defer close(navigationDone)
		first.Send(t.Context(), Command{Kind: "navigate", URL: ep.origin()})
	}()
	defer func() {
		pipe.close()
		<-navigationDone
	}()
	if err := commandRead.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandRead)
	navigation := readManagerCommand(t, reader, "Page.navigate", first.ID)
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		second.Send(t.Context(), Command{Kind: "text", Text: "second pane"})
	}()
	defer func() {
		pipe.close()
		<-inputDone
	}()
	input := readManagerCommand(t, reader, "Input.insertText", second.ID)
	if _, err := fmt.Fprintf(responseWrite, "{\"id\":%d}\x00", input.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-inputDone:
	case <-time.After(time.Second):
		t.Fatal("input waited for an unrelated navigation")
	}
	select {
	case <-navigationDone:
		t.Fatal("navigation returned before its response")
	default:
	}
	if _, err := fmt.Fprintf(responseWrite, "{\"id\":%d,\"result\":{}}\x00", navigation.ID); err != nil {
		t.Fatal(err)
	}
	<-navigationDone
}

func managerFixtureView(m *Manager, name string, child *chromium) *View {
	p := m.newPane(randomSecret(), name)
	p.child, p.root = child, &pageTarget{ID: name, Session: name}
	v := &View{ID: name, p: p, wake: make(chan struct{}, 1), done: make(chan struct{})}
	p.views[v.ID], p.owner = v, v.ID
	m.panes[p.id] = p
	return v
}

func readManagerCommand(t *testing.T, reader *bufio.Reader, method, session string) cdpMessage {
	t.Helper()
	packet, err := reader.ReadBytes(0)
	if err != nil {
		t.Fatalf("read %s for %s: %v", method, session, err)
	}
	var command cdpMessage
	if err := json.Unmarshal(packet[:len(packet)-1], &command); err != nil {
		t.Fatal(err)
	}
	if command.Method != method || command.Session != session {
		t.Fatalf("got %s for %s, want %s for %s", command.Method, command.Session, method, session)
	}
	return command
}

func TestCanceledScopeChangeKeepsUsablePane(t *testing.T) {
	for _, test := range []struct {
		interrupt string
		prepared  bool
	}{
		{interrupt: "request"},
		{interrupt: "new address"},
		{interrupt: "new owner", prepared: true},
	} {
		t.Run(test.interrupt, func(t *testing.T) {
			m := New(t.TempDir())
			t.Cleanup(m.cancel)
			status := m.Status()
			if !status.Supported {
				t.Skip("runtime catalog has no entry for this host")
			}
			stageInvalidManagerRuntime(t, filepath.Dir(m.dir), status.Offered)
			oldRead, oldWrite := graphicsTestPipe(t)
			oldEvent, _ := graphicsTestPipe(t)
			oldChild := &chromium{pipe: newCDPPipe(oldWrite, oldEvent)}
			defer oldChild.pipe.close()
			v := managerFixtureView(m, "first", oldChild)
			otherPane := managerFixtureView(m, "independent", oldChild).p
			m.processes[oldChild] = &browserProcess{child: oldChild, panes: map[*pane]struct{}{v.p: {}, otherPane: {}}}
			v.p.lastURL = "https://previous.test/"
			v.p.state.URL = v.p.lastURL
			successor := &View{ID: "successor", p: v.p, wake: make(chan struct{}, 1), done: make(chan struct{})}
			v.p.views[successor.ID] = successor

			const requested = "http://scope.test:5173/"
			ep, err := parseAddress(requested)
			if err != nil {
				t.Fatal(err)
			}
			ips := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
			v.approval = &pendingApproval{url: requested, address: ep, ips: ips, expires: time.Now().Add(time.Minute)}
			commands, writeCommand := graphicsTestPipe(t)
			events, _ := graphicsTestPipe(t)
			newChild := &chromium{pipe: newCDPPipe(writeCommand, events), proxy: &childProxy{cancel: func() {}, policy: scope{approved: map[endpoint][]netip.Addr{ep: ips}}}}
			defer newChild.pipe.close()
			// A separately owned page keeps this process live during cancellation.
			existing := managerFixtureView(m, "scoped", newChild).p
			m.processes[newChild] = &browserProcess{child: newChild, profile: developmentProfile(ep.origin()), panes: map[*pane]struct{}{existing: {}}}

			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() {
				defer close(done)
				v.Send(ctx, Command{Kind: "navigate", URL: requested, Approve: true})
			}()
			defer func() {
				cancel()
				newChild.pipe.close()
				oldRead.Close()
				<-done
			}()
			if err := commands.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(commands)
			create := readManagerCommand(t, reader, "Target.createTarget", "")
			if test.prepared {
				newChild.pipe.deliver(cdpMessage{ID: create.ID, Result: json.RawMessage(`{"targetId":"candidate"}`)})
				newChild.pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Method: "Target.attachedToTarget", Params: json.RawMessage(
					`{"sessionId":"candidate","targetInfo":{"targetId":"candidate","type":"page"}}`,
				)}})
				for _, method := range []string{"Page.setInterceptFileChooserDialog", "Target.setAutoAttach", "Page.enable"} {
					setup := readManagerCommand(t, reader, method, "candidate")
					newChild.pipe.deliver(cdpMessage{ID: setup.ID})
				}
				readManagerCommand(t, reader, "Page.startScreencast", "candidate")
			}
			switch test.interrupt {
			case "request":
				cancel()
			case "new address":
				newer := make(chan struct{})
				go func() {
					defer close(newer)
					v.Send(t.Context(), Command{Kind: "navigate", URL: "http://127.0.0.1:6789/"})
				}()
				select {
				case <-newer:
				case <-time.After(time.Second):
					t.Fatal("new address waited for the obsolete scope change")
				}
			case "new owner":
				successor.Send(t.Context(), Command{Kind: "take"})
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("obsolete scope change waited for the replacement Chromium page")
			}
			if test.prepared {
				close := readManagerCommand(t, reader, "Target.closeTarget", "")
				newChild.pipe.deliver(cdpMessage{ID: close.ID, Result: json.RawMessage(`{"success":true}`)})
			}
			state, _, _, _ := v.Snapshot()
			if v.p.child != oldChild || v.p.policy.approved != nil || v.p.profile != "public" || state.URL != "https://previous.test/" {
				t.Fatalf("obsolete scope change replaced the previous page: %+v", state)
			}
		})
	}
}

func TestWheelAdmissionDoesNotWaitForEarlierReply(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.Close)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, _ := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	view := managerFixtureView(manager, "wheel", &chromium{pipe: pipe})
	defer func() {
		manager.mu.Lock()
		view.p.child = nil
		manager.mu.Unlock()
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	guard := view.CommandGuard()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, delta := range []float64{30, -20} {
			view.SendGuarded(ctx, guard, Command{Kind: "mouse", Type: "mouseWheel", X: 80, Y: 60, DeltaY: delta})
		}
	}()
	defer func() { cancel(); <-done }()
	if err := commandRead.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandRead)
	for _, delta := range []float64{30, -20} {
		command := readManagerCommand(t, reader, "Input.dispatchMouseEvent", view.ID)
		var params struct{ DeltaY float64 }
		if err := json.Unmarshal(command.Params, &params); err != nil {
			t.Fatal(err)
		}
		if params.DeltaY != delta {
			t.Fatalf("wheel delta = %v, want %v", params.DeltaY, delta)
		}
	}
}

func TestSharedProcessRetainsCapacityWhenMotionRepliesStall(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.cancel)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, _ := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	child := &chromium{pipe: pipe}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const budget = 32
	if err := commandRead.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandRead)
	wheel := Command{Kind: "mouse", Type: "mouseWheel", X: 80, Y: 60, DeltaY: 30}
	var first uint64
	for paneIndex := range budget / maxPendingMotion {
		view := managerFixtureView(manager, fmt.Sprintf("wheel-%d", paneIndex), child)
		guard := view.CommandGuard()
		for range maxPendingMotion {
			view.SendGuarded(ctx, guard, wheel)
			command := readManagerCommand(t, reader, "Input.dispatchMouseEvent", view.ID)
			if first == 0 {
				first = command.ID
			}
		}
	}
	waiting := managerFixtureView(manager, "waiting", child)
	admitted, started := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(admitted)
		close(started)
		waiting.SendGuarded(ctx, waiting.CommandGuard(), wheel)
	}()
	defer func() { cancel(); <-admitted }()
	<-started
	select {
	case <-admitted:
		t.Fatal("another pane exceeded the Chromium motion budget")
	case <-time.After(50 * time.Millisecond):
	}

	response, err := pipe.send(ctx, "iframe", "Page.enable", nil)
	if err != nil {
		t.Fatalf("could not prepare iframe with saturated motion: %v", err)
	}
	control := readManagerCommand(t, reader, "Page.enable", "iframe")
	pipe.deliver(cdpMessage{ID: control.ID})
	if err := response(nil); err != nil {
		t.Fatal(err)
	}
	pipe.deliver(cdpMessage{ID: first})
	readManagerCommand(t, reader, "Input.dispatchMouseEvent", waiting.ID)
	<-admitted
}
