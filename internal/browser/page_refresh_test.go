package browser

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestDuplicateScreencastSupersedesInFlightStill(t *testing.T) {
	m, child, pane, ctx := frameTimestampTestPane(t)
	live := frameTestImage(t, 40)
	present := func(stamp float64) {
		t.Helper()
		offerScreencastTestFrame(t, child, pane, live, time.Now(), stamp)
		event, ok := child.pipe.nextBrowserFrame(ctx)
		if !ok {
			t.Fatal("live frame missing")
		}
		m.presentFrame(child, event)
	}
	present(1)

	nextCommand := func(method string) uint64 {
		t.Helper()
		select {
		case command := <-child.pipe.commands:
			var request cdpMessage
			if err := json.Unmarshal(command.packet[:len(command.packet)-1], &request); err != nil || request.Method != method {
				t.Fatalf("got method %q, want %q (%v)", request.Method, method, err)
			}
			return command.id
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", method)
			return 0
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		m.mu.Lock()
		defer m.mu.Unlock()
		pane.refreshPaint = true
		pane.refreshDocumentLocked()
	}()
	id := nextCommand("Page.getNavigationHistory")
	child.pipe.deliver(cdpMessage{ID: id, Result: []byte(`{}`)})
	id = nextCommand("Page.getLayoutMetrics")
	child.pipe.deliver(cdpMessage{ID: id, Result: []byte(`{"cssVisualViewport":{"clientWidth":2,"clientHeight":2}}`)})
	id = nextCommand("Page.captureScreenshot")

	// The latest stream image is byte-identical, but it still makes the
	// pending screenshot obsolete even though viewers need no new image.
	present(2)
	still, err := json.Marshal(map[string][]byte{"data": frameTestImage(t, 130)})
	if err != nil {
		t.Fatal(err)
	}
	child.pipe.deliver(cdpMessage{ID: id, Result: still})
	id = nextCommand("Page.getLayoutMetrics")
	child.pipe.deliver(cdpMessage{ID: id, Result: json.RawMessage(`{"cssVisualViewport":{"clientWidth":2,"clientHeight":2}}`)})
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("refresh did not finish")
	}
	if pane.sequence != 1 || !bytes.Equal(pane.frame, live) {
		t.Fatal("still replaced a newer byte-identical screencast frame")
	}
}
