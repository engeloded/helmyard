package store

import (
	"path/filepath"
	"testing"
)

func TestSessionPullCheckpointSurvivesReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	launch(t, s, session("test"))
	if err := s.AdvanceSessionPull("test", "", "first"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AdvanceSessionPull("test", "", "older read"); err != nil {
		t.Fatal(err)
	}
	state, err := s.SessionPull("test")
	if err != nil || state.URL.Valid || state.Scan != "first" {
		t.Fatalf("after reopening and trying a stale write: %+v, %v", state, err)
	}
	if err := s.SetSessionPull("test", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AdvanceSessionPull("test", "", "after removal"); err != nil {
		t.Fatal(err)
	}
	state, err = s.SessionPull("test")
	if err != nil || !state.URL.Valid || state.URL.String != "" || state.Scan != "" {
		t.Fatalf("after manual removal: %+v, %v", state, err)
	}
}
