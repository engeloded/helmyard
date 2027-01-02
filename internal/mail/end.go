package mail

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/letter"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

// firstOf is what is delivered together: the first messages of one sender, or the first notices.
func firstOf(queue []store.Mail) []store.Mail {
	size := 0
	for i, m := range queue {
		if size += len(m.Body); i > 0 && (m.Kind != queue[0].Kind || m.Sender != queue[0].Sender || size > maxBatch) {
			return queue[:i]
		}
	}
	return queue
}

func compose(batch []store.Mail) string {
	random := make([]byte, 4)
	_, _ = rand.Read(random) // it never fails
	mark := hex.EncodeToString(random)
	if batch[0].Kind == store.MailNotice {
		said := make([]string, len(batch))
		for i, m := range batch {
			said[i] = m.Body
		}
		return letter.WriteNotices(mark, said)
	}
	messages := make([]letter.Message, len(batch))
	for i, m := range batch {
		messages[i] = letter.Message{Name: m.SenderName, Session: m.Sender, Body: m.Body}
	}
	return letter.Write(mark, messages)
}

// end records what became of messages to one recipient and tells their senders. A notice ends
// without another one.
func (r *Room) end(ctx context.Context, batch []store.Mail, from, to store.MailState, reason string) error {
	name := batch[0].Recipient
	if row, err := r.cfg.Store.GetSession(name); err == nil {
		name = overview.Name(row)
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	var notices []store.Mail
	var failures []Failure
	for _, m := range batch {
		if m.Kind == store.MailNotice || !m.Tell {
			continue
		}
		says := outcome(to, reason)
		reachable, err := r.reachable(ctx, m.Sender)
		switch {
		case err != nil:
			// What became of the message counts more than telling of it.
			log.Printf("mail: the sender of message %s is not told: %v", m.ID, err)
		case reachable:
			notices = append(notices, store.Mail{ID: uuid.NewString(), Kind: store.MailNotice, Recipient: m.Sender, SenderName: "SessionBay",
				Body: fmt.Sprintf("Your message %s to %q (%s): %s", m.ID, name, m.Recipient, says), ExpiresAt: r.cfg.Now().Add(DefaultLife)})
		case to != store.MailDelivered && to != store.MailCancelled:
			failures = append(failures, Failure{Mail: m, To: name, Says: says})
		}
	}
	if err := r.cfg.Store.EndMail(ids(batch), from, to, reason, notices); err != nil {
		return err
	}
	for _, f := range failures {
		r.cfg.Alert(f)
	}
	return nil
}

// reachable reports that the sender is a session that has not ended for good.
func (r *Room) reachable(ctx context.Context, sender string) (bool, error) {
	if sender == "" {
		return false, nil
	}
	row, err := r.cfg.Store.GetSession(sender)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	standing, err := r.standing(ctx, row)
	return standing != holdEnded, err
}

// outcome says what became of a message.
func outcome(state store.MailState, reason string) string {
	why := ""
	if reason != "" {
		why = " " + Words(reason) + "."
	}
	switch state {
	case store.MailDelivered:
		return "delivered. It started a turn on it, which does not mean that the work is done."
	case store.MailUnclear:
		return "unclear. It may have been typed, but no turn was seen to start on it. It is not sent again: look at the session first."
	case store.MailExpired:
		if why != "" {
			why = " Until the end it waited, because" + why
		}
		return "expired. Nothing was typed." + why
	case store.MailCancelled:
		return "cancelled by someone else. Nothing was typed."
	}
	return "refused. Nothing was typed:" + why
}

// Outcome says what became of a message, or why it waits.
func Outcome(m store.Mail) string {
	switch m.State {
	case store.MailWaiting:
		if m.Reason == "" {
			return "waiting"
		}
		return "waiting: " + Words(m.Reason)
	case store.MailTyping:
		return "being typed"
	case store.MailCancelled:
		return "cancelled. Nothing was typed."
	}
	return outcome(m.State, m.Reason)
}
