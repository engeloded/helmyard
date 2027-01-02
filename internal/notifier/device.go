package notifier

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/marker"
)

const (
	// NewDevice is what an alert says of a browser that logged in. It is about no session, and nothing
	// waits for an answer.
	NewDevice marker.Kind = "new_device"
	// UnknownDevice is a browser that did not say what it is.
	UnknownDevice = "Unknown browser"

	devicePage = "/settings/remote"
	// tellTimeout bounds one send of an alert that Tell got.
	tellTimeout = 20 * time.Second
)

// DeviceKey is that of the alert of this login.
func DeviceKey(id string) string { return "device|" + id }

// DeviceEvent is the alert of a login. The name is what the browser called itself. Again says that it sent a
// login that was still good, which the new one replaces.
func DeviceEvent(id, name string, again bool) Event {
	title := "A new device logged in"
	if again {
		title = "A device logged in again"
	}
	return Event{Key: DeviceKey(id), Title: title, Message: cmp.Or(name, UnknownDevice), Asks: NewDevice}
}

const addressKey = "device|address"

// AddressEvent is the alert of a change of the address for the user's devices. It is news of who can get in, as
// that of a login is, and is shown like one.
func AddressEvent(title, message string) Event {
	return Event{Key: addressKey, Title: title, Message: message, Asks: NewDevice}
}

// edge is what the page and the service worker tell alerts apart by.
func (e Event) edge() string {
	switch {
	case e.Asks == NewDevice:
		return string(NewDevice)
	case IsPull(e.Asks):
		return pullEdge
	}
	return edgeOf(e.Asks)
}

// Tell sends an alert that is about no session. It is not among what waits, and goes out once: what a
// device did not get is still on the bell, which has it when Tell returns. The others are sent to on
// the side, and Wait waits for them.
func (n *Notifier) Tell(ev Event) {
	send := func(name string, do func(context.Context) error) {
		n.telling.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), tellTimeout)
			defer cancel()
			if err := guard.Do("sending an alert", func() error { return do(ctx) }); err != nil {
				log.Printf("notifier: %s: %v", name, err)
			}
		})
	}
	for i, t := range n.cfg.Transports {
		name := fmt.Sprintf("%T#%d", t, i)
		if multi, ok := t.(devices); ok {
			for _, d := range multi.Destinations() {
				send(name+":"+d, func(ctx context.Context) error { return multi.SendTo(ctx, d, ev) })
			}
			continue
		}
		if _, ok := t.(background); ok {
			send(name, func(ctx context.Context) error { return t.Send(ctx, ev) })
			continue
		}
		if err := t.Send(context.Background(), ev); err != nil {
			log.Printf("notifier: %s: %v", name, err)
		}
	}
}

// Wait returns when what Tell got is sent. Nobody may call Tell any more.
func (n *Notifier) Wait() { n.telling.Wait() }
