package mail

import (
	"context"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestARecipientThatBreaksTheDeliveryKeepsNoOther(t *testing.T) {
	r := newRig(t, "bad", "worse", "good")
	r.room.cfg.Deliver = func(ctx context.Context, id, text string, begin func() error) (store.MessageOutcome, store.MessageRefusal, error) {
		switch id {
		case "bad":
			panic("the words on the screen")
		case "worse":
			r.check(begin())
			panic("the words on the screen")
		}
		return r.deliver(ctx, id, text, begin)
	}
	bad, worse, good := r.send(Request{To: "bad", Text: "one"}), r.send(Request{To: "worse", Text: "two"}), r.send(Request{To: "good", Text: "three"})
	r.pass()
	r.want(bad.ID, store.MailWaiting, string(store.RefusedUnchecked))
	r.want(worse.ID, store.MailUnclear, "")
	r.want(good.ID, store.MailDelivered, "")
	r.room.cfg.Deliver = r.deliver // it is looked at again
	r.pass()
	r.want(bad.ID, store.MailDelivered, "")
}
