package notifier

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// slow is a background transport that answers when it is told to.
type slow struct {
	answer chan error
	calls  atomic.Int32
}

func (s *slow) Send(context.Context, Event) error { s.calls.Add(1); return <-s.answer }
func (s *slow) Background()                       {}

type counted struct{ calls atomic.Int32 }

func (c *counted) Send(context.Context, Event) error { c.calls.Add(1); return nil }

func TestABackgroundTransportHoldsUpNoOtherAndIsRetried(t *testing.T) {
	server, bell := &slow{answer: make(chan error)}, &counted{}
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	n := New(Config{Transports: []Transport{server, bell}, Now: func() time.Time { return now }})
	open := []item{{event: Event{Key: "a"}, alerts: true}, {event: Event{Key: "b"}, alerts: true}}
	n.observe(open, nil, nil)
	round := func() {
		for n.deliver(t.Context()) {
		}
	}
	round() // the server has not answered, and both alerts are on the bell
	if bell.calls.Load() != 2 {
		t.Fatal("the bell waited", bell.calls.Load())
	}
	now = now.Add(retryMin)
	round() // still under way: nothing is sent twice
	server.answer <- errors.New("down")
	server.answer <- nil
	n.sending.Wait()
	if server.calls.Load() != 2 {
		t.Fatal(server.calls.Load())
	}
	now = now.Add(retryMax)
	go func() { server.answer <- nil }()
	round()
	n.sending.Wait()
	now = now.Add(retryMax)
	round()
	n.sending.Wait()
	if server.calls.Load() != 3 || bell.calls.Load() != 2 {
		t.Fatal("retried what failed, once:", server.calls.Load(), bell.calls.Load())
	}
}

func TestRunWaitsForWhatIsBeingSent(t *testing.T) {
	server := &slow{answer: make(chan error)}
	n := New(Config{Transports: []Transport{server}})
	n.observe([]item{{event: Event{Key: "a"}, alerts: true}}, nil, nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	n.wake <- struct{}{}
	go func() { n.Run(ctx); close(done) }()
	for server.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
		t.Fatal("ended with a send under way")
	case <-time.After(50 * time.Millisecond):
	}
	server.answer <- nil
	<-done
}
