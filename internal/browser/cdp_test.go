package browser

import "testing"

func TestBrowserEventsIgnoreInspectorBurst(t *testing.T) {
	pipe := &cdpPipe{events: make(map[chan cdpEvent]func(cdpEvent) bool), done: make(chan struct{})}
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
