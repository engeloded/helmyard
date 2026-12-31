package browser

import (
	"context"
	"testing"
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
