package store

import (
	"errors"
	"testing"
	"time"
)

func TestSeenTurns(t *testing.T) {
	s, _ := newStore(t)
	running(t, s, session("a"))
	ended := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	see := func(id, conversation string, at time.Time) {
		t.Helper()
		if err := s.SeeTurn(id, conversation, at); err != nil {
			t.Fatal(err)
		}
	}
	want := func(conversation string, at time.Time) {
		t.Helper()
		all, err := s.SeenTurns()
		if err != nil {
			t.Fatal(err)
		}
		got, ok := all["a"]
		if len(all) != 1 || !ok || got.ConversationID != conversation || !got.TurnEndedAt.Equal(at) {
			t.Fatalf("seen %+v, want %s at %s", all, conversation, at)
		}
	}
	see("a", "c1", ended)
	want("c1", ended)
	see("a", "c1", ended.Add(-time.Minute)) // a late request never moves it back
	want("c1", ended)
	see("a", "c1", ended.Add(time.Minute))
	want("c1", ended.Add(time.Minute))
	see("a", "c2", ended.Add(-time.Hour)) // another conversation replaces
	want("c2", ended.Add(-time.Hour))

	see("nobody", "c", ended) // a session that is gone: nothing, and no error
	want("c2", ended.Add(-time.Hour))

	if _, err := s.db.Exec(`DELETE FROM sessions WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	all, err := s.SeenTurns()
	if err != nil || len(all) != 0 {
		t.Fatalf("after its session was deleted: %+v, %v", all, err)
	}
}

func TestMarkUnread(t *testing.T) {
	s, _ := newStore(t)
	row := session("a")
	row.ConversationID = "c1"
	running(t, s, row)
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	want := func(unread bool, ended time.Time) {
		t.Helper()
		all, err := s.SeenTurns()
		if err != nil || all["a"].Unread != unread || !all["a"].TurnEndedAt.Equal(ended) || all["a"].ConversationID != "c1" {
			t.Fatalf("%+v, %v; want unread %t at %s", all, err, unread, ended)
		}
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.MarkUnread("a", "c1", at)) // nothing was seen before
	want(true, at)
	check(s.SeeTurn("a", "c1", at.Add(-time.Second))) // an older look does not clear it
	want(true, at)
	check(s.SeeTurn("a", "c1", at))
	want(false, at)
	check(s.MarkUnread("a", "c1", at.Add(-time.Minute))) // the time never goes back
	want(true, at)
	check(s.MarkUnread("a", "c1", at.Add(time.Minute)))
	want(true, at.Add(time.Minute))
	for _, err := range []error{s.MarkUnread("a", "c2", at), s.MarkUnread("nobody", "c1", at)} {
		if !errors.Is(err, ErrStateChanged) {
			t.Fatal(err)
		}
	}
}
