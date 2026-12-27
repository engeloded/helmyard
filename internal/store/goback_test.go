package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoBackUndoesTheUpgradeOfANewerProgram(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	add := func(id int) {
		t.Helper()
		if _, err := s.db.Exec(`INSERT INTO bell_events VALUES(?,'{}')`, id); err != nil {
			t.Fatal(err)
		}
	}
	add(1)
	if _, err := GoBack(path, time.Now()); !errors.Is(err, ErrInUse) {
		t.Errorf("while a daemon runs: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// What this program knows stays.
	if changed, err := GoBack(path, time.Now()); changed || err != nil {
		t.Errorf("%v %v", changed, err)
	}

	known := migrations
	defer func() { migrations = known }()
	began := time.Now()
	migrations = append(append([]string{}, known...), `CREATE TABLE of_the_next (x INTEGER)`)
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	add(2)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	migrations = known
	if _, err := Open(path); err == nil {
		t.Fatal("this program opened a newer database")
	}
	if changed, err := GoBack(path, time.Now()); changed || err == nil || !strings.Contains(err.Error(), "no copy") {
		t.Errorf("a copy from before that update: %v %v", changed, err)
	}
	// Left by a process that was killed: it must not be applied to the older database.
	if err := os.WriteFile(path+"-shm", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := GoBack(path, began); !changed || err != nil {
		t.Fatalf("%v %v", changed, err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var ids string
	if err := s.db.QueryRow(`SELECT group_concat(id) FROM bell_events`).Scan(&ids); err != nil || ids != "1" {
		t.Errorf("%q %v", ids, err)
	}
	if kept, _ := filepath.Glob(path + BackupMark + "*"); len(kept) != 2 {
		t.Errorf("not both databases are kept: %q", kept)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
}
