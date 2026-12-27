package store

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func letterTo(s *Store, id, to string) Mail {
	return Mail{ID: id, Kind: MailMessage, Recipient: to, Sender: "from", SenderName: "Sender", Body: "text of " + id, Tell: true, ExpiresAt: s.now().Add(time.Hour)}
}

func TestMail(t *testing.T) {
	s, _ := newStore(t)
	for _, id := range []string{"b", "a", "c"} {
		if m, err := s.AddMail(letterTo(s, id, "to")); err != nil || m.State != MailWaiting || m.Body != "text of "+id || !m.Tell {
			t.Fatalf("%+v %v", m, err)
		}
	}
	again := letterTo(s, "a", "to")
	again.Body = "other"
	if m, err := s.AddMail(again); !errors.Is(err, ErrMailKnown) || m.Body != "text of a" {
		t.Errorf("a repeated id: %+v %v", m, err)
	}
	if err := s.HoldMail([]string{"a", "b"}, "turn"); err != nil {
		t.Fatal(err)
	}
	if err := s.EndMail([]string{"c"}, MailWaiting, MailCancelled, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimMail([]string{"b", "c"}); !errors.Is(err, ErrMailMoved) {
		t.Errorf("one of them was cancelled: %v", err)
	}
	open, err := s.OpenMail()
	if err != nil || len(open) != 2 || open[0].ID != "b" || open[0].State != MailWaiting || open[0].Reason != "turn" {
		t.Fatalf("a claim is all or none: %+v %v", open, err)
	}
	if err := s.ClaimMail([]string{"b", "a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimMail([]string{"a"}); !errors.Is(err, ErrMailMoved) {
		t.Errorf("claimed twice: %v", err)
	}
	notice := Mail{ID: "n", Kind: MailNotice, Recipient: "from", Body: "it arrived", ExpiresAt: s.now().Add(time.Hour)}
	if err := s.EndMail([]string{"b", "a"}, MailTyping, MailDelivered, "", []Mail{notice}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndMail([]string{"b"}, MailTyping, MailUnclear, "", nil); !errors.Is(err, ErrMailMoved) {
		t.Errorf("ended twice: %v", err)
	}
	if m, err := s.Mail("b"); err != nil || m.State != MailDelivered || m.Body != "" || m.Reason != "" {
		t.Errorf("%+v %v", m, err)
	}
	if recent, err := s.RecentMail("from", 2); err != nil || len(recent) != 2 || recent[1].ID != "n" {
		t.Errorf("%+v %v", recent, err)
	}
	if err := s.PruneMail(s.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if all, err := s.RecentMail("", 10); err != nil || len(all) != 1 || all[0].ID != "n" {
		t.Errorf("only what ended is forgotten: %+v %v", all, err)
	}
}

func TestMailQueueIsBounded(t *testing.T) {
	s, _ := newStore(t)
	for i := range maxWaitingMail {
		if _, err := s.AddMail(letterTo(s, string(rune('A'+i)), "to")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddMail(letterTo(s, "one more", "to")); !errors.Is(err, ErrMailFull) {
		t.Errorf("%v", err)
	}
	if _, err := s.AddMail(letterTo(s, "other", "else")); err != nil {
		t.Errorf("another recipient: %v", err)
	}
	if states := []MailState{MailWaiting, MailTyping}; slices.ContainsFunc(states, MailState.Ended) {
		t.Error("these have not ended")
	}
}
