package store

import (
	"maps"
	"testing"
)

func TestPreferences(t *testing.T) {
	s, _ := newStore(t)
	for _, one := range [][2]string{{"alert.plan", "off"}, {"alert.plan", "on"}, {"alert.message", "off"}, {"github", "on"}, {"alertXplan", "off"}} {
		if err := s.SetPreference(one[0], one[1]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Preferences("alert.")
	if err != nil || !maps.Equal(got, map[string]string{"alert.plan": "on", "alert.message": "off"}) {
		t.Fatalf("%v %v", got, err)
	}
	// The prefix is plain text: % and _ match only themselves.
	for _, prefix := range []string{"alert%", "alert_", "%"} {
		if got, err := s.Preferences(prefix); err != nil || len(got) != 0 {
			t.Errorf("%q: %v %v", prefix, got, err)
		}
	}
	if err := s.SetPreference("a%_b", "on"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Preferences("a%_"); err != nil || len(got) != 1 {
		t.Errorf("%v %v", got, err)
	}
}

func TestPreferencesOfAClosedLedger(t *testing.T) {
	s, _ := newStore(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Preferences("alert."); err == nil {
		t.Error("read")
	}
	if err := s.SetPreference("alert.plan", "off"); err == nil {
		t.Error("written")
	}
}
