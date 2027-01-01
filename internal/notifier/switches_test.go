package notifier

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/engeloded/sessionbay/internal/marker"
)

type keptPreferences struct {
	mu     sync.Mutex
	values map[string]string
	broken bool
}

func (p *keptPreferences) Preferences(prefix string) (map[string]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.broken {
		return nil, errors.New("broken")
	}
	out := map[string]string{}
	for name, value := range p.values {
		if strings.HasPrefix(name, prefix) {
			out[name] = value
		}
	}
	return out, nil
}

func (p *keptPreferences) SetPreference(name, value string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.broken {
		return errors.New("broken")
	}
	if p.values == nil {
		p.values = map[string]string{}
	}
	p.values[name] = value
	return nil
}

func switchesOf(t *testing.T, p Preferences) *Switches {
	t.Helper()
	s, err := NewSwitches(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// off are the kinds that are turned off, in the order of the list.
func off(s *Switches) (kinds []marker.Kind) {
	for _, one := range s.List() {
		if !one.On {
			kinds = append(kinds, one.Kind)
		}
	}
	return kinds
}

func TestSwitches(t *testing.T) {
	kept := &keptPreferences{}
	s := switchesOf(t, kept)
	var kinds []marker.Kind
	for _, one := range s.List() {
		kinds = append(kinds, one.Kind)
	}
	want := []marker.Kind{marker.Question, marker.Dialog, marker.Plan, marker.Message, Limited, PullFailed, PullReady, PullReview, Undelivered}
	if !slices.Equal(kinds, want) || len(off(s)) != 0 {
		t.Fatalf("%v %v", kinds, off(s))
	}
	if err := s.Set(marker.Plan, false); err != nil {
		t.Fatal(err)
	}
	if again := switchesOf(t, kept); !slices.Equal(off(again), []marker.Kind{marker.Plan}) || again.Wants(marker.Plan, "c") || !again.Wants(marker.Question, "c") {
		t.Errorf("%v", again.List())
	}
	if err := s.Set(marker.Plan, true); err != nil || !switchesOf(t, kept).Wants(marker.Plan, "c") {
		t.Error("not on again", err)
	}
	if err := s.Set("nothing", false); !errors.Is(err, ErrNoSwitch) {
		t.Error(err)
	}
	if _, there := kept.values["alert.nothing"]; there {
		t.Error("stored")
	}
}

func TestSwitchesAndAnOddLedger(t *testing.T) {
	// Rows of a newer version, and values that say neither, leave everything on.
	s := switchesOf(t, &keptPreferences{values: map[string]string{"alert.newer": "off", "alert.plan": "maybe"}})
	if len(off(s)) != 0 || len(s.List()) != 9 {
		t.Errorf("%v", s.List())
	}
	if _, err := NewSwitches(&keptPreferences{broken: true}); err == nil {
		t.Error("read")
	}
	kept := &keptPreferences{}
	s = switchesOf(t, kept)
	kept.broken = true
	if err := s.Set(marker.Plan, false); err == nil || !s.Wants(marker.Plan, "c") {
		t.Error("changed without the ledger", err)
	}
}

func TestWhatASwitchIsFor(t *testing.T) {
	var none *Switches
	if !none.Wants(marker.Question, "c") || !none.Wants(marker.Message, "") {
		t.Error("nil wants all")
	}
	s := switchesOf(t, &keptPreferences{values: map[string]string{"alert.undelivered": "off", "alert.dialog": "off"}})
	for _, one := range []struct {
		asks    marker.Kind
		session string
		want    bool
	}{
		{marker.Message, "c", true},
		{marker.Message, "", false}, // a message that did not arrive
		{marker.Question, "", true},
		{marker.Dialog, "c", false},
		{"of a newer version", "c", false}, // counts as a dialog
		{Limited, "c", true},
	} {
		if got := s.Wants(one.asks, one.session); got != one.want {
			t.Errorf("%q %q: %v", one.asks, one.session, got)
		}
	}
}

func TestSwitchesInParallel(t *testing.T) {
	s := switchesOf(t, &keptPreferences{})
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			for range 100 {
				if err := s.Set(marker.Plan, i%2 == 0); err != nil {
					t.Error(err)
				}
				s.Wants(marker.Plan, "c")
				s.List()
			}
		})
	}
	all.Wait()
}

// A device that logged in is told whatever the switches say: it is news of who can get in.
func TestNoSwitchSilencesANewDevice(t *testing.T) {
	r := newRig(t)
	switches := switchesOf(t, &keptPreferences{})
	for _, kind := range kinds {
		if err := switches.Set(kind, false); err != nil {
			t.Fatal(err)
		}
	}
	r.cfg.Switches = switches
	r.n = New(r.cfg)
	r.n.Tell(DeviceEvent("l", "Safari on iPhone", false))
	r.n.Wait()
	r.want(1, "a new device")
}
