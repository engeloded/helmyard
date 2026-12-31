package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBrowserEventsIgnoreInspectorBurst(t *testing.T) {
	pipe := &cdpPipe{events: make(map[*cdpSubscription]struct{}), done: make(chan struct{})}
	events, unsubscribe := pipe.listenFor(browserEvent)
	defer unsubscribe()
	for range 500 {
		pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Session: "inspector", Method: "Debugger.scriptParsed"}})
	}
	pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Session: "page", Method: "Page.loadEventFired"}})
	select {
	case got, ok := <-events:
		if !ok || got.Method != "Page.loadEventFired" {
			t.Fatalf("manager subscription did not survive: %+v", got)
		}
	default:
		t.Fatal("browser event was not delivered")
	}
}

func TestCDPSubscriptionBoundsDoNotAffectOtherListeners(t *testing.T) {
	for _, tc := range []struct {
		name      string
		capacity  int
		byteLimit int64
	}{
		{"event count", 1, 100},
		{"event bytes", 10, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pipe := &cdpPipe{events: make(map[*cdpSubscription]struct{}), done: make(chan struct{})}
			subscription, stop := pipe.subscribe(tc.capacity, tc.byteLimit, nil)
			defer stop()
			other, unsubscribe := pipe.listenFor(browserEvent)
			defer unsubscribe()

			pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Method: "first", Params: []byte("null")}})
			pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Method: "second", Params: []byte("null")}})
			pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Method: "Page.loadEventFired"}})

			if got, ok := <-subscription.events; !ok || got.Method != "first" {
				t.Fatalf("event before overflow: %+v, open = %t", got, ok)
			}
			if _, ok := <-subscription.events; ok {
				t.Fatal("overloaded subscription stayed open")
			}
			if got, ok := <-other; !ok || got.Method != "Page.loadEventFired" {
				t.Fatalf("independent listener: %+v, open = %t", got, ok)
			}
		})
	}
}

func TestCDPSubscriptionReleasesByteBudget(t *testing.T) {
	pipe := &cdpPipe{events: make(map[*cdpSubscription]struct{}), done: make(chan struct{})}
	subscription, unsubscribe := pipe.subscribe(10, 12, nil)
	defer unsubscribe()
	for _, method := range []string{"first", "second"} {
		pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Method: method, Params: []byte("null")}})
		if event, ok := subscription.next(context.Background()); !ok || event.Method != method {
			t.Fatalf("event after budget release: %+v, open = %t", event, ok)
		}
	}
}

func TestBrowserEventsIgnoreSubframeNavigationBurst(t *testing.T) {
	pipe := &cdpPipe{events: make(map[*cdpSubscription]struct{}), done: make(chan struct{})}
	events, unsubscribe := pipe.listenFor(browserEvent)
	defer unsubscribe()
	for range 500 {
		pipe.deliver(cdpMessage{cdpEvent: cdpEvent{
			Session: "page", Method: "Page.frameNavigated",
			Params: []byte(`{"frame":{"id":"child","parentId":"root"}}`),
		}})
	}
	for _, method := range []string{"Target.attachedToTarget", "Page.loadEventFired", "Page.javascriptDialogOpening", "Target.detachedFromTarget"} {
		pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Session: "page", Method: method}})
		select {
		case got, ok := <-events:
			if !ok || got.Method != method {
				t.Fatalf("after subframe burst, want %s, got %+v (open = %t)", method, got, ok)
			}
		default:
			t.Fatalf("%s was not delivered", method)
		}
	}
}

func TestBrowserInboxCoalescesPresentationEvents(t *testing.T) {
	pipe := &cdpPipe{events: make(map[*cdpSubscription]struct{}), browser: newBrowserEvents(), done: make(chan struct{}), pending: make(map[uint64]chan cdpMessage)}
	inspector, unsubscribe := pipe.subscribe(500, maxCDPMessage, nil)
	defer unsubscribe()
	reply := make(chan cdpMessage, 1)
	pipe.pending[7] = reply
	deliver := func(session, method, params string) {
		t.Helper()
		if !pipe.deliver(cdpMessage{cdpEvent: cdpEvent{Session: session, Method: method, Params: []byte(params)}}) {
			t.Fatalf("browser inbox overflow while delivering %s", method)
		}
	}
	deliver("other", "Page.screencastFrame", `{"sessionId":5,"data":"other"}`)
	deliver("page", "Page.screencastFrame", `{"sessionId":4,"data":"old"}`)
	for range 180 {
		deliver("page", "Page.frameNavigated", `{"frame":{"id":"child","parentId":"root"}}`)
		deliver("page", "Page.navigatedWithinDocument", `{"frameId":"root"}`)
	}
	deliver("", "Target.attachedToTarget", `{"sessionId":"page"}`)
	deliver("page", "Page.navigatedWithinDocument", `{"frameId":"root","url":"https://example.test/"}`)
	deliver("page", "Page.loadEventFired", `{}`)
	deliver("page", "Page.screencastFrame", `{"sessionId":4,"data":"latest"}`)
	deliver("page", "Page.javascriptDialogOpening", `{}`)
	deliver("", "Target.detachedFromTarget", `{"sessionId":"page"}`)
	pipe.deliver(cdpMessage{ID: 7})
	if len(reply) != 1 || len(inspector.events) != 368 {
		t.Fatalf("other CDP consumers lost data: replies = %d, inspector events = %d", len(reply), len(inspector.events))
	}

	want := []struct {
		method string
		params string
		ack    int
	}{
		{"Page.screencastFrame", `{"sessionId":5,"data":"other"}`, 5},
		{"Page.screencastFrame", "", 4},
		{"Target.attachedToTarget", `{"sessionId":"page"}`, 0},
		{"Page.navigatedWithinDocument", `{"frameId":"root","url":"https://example.test/"}`, 0},
		{"Page.loadEventFired", `{}`, 0},
		{"Page.screencastFrame", `{"sessionId":4,"data":"latest"}`, 4},
		{"Page.javascriptDialogOpening", `{}`, 0},
		{"Target.detachedFromTarget", `{"sessionId":"page"}`, 0},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, expected := range want {
		got, ok := pipe.nextBrowserEvent(ctx)
		if !ok || got.Method != expected.method || string(got.Params) != expected.params {
			t.Fatalf("event = %+v (open = %t), want %+v", got, ok, expected)
		}
		if expected.ack == 0 && got.frameACK != nil || expected.ack != 0 && (got.frameACK == nil || *got.frameACK != expected.ack) {
			t.Fatalf("event ACK = %v, want %d", got.frameACK, expected.ack)
		}
	}
	if pipe.browser.queue.Len() != 0 || pipe.browser.bytes != 0 || len(pipe.browser.pending) != 0 {
		t.Fatal("drained browser inbox retained events")
	}
}

func TestBrowserInboxPreservesOrderedEventsAtCapacity(t *testing.T) {
	queue := newBrowserEvents()
	for range maxBrowserEvents {
		if !queue.offer(cdpEvent{Method: "Page.javascriptDialogOpening"}) {
			t.Fatal("browser inbox reached capacity early")
		}
	}
	if queue.offer(cdpEvent{Method: "Target.detachedFromTarget"}) {
		t.Fatal("browser inbox silently accepted a lifecycle event beyond capacity")
	}
}

func TestBrowserInboxReleasesImagesBeforeOrderedEvents(t *testing.T) {
	queue := newBrowserEvents()
	image := append([]byte(`{"sessionId":9,"data":"`), bytes.Repeat([]byte("A"), 11<<20)...)
	image = append(image, []byte(`"}`)...)
	for _, session := range []string{"first", "second", "third"} {
		if !queue.offer(cdpEvent{Session: session, Method: "Page.screencastFrame", Params: image}) {
			t.Fatal("image pressure overflowed the browser inbox")
		}
	}
	if !queue.offer(cdpEvent{Method: "Page.javascriptDialogOpening"}) {
		t.Fatal("image pressure blocked a dialog event")
	}
	for _, session := range []string{"first", "second", "third"} {
		event := queue.remove(queue.queue.Front())
		if event.Session != session || event.frameACK == nil || *event.frameACK != 9 || (event.Params == nil) != (session == "first") {
			t.Fatalf("wrong retained image or ACK for %s (session=%s, frameACK=%v, image bytes=%d)", session, event.Session, event.frameACK, len(event.Params))
		}
	}
	if event := queue.remove(queue.queue.Front()); event.Method != "Page.javascriptDialogOpening" {
		t.Fatalf("ordered event = %s", event.Method)
	}
	if queue.bytes != 0 {
		t.Fatalf("drained inbox retained %d bytes", queue.bytes)
	}
}

func TestCDPClosesOnOrderedBrowserEventOverflow(t *testing.T) {
	commandReader, commandWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer commandReader.Close()
	defer commandWriter.Close()
	eventReader, eventWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer eventReader.Close()
	defer eventWriter.Close()
	pipe := newCDPPipe(commandWriter, eventReader)
	defer pipe.close()

	packet := []byte(`{"method":"Page.javascriptDialogOpening","sessionId":"page"}`)
	stream := bytes.Repeat(append(packet, 0), maxBrowserEvents+1)
	if _, err := eventWriter.Write(stream); err != nil {
		t.Fatal(err)
	}
	select {
	case <-pipe.done:
	case <-time.After(time.Second):
		t.Fatal("CDP stayed open after ordered events exceeded capacity")
	}
	if event, ok := pipe.nextBrowserEvent(context.Background()); ok {
		t.Fatalf("CDP delivered %s after the connection closed", event.Method)
	}
}

func TestCDPAdmissionReturnsBeforePipeWrite(t *testing.T) {
	commandReader, commandWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer commandReader.Close()
	defer commandWriter.Close()
	eventReader, eventWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer eventReader.Close()
	defer eventWriter.Close()
	pipe := newCDPPipe(commandWriter, eventReader)
	defer pipe.close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	type admission struct {
		response func(any) error
		err      error
	}
	admitted := make(chan admission, 1)
	go func() {
		response, err := pipe.send(ctx, "page", "first", strings.Repeat("x", 1<<20))
		admitted <- admission{response, err}
	}()
	var first admission
	select {
	case first = <-admitted:
		if first.err != nil {
			t.Fatal(first.err)
		}
	case <-time.After(time.Second):
		t.Fatal("CDP command admission blocked on Chromium's pipe")
	}
	discardCtx, discard := context.WithCancel(ctx)
	defer discard()
	discarded, err := pipe.send(discardCtx, "page", "discarded", nil)
	if err != nil {
		t.Fatal(err)
	}
	discard()
	if err := discarded(nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("discarded command error = %v", err)
	}
	second, err := pipe.send(ctx, "page", "second", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := commandReader.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(commandReader)
	for _, method := range []string{"first", "second"} {
		packet, err := reader.ReadBytes(0)
		if err != nil {
			t.Fatal(err)
		}
		var command cdpMessage
		if err := json.Unmarshal(packet[:len(packet)-1], &command); err != nil {
			t.Fatal(err)
		}
		if command.Method != method {
			t.Fatalf("command = %s, want %s", command.Method, method)
		}
		if _, err := fmt.Fprintf(eventWriter, "{\"id\":%d}\x00", command.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.response(nil); err != nil {
		t.Fatal(err)
	}
	if err := second(nil); err != nil {
		t.Fatal(err)
	}
}

func TestCDPReservesScreencastACKAdmission(t *testing.T) {
	pipe := &cdpPipe{
		done: make(chan struct{}), pending: make(map[uint64]chan cdpMessage),
		commands: make(chan cdpCommand, maxCDPCommands+1),
	}
	for i := range maxCDPCommands {
		command := cdpCommand{ctx: context.Background(), packet: []byte("input"), id: uint64(i + 1)}
		if err := pipe.admit(command, make(chan cdpMessage, 1)); err != nil {
			t.Fatalf("input admission %d: %v", i, err)
		}
	}
	command := cdpCommand{ctx: context.Background(), packet: []byte("input"), id: maxCDPCommands + 1}
	if err := pipe.admit(command, make(chan cdpMessage, 1)); !errors.Is(err, errCDPBusy) {
		t.Fatalf("input unexpectedly used reserved ACK capacity: %v", err)
	}
	ack := cdpCommand{ctx: context.Background(), packet: []byte("ack"), id: maxCDPCommands + 2, ack: true}
	if err := pipe.admit(ack, make(chan cdpMessage, 1)); err != nil {
		t.Fatalf("input blocked a screencast ACK: %v", err)
	}
	if queued := len(pipe.commands); queued != maxCDPCommands+1 {
		t.Fatalf("queued commands = %d", queued)
	}
}

func TestCDPCancelsPartialCommandWrite(t *testing.T) {
	commandReader, commandWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer commandReader.Close()
	defer commandWriter.Close()
	eventReader, eventWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer eventReader.Close()
	defer eventWriter.Close()
	pipe := newCDPPipe(commandWriter, eventReader)
	defer pipe.close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	response, err := pipe.send(ctx, "page", "Input.insertText", strings.Repeat("x", 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	if err := commandReader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// Chromium has only received a prefix of the NUL-framed command.
	var prefix [1]byte
	if _, err := commandReader.Read(prefix[:]); err != nil || prefix[0] != '{' {
		t.Fatalf("command did not begin writing: %q, %v", prefix[:], err)
	}
	cancel()
	if err := response(nil); !errors.Is(err, context.Canceled) && !errors.Is(err, errCDPClosed) {
		t.Fatalf("canceled write returned %v", err)
	}
	select {
	case <-pipe.done:
	case <-time.After(time.Second):
		t.Fatal("canceled partial command remained blocked in the pipe")
	}
}

// deadlineObserved signals when write has passed its initial cancellation check.
type deadlineObserved struct {
	context.Context
	entered chan struct{}
}

func (c deadlineObserved) Deadline() (time.Time, bool) {
	close(c.entered)
	return c.Context.Deadline()
}

func TestCDPCancelsBlockedWriteWithoutBreakingPipe(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	eventReader, eventWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer eventReader.Close()
	defer eventWriter.Close()
	pipe := newCDPPipe(writer, eventReader)
	defer pipe.close()
	if err := writer.SetWriteDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	const fillerSize = 1 << 20
	filled, err := writer.Write(bytes.Repeat([]byte("x"), fillerSize))
	if !errors.Is(err, os.ErrDeadlineExceeded) || filled <= 0 || filled >= fillerSize {
		t.Fatalf("could not fill command pipe: %d written, %v", filled, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	written := make(chan error, 1)
	go func() {
		written <- pipe.write(deadlineObserved{Context: ctx, entered: entered}, []byte("stale\x00"), false)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("command did not begin writing")
	}
	cancel()
	select {
	case err := <-written:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled write = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled write remained blocked")
	}

	if err := reader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	packets := bufio.NewReader(reader)
	if _, err := packets.Discard(filled); err != nil {
		t.Fatal(err)
	}
	freshCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := pipe.write(freshCtx, []byte("fresh\x00"), false); err != nil {
		t.Fatalf("next command write failed: %v", err)
	}
	packet, err := packets.ReadString(0)
	if err != nil || packet != "fresh\x00" {
		t.Fatalf("next packet = %q, %v", packet, err)
	}
}
