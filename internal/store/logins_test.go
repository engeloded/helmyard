package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestALoginLastsFromItsLastUse(t *testing.T) {
	s, clock := newStore(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	used := func() (at string) {
		t.Helper()
		check(s.db.QueryRow(`SELECT last_used_at FROM logins WHERE id='a'`).Scan(&at))
		return at
	}
	check(s.AddLogin("a", "hash-a"))
	if err := s.AddLogin("b", "hash-a"); err == nil {
		t.Error("one hash for two logins")
	}
	first := used()
	clock.advance(LoginUseEvery - time.Second)
	id, err := s.UseLogin("hash-a")
	if check(err); id != "a" || used() != first {
		t.Errorf("%q, written within the hour: %v", id, used() != first)
	}
	clock.advance(time.Second)
	if _, err = s.UseLogin("hash-a"); err != nil || used() == first {
		t.Errorf("not written after an hour: %v", err)
	}
	clock.advance(LoginLifetime - time.Second)
	if _, err = s.UseLogin("hash-a"); err != nil {
		t.Errorf("ended early: %v", err)
	}
	clock.advance(LoginLifetime)
	_, err = s.UseLogin("hash-a")
	wantErr(t, err, ErrNotFound)
	_, err = s.UseLogin("nobody's")
	wantErr(t, err, ErrNotFound)

	// The next login removes the ones that are over.
	check(s.AddLogin("c", "hash-c"))
	if there, err := s.HasLogin("a"); err != nil || there {
		t.Errorf("an old login stayed: %v", err)
	}
}

func TestLoginsOutliveARestartAndEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		if err := s.AddLogin(id, "hash-"+id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if id, err := s.UseLogin("hash-a"); err != nil || id != "a" {
		t.Fatalf("%q %v", id, err)
	}
	// What a login subscribed to ends with it.
	if _, err := s.db.Exec(`INSERT INTO push_subscriptions(id,login_id,endpoint,p256dh,auth,created_at) VALUES('p','a','https://push.example/1','k','s','')`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLogin("a"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM push_subscriptions`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d subscriptions of a login that ended: %v", left, err)
	}
	if n, err := s.DeleteLogins(); err != nil || n != 2 {
		t.Errorf("%d %v", n, err)
	}
	if there, err := s.HasLogin("b"); err != nil || there {
		t.Errorf("still there: %v", err)
	}
}
