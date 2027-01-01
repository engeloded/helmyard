package store

import (
	"testing"
	"time"
)

func TestReports(t *testing.T) {
	s, _ := newStore(t)
	_, run := running(t, s, session("a"))
	_, err := s.LastReport("a")
	wantErr(t, err, ErrNotFound)
	want := Report{RunID: run.ID, Model: "m-1", Usual: "m-1", Mode: "plan"}
	for _, effort := range []string{"", "high"} {
		want.Effort = effort
		if err := s.SetReport("a", want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.LastReport("a"); err != nil || got != want {
			t.Errorf("%+v, %v", got, err)
		}
	}
	wantErr(t, s.SetReport("a", Report{RunID: "older"}), ErrRunChanged)
	wantErr(t, s.SetReport("nobody", want), ErrRunChanged)
	if got, err := s.LastReport("a"); err != nil || got != want {
		t.Errorf("a refused one counts: %+v, %v", got, err)
	}
}

// What an agent is seen to have is noted each time, but moves the session only when it is news.
func TestTheSameSettingsDoNotTouchTheSession(t *testing.T) {
	s, clock := newStore(t)
	row, run := running(t, s, session("a"))
	clock.advance(time.Hour)
	same, err := s.NoteSettings("a", run.ID, Noted{Settings: row.Settings(), At: clock.at})
	if err != nil || !same.UpdatedAt.Equal(row.UpdatedAt) {
		t.Errorf("%v, not %v, %v", same.UpdatedAt, row.UpdatedAt, err)
	}
	if at, err := s.SettingsNoted("a", run.ID); err != nil || at.IsZero() {
		t.Errorf("noted at %v, %v", at, err)
	}
	other := row.Settings()
	other.Effort = "low"
	if got, err := s.NoteSettings("a", run.ID, Noted{Settings: other, At: clock.at}); err != nil || !got.UpdatedAt.After(row.UpdatedAt) || got.Effort != "low" {
		t.Errorf("%+v, %v", got, err)
	}
}
