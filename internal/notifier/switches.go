package notifier

import (
	"errors"
	"slices"
	"sync"

	"github.com/engeloded/sessionbay/internal/marker"
)

// Undelivered is only the name of a switch, for a message between sessions that did not arrive.
// Its bell asks marker.Message, as it always did.
const Undelivered marker.Kind = "undelivered"

// ErrNoSwitch is of a kind that has none.
var ErrNoSwitch = errors.New("notifier: there is no switch of that kind")

// preference is what the name of a switch starts with in the ledger.
const preference = "alert."

// kinds are those with a switch, in the order in which they are listed.
var kinds = []marker.Kind{marker.Question, marker.Dialog, marker.Plan, marker.Message, Limited, PullFailed, PullReady, PullReview, Undelivered}

// Preferences keeps what the user chose; the ledger does.
type Preferences interface {
	Preferences(prefix string) (map[string]string, error)
	SetPreference(name, value string) error
}

// Switch is whether one kind of alert is wanted.
type Switch struct {
	Kind marker.Kind `json:"kind"`
	On   bool        `json:"on"`
}

// Switches are the kinds of alert that the user wants, all of them unless turned off. It is safe
// for concurrent use, and a nil one wants everything.
type Switches struct {
	kept Preferences
	// writing keeps the ledger and the memory in step. mu guards off alone, since Wants is asked
	// under the Notifier's lock, which must not wait for a disk.
	writing sync.Mutex
	mu      sync.RWMutex
	off     map[marker.Kind]bool
	// dropped is told of a kind that was turned off. The Notifier sets it before anything runs.
	dropped func(marker.Kind)
}

// NewSwitches reads what was chosen. What it does not know can be of a newer version and is ignored.
func NewSwitches(p Preferences) (*Switches, error) {
	chosen, err := p.Preferences(preference)
	if err != nil {
		return nil, err
	}
	s := &Switches{kept: p, off: map[marker.Kind]bool{}}
	for _, kind := range kinds {
		s.off[kind] = chosen[preference+string(kind)] == "off"
	}
	return s, nil
}

// List is every switch.
func (s *Switches) List() []Switch {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Switch, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, Switch{Kind: kind, On: !s.off[kind]})
	}
	return out
}

// Set turns one kind on or off, in force at once.
func (s *Switches) Set(kind marker.Kind, on bool) error {
	if !slices.Contains(kinds, kind) {
		return ErrNoSwitch
	}
	value := "off"
	if on {
		value = "on"
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	if err := s.kept.SetPreference(preference+string(kind), value); err != nil {
		return err
	}
	s.mu.Lock()
	s.off[kind] = !on
	s.mu.Unlock()
	// Not under mu: it takes the Notifier's lock, under which Wants is asked.
	if !on && s.dropped != nil {
		s.dropped(kind)
	}
	return nil
}

// Wants reports whether an alert that asks this is wanted. A kind that this version does not know
// counts as a dialog, and a message of no session is one that did not arrive.
func (s *Switches) Wants(asks marker.Kind, sessionID string) bool {
	if s == nil {
		return true
	}
	kind := switchOf(asks, sessionID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	return !s.off[kind]
}

// switchOf is the kind whose switch an alert obeys.
func switchOf(asks marker.Kind, sessionID string) marker.Kind {
	switch {
	case asks == marker.Message && sessionID == "":
		return Undelivered
	case !slices.Contains(kinds, asks):
		return marker.Dialog
	}
	return asks
}
