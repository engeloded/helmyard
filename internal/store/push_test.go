package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestPushSubscriptions(t *testing.T) {
	now := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	s, err := OpenWithClock(filepath.Join(t.TempDir(), "ledger.db"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	count := func(want int) {
		t.Helper()
		subs, err := s.PushSubscriptions()
		check(err)
		if len(subs) != want {
			t.Fatalf("%d subscriptions, want %d", len(subs), want)
		}
	}
	check(addLogin(s, "a", "hash-a"))
	check(addLogin(s, "b", "hash-b"))
	sub := func(i int) PushSubscription {
		return PushSubscription{Endpoint: fmt.Sprintf("https://push.example/%d", i), P256dh: "p", Auth: "a"}
	}
	for i := range maxPushPerLogin {
		check(s.AddPushSubscription("a", sub(i)))
	}
	if err := s.AddPushSubscription("a", sub(99)); !errors.Is(err, ErrTooManySubscriptions) {
		t.Fatalf("over the limit: %v", err)
	}
	check(s.AddPushSubscription("a", sub(0))) // again, not one more
	count(maxPushPerLogin)

	check(s.RemovePushSubscription("b", sub(0).Endpoint)) // not b's
	count(maxPushPerLogin)
	check(s.RemovePushSubscription("a", sub(0).Endpoint))
	check(s.DropPushSubscription(sub(1).Endpoint))
	count(maxPushPerLogin - 2)

	check(s.AddPushSubscription("b", sub(2))) // the device logged in anew
	check(s.DeleteLogin("a"))
	count(1)
	now = now.Add(LoginLifetime)
	count(0)
}
