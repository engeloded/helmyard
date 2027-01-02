package browser

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
)

func TestResizeRefreshesStaticPaneWithoutTouchingPeer(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.cancel)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, _ := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	child := &chromium{pipe: pipe}
	view := managerFixtureView(manager, "resized", child)
	peer := managerFixtureView(manager, "peer", child)
	old := frameTestImage(t, 0)
	for _, v := range []*View{view, peer} {
		v.p.keepImageLocked(old, 2, 2, 1000, 492)
		v.Snapshot()
	}
	if err := commandRead.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandRead)
	done := make(chan struct{})
	go func() {
		defer close(done)
		view.Send(t.Context(), Command{Kind: "resize", Width: 1200, Height: 590})
	}()
	defer func() { pipe.close(); <-done }()
	getWindow := readManagerCommand(t, reader, "Browser.getWindowForTarget", "")
	pipe.deliver(cdpMessage{ID: getWindow.ID, Result: json.RawMessage(`{"windowId":3}`)})
	setBounds := readManagerCommand(t, reader, "Browser.setWindowBounds", "")
	pipe.deliver(cdpMessage{ID: setBounds.ID})
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("resize waited for a screenshot")
	}

	select {
	case <-view.Updates():
	default:
	}
	layout := readManagerCommand(t, reader, "Page.getLayoutMetrics", view.ID)
	pipe.deliver(cdpMessage{ID: layout.ID, Result: json.RawMessage(`{"cssVisualViewport":{"clientWidth":1200,"clientHeight":590}}`)})
	capture := readManagerCommand(t, reader, "Page.captureScreenshot", view.ID)
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, image.NewGray(image.Rect(0, 0, 1200, 590)), nil); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(jpegData.Bytes())})
	if err != nil {
		t.Fatal(err)
	}
	pipe.deliver(cdpMessage{ID: capture.ID, Result: payload})
	verified := readManagerCommand(t, reader, "Page.getLayoutMetrics", view.ID)
	pipe.deliver(cdpMessage{ID: verified.ID, Result: json.RawMessage(`{"cssVisualViewport":{"clientWidth":1200,"clientHeight":590}}`)})
	select {
	case <-view.Updates():
	case <-time.After(time.Second):
		t.Fatal("resize refresh did not publish the new frame")
	}
	_, frame, _, _ := view.Snapshot()
	if !bytes.Equal(frame, jpegData.Bytes()) {
		t.Fatal("pane did not publish the screenshot at its resized viewport")
	}
	if _, frame, _, _ := peer.Snapshot(); frame != nil {
		t.Fatal("resizing one pane published a frame in its peer")
	}
}

func TestResizeRefreshKeepsNewerContext(t *testing.T) {
	for _, interrupt := range []string{"newer frame", "old-sized frame", "navigation", "new document",
		"navigation with an old-sized frame", "new document with an old-sized frame", "viewport override"} {
		t.Run(interrupt, func(t *testing.T) {
			testResizeRefreshKeepsNewerContext(t, interrupt)
		})
	}
}

func testResizeRefreshKeepsNewerContext(t *testing.T, interrupt string) {
	t.Helper()
	manager := New(t.TempDir())
	t.Cleanup(manager.cancel)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, _ := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	view := managerFixtureView(manager, "resized", &chromium{pipe: pipe})
	manager.mu.Lock()
	view.p.scheduleResizeRefreshLocked()
	manager.mu.Unlock()
	if err := commandRead.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandRead)
	layout := readManagerCommand(t, reader, "Page.getLayoutMetrics", view.ID)
	pipe.deliver(cdpMessage{ID: layout.ID, Result: json.RawMessage(`{"cssVisualViewport":{"clientWidth":1200,"clientHeight":590}}`)})
	capture := readManagerCommand(t, reader, "Page.captureScreenshot", view.ID)

	newer := frameTestImage(t, 30)
	width, height := 1200.0, 590.0
	manager.mu.Lock()
	switch interrupt {
	case "newer frame":
		view.p.captureRevision++
	case "old-sized frame", "navigation with an old-sized frame", "new document with an old-sized frame":
		view.p.captureRevision++
		width, height = 1000, 492
	}
	if strings.HasPrefix(interrupt, "navigation") {
		view.p.navigationEpoch++
	}
	if strings.HasPrefix(interrupt, "new document") {
		view.p.documentEpoch++
	}
	view.p.keepImageLocked(newer, int(width), int(height), width, height)
	manager.mu.Unlock()
	still := frameTestImage(t, 0)
	payload, err := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(still)})
	if err != nil {
		t.Fatal(err)
	}
	pipe.deliver(cdpMessage{ID: capture.ID, Result: payload})
	verified := readManagerCommand(t, reader, "Page.getLayoutMetrics", view.ID)
	metrics := json.RawMessage(`{"cssVisualViewport":{"clientWidth":1200,"clientHeight":590}}`)
	if interrupt == "viewport override" {
		metrics = json.RawMessage(`{"cssVisualViewport":{"clientWidth":375,"clientHeight":667}}`)
	}
	pipe.deliver(cdpMessage{ID: verified.ID, Result: metrics})
	oldSize := strings.HasSuffix(interrupt, "old-sized frame")
	if oldSize {
		retryLayout := readManagerCommand(t, reader, "Page.getLayoutMetrics", view.ID)
		pipe.deliver(cdpMessage{ID: retryLayout.ID, Result: metrics})
		retryCapture := readManagerCommand(t, reader, "Page.captureScreenshot", view.ID)
		pipe.deliver(cdpMessage{ID: retryCapture.ID, Result: payload})
		retryVerified := readManagerCommand(t, reader, "Page.getLayoutMetrics", view.ID)
		pipe.deliver(cdpMessage{ID: retryVerified.ID, Result: metrics})
	}
	waitResizeRefresh(t, view)
	_, frame, _, _ := view.Snapshot()
	if oldSize {
		if !bytes.Equal(frame, still) {
			t.Fatal("late old-sized frame prevented the viewport refresh")
		}
		return
	}
	if !bytes.Equal(frame, newer) {
		t.Fatal("resize screenshot replaced the displayed frame despite a newer context")
	}
}

// A page can load between the resize and its refresh. The old-sized frame that arrives meanwhile stops
// the still of the load, so the refresh is all that gives the page its new size.
func TestResizeRefreshOutlivesALoad(t *testing.T) {
	s := newStillTest(t)
	s.view.p.keepImageLocked(frameTestImage(t, 0), 2, 2, 1000, 492)
	s.m.mu.Lock()
	s.view.p.scheduleResizeRefreshLocked()
	s.view.p.navigationEpoch++
	s.view.p.documentEpoch++
	s.view.p.captureRevision++
	s.m.mu.Unlock()
	still := s.capture(200, nil)
	waitResizeRefresh(t, s.view)
	s.shows(still)
}

// The picture that the refresh is taking when the page completes is of the unfinished page. It must not stand
// for the finished one.
func TestALoadDuringTheResizeRefreshIsShown(t *testing.T) {
	s := newStillTest(t)
	p := s.view.p
	p.keepImageLocked(frameTestImage(t, 0), 2, 2, 1000, 492)
	s.m.mu.Lock()
	p.scheduleResizeRefreshLocked()
	s.m.mu.Unlock()
	s.answer("Page.getLayoutMetrics", stillTestMetrics)
	early := s.read("Page.captureScreenshot")
	s.m.mu.Lock()
	p.refreshPageLocked(true)
	s.m.mu.Unlock()
	picture := func(data []byte) json.RawMessage {
		result, err := json.Marshal(map[string][]byte{"data": data})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	s.child.pipe.deliver(cdpMessage{ID: early.ID, Result: picture(frameTestImage(t, 100))})
	finished := frameTestImage(t, 200)
	// The load takes its own picture after the history, so that waits for the end of the refresh that is under way.
	var history *cdpMessage
	for {
		s.m.mu.Lock()
		done := p.resizeRefresh == nil && !p.refreshing
		taking := p.resizeRefresh != nil && p.resizeRefresh.taking
		s.m.mu.Unlock()
		if done {
			break
		}
		if history != nil && !taking {
			s.child.pipe.deliver(cdpMessage{ID: history.ID, Result: json.RawMessage(`{"currentIndex":0,"entries":[]}`)})
			history = nil
		}
		command, err := s.next(50 * time.Millisecond)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		result := json.RawMessage(stillTestMetrics)
		switch command.Method {
		case "Page.captureScreenshot":
			result = picture(finished)
		case "Page.getNavigationHistory":
			history = &command
			continue
		}
		s.child.pipe.deliver(cdpMessage{ID: command.ID, Result: result})
	}
	s.shows(finished)
}

func TestResizeRefreshSkipsScreenshotForMatchingScreencast(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.cancel)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, _ := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	view := managerFixtureView(manager, "resized", &chromium{pipe: pipe})
	manager.mu.Lock()
	view.p.keepImageLocked(frameTestImage(t, 0), 1200, 590, 1200, 590)
	view.p.scheduleResizeRefreshLocked()
	manager.mu.Unlock()
	if err := commandRead.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandRead)
	layout := readManagerCommand(t, reader, "Page.getLayoutMetrics", view.ID)
	pipe.deliver(cdpMessage{ID: layout.ID, Result: json.RawMessage(`{"cssVisualViewport":{"clientWidth":1200,"clientHeight":590}}`)})
	waitResizeRefresh(t, view)
}

func TestFrameMatchesViewport(t *testing.T) {
	for _, step := range []struct {
		name                  string
		imageWidth, imageHigh int
		width, height         float64
		want                  bool
	}{
		{"as large as the page", 1200, 590, 1200, 590, true},
		{"scaled down to the old window", 1000, 492, 1200, 590, false},
		{"scaled down in its height", 1200, 590, 1200, 800, false},
		{"scaled down after a small resize", 1200, 590, 1209, 594, false},
		{"rounded to whole pixels", 1200, 590, 1200.6, 590.4, true},
		{"a screen with more pixels", 2400, 1180, 1200, 590, true},
		{"a page wider than the limit", 2400, 1350, 3840, 2160, true},
		{"a page taller than the limit", 800, 1600, 1080, 2160, true},
	} {
		p := New(t.TempDir()).newPane("secret", step.name)
		p.keepImageLocked(frameTestImage(t, 0), step.imageWidth, step.imageHigh, step.width, step.height)
		if got := p.frameMatchesViewportLocked(step.width, step.height); got != step.want {
			t.Errorf("%s: %v", step.name, got)
		}
	}
}

func waitResizeRefresh(t *testing.T, view *View) {
	t.Helper()
	deadline := time.After(time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		p := view.p
		p.mu.Lock()
		completed := p.resizeRefresh == nil
		p.mu.Unlock()
		if completed {
			return
		}
		select {
		case <-deadline:
			t.Fatal("resize refresh did not complete")
		case <-tick.C:
		}
	}
}

func TestPendingWindowResizeRejectsOldDocumentStill(t *testing.T) {
	manager := New(t.TempDir())
	t.Cleanup(manager.cancel)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, _ := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	view := managerFixtureView(manager, "resized", &chromium{pipe: pipe})
	view.p.keepImageLocked(frameTestImage(t, 64), 2, 2, 1000, 492)
	view.Snapshot()
	view.p.refreshPaint = true
	documentDone := make(chan struct{})
	go func() {
		defer close(documentDone)
		manager.mu.Lock()
		defer manager.mu.Unlock()
		view.p.refreshDocumentLocked()
	}()
	defer func() { pipe.close(); <-documentDone }()

	if err := commandRead.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandRead)
	answer := func(method, session string, result json.RawMessage) {
		command := readManagerCommand(t, reader, method, session)
		pipe.deliver(cdpMessage{ID: command.ID, Result: result})
	}
	answer("Page.getNavigationHistory", view.ID, json.RawMessage(`{}`))
	metrics := json.RawMessage(`{"cssVisualViewport":{"clientWidth":1000,"clientHeight":492}}`)
	answer("Page.getLayoutMetrics", view.ID, metrics)
	capture := readManagerCommand(t, reader, "Page.captureScreenshot", view.ID)

	resizeDone := make(chan struct{})
	go func() {
		defer close(resizeDone)
		view.Send(t.Context(), Command{Kind: "resize", Width: 1200, Height: 590})
	}()
	defer func() { pipe.close(); <-resizeDone }()
	getWindow := readManagerCommand(t, reader, "Browser.getWindowForTarget", "")
	payload, err := json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(frameTestImage(t, 0))})
	if err != nil {
		t.Fatal(err)
	}
	pipe.deliver(cdpMessage{ID: capture.ID, Result: payload})
	answer("Page.getLayoutMetrics", view.ID, metrics)
	select {
	case <-documentDone:
	case <-time.After(time.Second):
		t.Fatal("old document still did not complete")
	}
	if _, frame, _, _ := view.Snapshot(); frame != nil {
		t.Fatal("document still published its old layout while resize was pending")
	}
	pipe.deliver(cdpMessage{ID: getWindow.ID, Result: json.RawMessage(`{"windowId":3}`)})
	answer("Browser.setWindowBounds", "", nil)
}
