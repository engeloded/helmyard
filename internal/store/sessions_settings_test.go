package store

import (
	"testing"
	"time"
)

func TestSettingsOfARun(t *testing.T) {
	s, _ := newStore(t)
	_, run := running(t, s, session("a"))
	at, err := s.SettingsNoted("a", run.ID)
	if err != nil || !at.IsZero() {
		t.Fatalf("before: %v, %v", at, err)
	}
	want := Settings{Model: "m", Effort: "low", PermissionMode: PermissionPlan}
	first := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	for _, seen := range []time.Time{first, first.Add(time.Hour)} {
		if row, err := s.NoteSettings("a", run.ID, Noted{Settings: want, At: seen}); err != nil || row.Settings() != want {
			t.Fatalf("%+v, %v", row, err)
		}
		if at, err := s.SettingsNoted("a", run.ID); err != nil || !at.Equal(seen) {
			t.Errorf("noted at %v, want %v, %v", at, seen, err)
		}
	}
	if at, err := s.ModelChosen("a", run.ID); err != nil || !at.IsZero() {
		t.Errorf("no model was chosen: %v, %v", at, err)
	}
	for _, chosen := range []time.Time{first, {}} { // no time leaves the one before
		if _, err := s.NoteSettings("a", run.ID, Noted{Settings: want, At: first.Add(time.Hour), ModelAt: chosen}); err != nil {
			t.Fatal(err)
		}
		if at, err := s.ModelChosen("a", run.ID); err != nil || !at.Equal(first) {
			t.Errorf("chosen at %v, %v", at, err)
		}
	}
	want.Model = ""
	if row, err := s.SetSettings("a", want); err != nil || row.Settings() != want {
		t.Errorf("%+v, %v", row, err)
	}
	if at, err := s.SettingsNoted("a", run.ID); err != nil || !at.Equal(first.Add(time.Hour)) {
		t.Errorf("set for the next run: %v, %v", at, err)
	}
	_, err = s.NoteSettings("a", "older", Noted{Settings: Settings{Model: "x", PermissionMode: PermissionYolo}, At: first})
	wantErr(t, err, ErrRunChanged)
	if row, err := s.GetSession("a"); err != nil || row.Settings() != want {
		t.Errorf("an older run counts: %+v, %v", row, err)
	}
	if _, err := s.NoteSettings("a", "", Noted{Settings: want, At: first}); err == nil {
		t.Error("noted for no run")
	}
	_, err = s.SetSettings("nobody", want)
	wantErr(t, err, ErrNotFound)
}
