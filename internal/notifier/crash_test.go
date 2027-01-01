package notifier

import (
	"context"
	"testing"

	"github.com/engeloded/sessionbay/internal/marker"
)

type breaks struct{ times int }

func (b *breaks) Send(context.Context, Event) error {
	if b.times++; b.times == 1 {
		panic("what the agent asked")
	}
	return nil
}

// The lock is released during a send, so a panic there must not reach what releases it again.
func TestATransportThatPanicsIsTriedAgain(t *testing.T) {
	r := newRig(t)
	bad := &breaks{}
	r.cfg.Transports = []Transport{bad, r.to}
	r.n = New(r.cfg)
	r.see(0, ask(marker.Question, "q", "which?"))
	r.want(1, "the other transport has it")
	r.see(retryMax, ask(marker.Question, "q", "which?"))
	if bad.times != 2 {
		t.Errorf("sent %d times", bad.times)
	}
}
