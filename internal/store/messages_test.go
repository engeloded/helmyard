package store

import (
	"errors"
	"testing"
)

func TestSessionMessages(t *testing.T) {
	s, _ := newStore(t)
	running(t, s, session("s"))
	sent, err := s.RecordMessage(SessionMessage{ID: "a", SessionID: "s", Outcome: MessageUnconfirmed})
	if err != nil || sent.CreatedAt.IsZero() {
		t.Fatalf("%+v %v", sent, err)
	}
	if _, err := s.RecordMessage(SessionMessage{ID: "b", SessionID: "s", Outcome: MessageRefused, Reason: RefusedBusy}); err != nil {
		t.Fatal(err)
	}
	_, err = s.RecordMessage(SessionMessage{ID: "a", SessionID: "s", Outcome: MessageUnconfirmed})
	wantErr(t, err, ErrMessageKnown)
	_, err = s.RecordMessage(SessionMessage{ID: "c", SessionID: "nobody", Outcome: MessageUnconfirmed})
	wantErr(t, err, ErrNotFound)
	if err := s.SettleMessage("a", MessageDelivered, ""); err != nil {
		t.Fatal(err)
	}
	sent.Outcome = MessageDelivered
	if got, err := s.SessionMessage("a"); err != nil || got != sent {
		t.Fatalf("%+v %v, want %+v", got, err, sent)
	}
	for _, id := range []string{"a", "b", "missing"} {
		if err := s.SettleMessage(id, MessageRefused, RefusedDraft); !errors.Is(err, ErrNotFound) {
			t.Errorf("settle %s: %v", id, err)
		}
	}
	for name, m := range map[string]SessionMessage{
		"no id":                    {SessionID: "s", Outcome: MessageDelivered},
		"no session":               {ID: "d", Outcome: MessageDelivered},
		"refused without a reason": {ID: "d", SessionID: "s", Outcome: MessageRefused},
		"a reason, not refused":    {ID: "d", SessionID: "s", Outcome: MessageDelivered, Reason: RefusedBusy},
		"unknown outcome":          {ID: "d", SessionID: "s", Outcome: "lost"},
	} {
		if _, err := s.RecordMessage(m); err == nil {
			t.Errorf("%s: recorded", name)
		}
	}
}

// Only a shell line that waits can get another record than its last one.
func TestSettleWaiting(t *testing.T) {
	s, _ := newStore(t)
	running(t, s, session("s"))
	for id, reason := range map[string]MessageRefusal{"waits": RefusedShellDropped, "refused": RefusedDraft} {
		if _, err := s.RecordMessage(SessionMessage{ID: id, SessionID: "s", Outcome: MessageRefused, Reason: reason}); err != nil {
			t.Fatal(err)
		}
	}
	wantErr(t, s.SettleWaiting("refused", MessageUnconfirmed, ""), ErrNotFound)
	if err := s.SettleWaiting("waits", MessageRefused, ""); err == nil {
		t.Error("refused without a reason")
	}
	if err := s.SettleWaiting("waits", MessageUnconfirmed, ""); err != nil {
		t.Fatal(err)
	}
	if m, err := s.SessionMessage("waits"); err != nil || m.Outcome != MessageUnconfirmed || m.Reason != "" {
		t.Errorf("on record: %+v, %v", m, err)
	}
	wantErr(t, s.SettleWaiting("waits", MessageRefused, RefusedShellCancelled), ErrNotFound)
}
