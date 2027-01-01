package store

import (
	"errors"
	"maps"
	"strings"
	"sync"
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
	if _, err := s.ChangePreference("alert.plan", func(old string) (string, error) { return old, nil }); err == nil {
		t.Error("changed")
	}
}

func TestAPreferenceIsChangedInOneStep(t *testing.T) {
	s, _ := newStore(t)
	add := func(letter string) func(string) (string, error) {
		return func(old string) (string, error) { return old + letter, nil }
	}
	if got, err := s.ChangePreference("keys.mac", add("a")); err != nil || got != "a" {
		t.Fatalf("%q %v", got, err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := s.ChangePreference("keys.mac", add("b")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	refused := errors.New("refused")
	if _, err := s.ChangePreference("keys.mac", func(string) (string, error) { return "lost", refused }); !errors.Is(err, refused) {
		t.Errorf("%v", err)
	}
	if got, err := s.Preferences("keys."); err != nil || got["keys.mac"] != "a"+strings.Repeat("b", 20) {
		t.Errorf("%v %v", got, err)
	}
}
