package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func addLogin(s *Store, id, hash string) error {
	_, err := s.AddLogin(id, "", hash)
	return err
}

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
	check(addLogin(s, "a", "hash-a"))
	if err := addLogin(s, "b", "hash-a"); err == nil {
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
	check(addLogin(s, "c", "hash-c"))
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
		if err := addLogin(s, id, "hash-"+id); err != nil {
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

func TestLoginsHaveNames(t *testing.T) {
	s, clock := newStore(t)
	add := func(id, name string, replaced ...string) []string {
		t.Helper()
		ended, err := s.AddLogin(id, name, "hash-"+id, replaced...)
		if err != nil {
			t.Fatal(err)
		}
		return ended
	}
	names := func() (out string) {
		t.Helper()
		all, err := s.Logins()
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range all {
			out += one.ID + "=" + one.Name + " "
		}
		return out
	}
	begun := s.now()
	add("a", "Phone")
	clock.advance(time.Second)
	if ended := add("b", "", "hash-nobody"); len(ended) != 0 {
		t.Errorf("a cookie that is worth nothing replaced %q", ended)
	}
	if got := names(); got != "b= a=Phone " {
		t.Errorf("%q", got)
	}
	if all, _ := s.Logins(); !all[1].CreatedAt.Equal(begun) || !all[1].LastUsedAt.Equal(begun) {
		t.Errorf("%+v", all[1])
	}
	if err := s.RenameLogin("a", "My phone"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, s.RenameLogin("nobody", "x"), ErrNotFound)
	// The same browser logs in again, and keeps what the user called it.
	if ended := add("c", "Phone", "hash-nobody", "hash-a"); len(ended) != 1 || ended[0] != "a" {
		t.Errorf("%q", ended)
	}
	if ended := add("d", "Laptop", "hash-b"); len(ended) != 1 || ended[0] != "b" {
		t.Errorf("%q", ended)
	}
	if got := names(); got != "d=Laptop c=My phone " {
		t.Errorf("%q", got)
	}
	wantErr(t, s.DeleteLogin("a"), ErrNotFound)

	// One that is over is no device any more, though its row is still there, and is not replaced.
	clock.advance(LoginLifetime)
	if got := names(); got != "" {
		t.Errorf("%q", got)
	}
	wantErr(t, s.RenameLogin("c", "x"), ErrNotFound)
	if ended := add("e", "", "hash-c"); len(ended) != 0 {
		t.Errorf("%q", ended)
	}
}

// Those that were logged in before there were names stay logged in.
func TestLoginsFromBeforeThereWereNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	now := formatTime(time.Now())
	steps := []string{`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`}
	for i, step := range migrations[:10] { // the names came with version 11
		steps = append(steps, step, fmt.Sprintf(`INSERT INTO schema_migrations VALUES(%d,'')`, i+1))
	}
	for _, step := range append(steps, `INSERT INTO logins VALUES('a','hash-a','`+now+`','`+now+`')`) {
		if _, err := old.Exec(step); err != nil {
			t.Fatalf("%.80s: %v", step, err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if id, err := s.UseLogin("hash-a"); err != nil || id != "a" {
		t.Errorf("%q %v", id, err)
	}
	if all, err := s.Logins(); err != nil || len(all) != 1 || all[0].Name != "" {
		t.Errorf("%+v %v", all, err)
	}
}
