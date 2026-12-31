package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"testing"
	"time"
)

func TestScreencastPaintDoesNotWaitForIframeSetup(t *testing.T) {
	commandReader, commandWriter := frameTestPipe(t)
	eventReader, eventWriter := frameTestPipe(t)
	pipe := newCDPPipe(commandWriter, eventReader)
	defer pipe.close()

	m := New(t.TempDir())
	child := &chromium{pipe: pipe}
	first := frameTestPane(m, child, "popup-owner")
	second := frameTestPane(m, child, "streaming")
	view := &View{ID: "viewer", p: second, wake: make(chan struct{}, 1)}
	second.views[view.ID] = view
	m.processes[child] = &browserProcess{child: child, panes: map[*pane]struct{}{first: {}, second: {}}}
	defer func() {
		m.mu.Lock()
		delete(m.processes, child)
		m.mu.Unlock()
		m.cancel()
	}()
	go m.watch(child)

	if err := commandReader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	commands := bufio.NewReader(commandReader)
	writeEvent := func(event cdpEvent) {
		t.Helper()
		packet, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := eventWriter.Write(append(packet, 0)); err != nil {
			t.Fatal(err)
		}
	}
	checkCommand := func(session, method string) {
		t.Helper()
		packet, err := commands.ReadBytes(0)
		if err != nil {
			t.Fatalf("waiting for %s: %v", method, err)
		}
		var command cdpMessage
		if err := json.Unmarshal(packet[:len(packet)-1], &command); err != nil {
			t.Fatal(err)
		}
		if command.Method != method || command.Session != session {
			t.Fatalf("got %s for %s, want %s for %s", command.Method, command.Session, method, session)
		}
	}

	writeEvent(cdpEvent{
		Session: first.root.Session, Method: "Target.attachedToTarget",
		Params: []byte(`{"sessionId":"iframe","targetInfo":{"type":"iframe"},"waitingForDebugger":true}`),
	})
	checkCommand("iframe", "Page.setInterceptFileChooserDialog")

	// Withhold the iframe protection reply. Another pane's frame must make
	// it to the viewer even while the shared lifecycle worker is waiting.
	jpegBytes, frame := frameTestJPEG(t)

	writeEvent(cdpEvent{Session: second.root.Session, Method: "Page.screencastFrame", Params: frame})
	checkCommand(second.root.Session, "Page.screencastFrameAck")
	select {
	case <-view.Updates():
	case <-time.After(time.Second):
		t.Fatal("viewer never received the frame during iframe setup")
	}
	_, data, _, _ := view.Snapshot()
	if !bytes.Equal(data, jpegBytes) {
		t.Fatalf("viewer received %d bytes of frame data, want %d", len(data), len(jpegBytes))
	}
}

func TestScreencastIgnoresDequeuedFrameFromPreviousCapture(t *testing.T) {
	m := New(t.TempDir())
	defer m.cancel()
	pipe := &cdpPipe{browser: newBrowserEvents(), done: make(chan struct{}), acks: make(chan []byte, maxScreencastACKs)}
	child := &chromium{pipe: pipe}
	returning := frameTestPane(m, child, "returning")
	m.processes[child] = &browserProcess{child: child, panes: map[*pane]struct{}{returning: {}}}
	jpegBytes, frame := frameTestJPEG(t)
	event := cdpEvent{Session: returning.root.Session, Method: "Page.screencastFrame", Params: frame}
	if !pipe.deliver(cdpMessage{cdpEvent: event}) {
		t.Fatal("previous frame not accepted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	old, ok := pipe.nextBrowserFrame(ctx)
	if !ok {
		t.Fatal("previous frame not queued")
	}

	returning.targetEpoch++
	returning.frameCutoff = frameCutoff{epoch: returning.targetEpoch, sequence: pipe.discardBrowserFrame(event.Session)}
	m.presentFrame(child, old)
	if len(returning.frame) != 0 {
		t.Fatal("frame from the previous capture replaced the new view")
	}

	if !pipe.deliver(cdpMessage{cdpEvent: event}) {
		t.Fatal("new frame not accepted")
	}
	fresh, ok := pipe.nextBrowserFrame(ctx)
	if !ok {
		t.Fatal("new frame not queued")
	}
	m.presentFrame(child, fresh)
	if !bytes.Equal(returning.frame, jpegBytes) {
		t.Fatal("frame from the resumed capture was not displayed")
	}
}

func frameTestJPEG(t *testing.T) ([]byte, []byte) {
	t.Helper()
	jpegBytes := frameTestImage(t, 0)
	frame, err := json.Marshal(map[string]any{
		"sessionId": 8, "data": jpegBytes, "metadata": map[string]float64{"deviceWidth": 2, "deviceHeight": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	return jpegBytes, frame
}

func frameTestImage(t *testing.T, shade uint8) []byte {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, 2, 2))
	for i := range picture.Pix {
		picture.Pix[i] = shade
	}
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, picture, nil); err != nil {
		t.Fatal(err)
	}
	return jpegBytes.Bytes()
}

func frameTestPipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = reader.Close()
		_ = writer.Close()
	})
	return reader, writer
}

func frameTestPane(m *Manager, child *chromium, id string) *pane {
	p := m.newPane(id, "test")
	p.child, p.root = child, &pageTarget{ID: id, Session: id + "-session"}
	return p
}

func TestScreencastRejectsLateFrameFromBeforeRestart(t *testing.T) {
	m, child, pane, ctx := frameTimestampTestPane(t)
	lateWall := time.Now().Add(-time.Second)
	go func() {
		select {
		case command := <-child.pipe.commands:
			child.pipe.deliver(cdpMessage{ID: command.id})
		case <-ctx.Done():
		}
	}()
	m.mu.Lock()
	err := pane.captureLocked(ctx, pane.root)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	offerTimestampTestFrame(t, child, pane, lateWall, 100)
	late, ok := child.pipe.nextBrowserFrame(ctx)
	if !ok {
		t.Fatal("late frame missing from visual inbox")
	}
	m.presentFrame(child, late)
	if pane.sequence != 0 {
		t.Fatal("frame known to predate the restarted capture was displayed")
	}
	offerTimestampTestFrame(t, child, pane, time.Now(), 101)
	fresh, ok := child.pipe.nextBrowserFrame(ctx)
	if !ok {
		t.Fatal("fresh frame missing from visual inbox")
	}
	m.presentFrame(child, fresh)
	if pane.sequence != 1 || len(child.pipe.acks) != 2 {
		t.Fatal("fresh image was lost or an old frame was left unacknowledged")
	}
	// A backward wall-clock adjustment cannot hold the resumed picture for
	// a minute when the compositor's monotonic capture time still advances.
	offerTimestampTestFrame(t, child, pane, time.Now().Add(-time.Minute), 102)
	afterStep, ok := child.pipe.nextBrowserFrame(ctx)
	if !ok {
		t.Fatal("frame after wall-clock change missing from visual inbox")
	}
	m.presentFrame(child, afterStep)
	if pane.sequence != 2 || len(child.pipe.acks) != 3 {
		t.Fatal("wall timestamp blocked a frame with advancing monotonic time")
	}
}

func TestScreencastRejectsOutOfOrderCompositorFrames(t *testing.T) {
	m, child, pane, ctx := frameTimestampTestPane(t)
	for _, stamp := range []float64{20, 19} {
		offerTimestampTestFrame(t, child, pane, time.Now(), stamp)
		event, ok := child.pipe.nextBrowserFrame(ctx)
		if !ok {
			t.Fatal("frame missing from visual inbox")
		}
		m.presentFrame(child, event)
	}
	if pane.sequence != 1 || len(child.pipe.acks) != 2 {
		t.Fatalf("published %d images and admitted %d ACKs while encoding responses arrived out of order", pane.sequence, len(child.pipe.acks))
	}
	// Also keep a newer image while it is still waiting for publication.
	for _, stamp := range []float64{22, 21} {
		offerTimestampTestFrame(t, child, pane, time.Now(), stamp)
	}
	event, ok := child.pipe.nextBrowserFrame(ctx)
	if !ok {
		t.Fatal("newer pending frame was lost")
	}
	if event.capture.Monotonic != 22 {
		t.Fatalf("pending image has timestamp %v, want 22", event.capture.Monotonic)
	}
	// Metadata is optional. A stream without it must keep painting.
	offerTimestampTestFrame(t, child, pane, time.Time{}, 0)
	event, ok = child.pipe.nextBrowserFrame(ctx)
	if !ok {
		t.Fatal("frame without timestamps was lost")
	}
	m.presentFrame(child, event)
	if pane.sequence != 2 || len(child.pipe.acks) != 5 {
		t.Fatal("frame without timestamps was not displayed or acknowledged")
	}
}

func frameTimestampTestPane(t *testing.T) (*Manager, *chromium, *pane, context.Context) {
	t.Helper()
	m := New(t.TempDir())
	t.Cleanup(m.cancel)
	pipe := &cdpPipe{
		browser: newBrowserEvents(), done: make(chan struct{}), pending: make(map[uint64]chan cdpMessage),
		commands: make(chan cdpCommand, 1), acks: make(chan []byte, maxScreencastACKs),
	}
	child := &chromium{pipe: pipe}
	p := frameTestPane(m, child, "timed")
	m.processes[child] = &browserProcess{child: child, panes: map[*pane]struct{}{p: {}}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	t.Cleanup(cancel)
	return m, child, p, ctx
}

func offerTimestampTestFrame(t *testing.T, child *chromium, pane *pane, wall time.Time, monotonic float64) {
	t.Helper()
	offerScreencastTestFrame(t, child, pane, frameTestImage(t, uint8(monotonic*7)), wall, monotonic)
}

func offerScreencastTestFrame(t *testing.T, child *chromium, pane *pane, image []byte, wall time.Time, monotonic float64) {
	t.Helper()
	metadata := map[string]float64{}
	if !wall.IsZero() {
		metadata["timestamp"] = float64(wall.UnixNano()) / float64(time.Second)
		metadata["monotonicTimestamp"] = monotonic
	}
	params, err := json.Marshal(map[string]any{"sessionId": 8, "data": image, "metadata": metadata})
	if err != nil {
		t.Fatal(err)
	}
	event := cdpEvent{Session: pane.root.Session, Method: "Page.screencastFrame", Params: params}
	if !child.pipe.deliver(cdpMessage{cdpEvent: event}) {
		t.Fatal("lost frame transport")
	}
}

func TestScreencastSuppressesIdenticalImages(t *testing.T) {
	m, child, pane, ctx := frameTimestampTestPane(t)
	view := &View{ID: "viewer", p: pane, wake: make(chan struct{}, 1)}
	pane.views[view.ID] = view
	image := frameTestImage(t, 0)
	for i, stamp := range []float64{20, 21} {
		offerScreencastTestFrame(t, child, pane, image, time.Now(), stamp)
		frame, ok := child.pipe.nextBrowserFrame(ctx)
		if !ok {
			t.Fatal("frame missing from visual inbox")
		}
		frame.image.width, frame.image.height = float64(2+i*2), 2
		m.presentFrame(child, frame)
		select {
		case <-view.Updates():
			if i > 0 {
				t.Fatal("duplicate image woke the viewer")
			}
		default:
			if i == 0 {
				t.Fatal("initial image did not wake the viewer")
			}
		}
	}
	if pane.sequence != 1 || pane.pixelScaleX != 2 || pane.frameCutoff.latest.Monotonic != 21 || len(child.pipe.acks) != 2 {
		t.Fatal("duplicate image did not preserve display sequence while applying scale, cutoff and ACK")
	}
}

func TestScreencastDefersInvalidBase64ToVisualWorker(t *testing.T) {
	m, child, pane, ctx := frameTimestampTestPane(t)
	params := []byte(`{"data":"invalid base64","sessionId":7}`)
	event := cdpEvent{Session: pane.root.Session, Method: "Page.screencastFrame", Params: params}
	if !child.pipe.deliver(cdpMessage{cdpEvent: event}) || len(child.pipe.acks) != 1 {
		t.Fatal("invalid image failed to receive an ACK")
	}
	frame, ok := child.pipe.nextBrowserFrame(ctx)
	if !ok || frame.image.data != "invalid base64" {
		t.Fatal("reader decoded the image instead of deferring to the visual worker")
	}
	m.presentFrame(child, frame)
	if pane.sequence != 0 {
		t.Fatal("invalid image was displayed")
	}
}
