package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestAFullLedgerIsTold(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// SQLite takes a limit of pages for a full disk.
	s.db.SetMaxOpenConns(1)
	if _, err := s.db.Exec(`PRAGMA max_page_count = 1`); err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`CREATE TABLE filler AS SELECT zeroblob(1000000) AS x`)
	if !IsFull(fmt.Errorf("wrapped: %w", err)) {
		t.Errorf("%v", err)
	}
	if IsFull(nil) || IsFull(errors.New("another")) {
		t.Error("another error is taken for a full disk")
	}
}
