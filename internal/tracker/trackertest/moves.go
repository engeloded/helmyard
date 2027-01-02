package trackertest

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// asked is the move of the World, with what is to be given.
func (s *suite) asked(t *testing.T) (tracker.Detail, tracker.Change) {
	t.Helper()
	a := s.Asking
	if a == nil {
		t.Fatal("the board takes values with a move: the World needs Asking")
	}
	d := s.detail(t, s.Keys.Plain)
	i := slices.IndexFunc(d.Moves, func(m tracker.Status) bool { return m.Name == a.To })
	if i < 0 || d.Moves[i].Move == "" || d.Moves[i].Asks == nil {
		t.Fatalf("there is no move to %s that asks: %+v", a.To, d.Moves)
	}
	c := tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldStatus, From: d.Status, To: a.To, Move: d.Moves[i].Move, With: map[string]tracker.Given{}}
	fields := *d.Moves[i].Asks
	for id, to := range a.With {
		j := slices.IndexFunc(fields, func(f tracker.Field) bool { return f.ID == id })
		if j < 0 {
			t.Fatalf("the move does not ask for %s", id)
		}
		c.With[id] = tracker.Given{From: fields[j].Seen, To: to}
	}
	if !slices.ContainsFunc(fields, func(f tracker.Field) bool { return f.ID == a.Untouched && !f.Required }) {
		t.Fatalf("the move does not offer %s", a.Untouched)
	}
	return d, c
}

// values are what the source has in the fields of a move, and the status.
func (s *suite) values(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for id := range s.Asking.With {
		out[id] = s.Has(t, s.Keys.Plain, id)
	}
	for _, id := range []string{tracker.FieldStatus, s.Asking.Untouched} {
		out[id] = s.Has(t, s.Keys.Plain, id)
	}
	return out
}

func (s *suite) moveWithValues(t *testing.T) {
	_, c := s.asked(t)
	a := s.Asking
	// Somebody else set one of the fields since the user saw it: nothing is written.
	s.Set(t, s.Keys.Plain, a.Field, a.Other)
	before, writes := s.values(t), s.written()
	o := s.do(t, c)[0]
	if o.Done || o.Conflict == nil || o.Conflict.Field != a.Field {
		t.Errorf("another's value was not noticed: %+v", o)
	}
	if got := s.values(t); !equal(got, before) || s.written() != writes {
		t.Errorf("a move with a conflict wrote: %v, before %v", got, before)
	}
	// Somebody else moved it there meanwhile: the values are not in, so it is not done.
	d, c := s.asked(t)
	s.Set(t, s.Keys.Plain, tracker.FieldStatus, a.To)
	if o := s.do(t, c)[0]; o.Done {
		t.Errorf("it counts as done without its values: %+v", o)
	}
	s.Set(t, s.Keys.Plain, tracker.FieldStatus, d.Status)
	_, c = s.asked(t)
	untouched := s.Has(t, s.Keys.Plain, a.Untouched)
	if untouched == "" {
		t.Fatalf("%s has no value, so nobody sees whether it is kept", a.Untouched)
	}
	o = s.do(t, c)[0]
	if !o.Done || s.Has(t, s.Keys.Plain, tracker.FieldStatus) != a.To {
		t.Fatalf("the move: %+v", o)
	}
	for id, to := range a.With {
		if got := s.Has(t, s.Keys.Plain, id); got != strings.Join(to, ",") {
			t.Errorf("%s is %q, want %q", id, got, to)
		}
	}
	if got := s.Has(t, s.Keys.Plain, a.Untouched); got != untouched {
		t.Errorf("%s was not touched, and is %q now, not %q", a.Untouched, got, untouched)
	}
	if o.Back != nil {
		t.Errorf("a move with values has no way back: %+v", o.Back)
	}
}

func equal(a, b map[string]string) bool {
	for id, value := range a {
		if b[id] != value {
			return false
		}
	}
	return len(a) == len(b)
}

func (s *suite) moveUnanswered(t *testing.T) {
	_, c := s.asked(t)
	s.Silence()
	before := s.written()
	if o := s.do(t, c)[0]; o.Done || !o.Unsure || o.Error == "" {
		t.Errorf("a move without an answer: %+v", o)
	}
	if n := s.written() - before; s.Writes != nil && n != 1 {
		t.Errorf("it was sent %d times", n)
	}
}

func entries(all string) []string {
	return sorted(strings.FieldsFunc(all, func(r rune) bool { return r == ',' }))
}

func (s *suite) back(t *testing.T) {
	s.each(t, func(t *testing.T, f tracker.Field, sample Sample) {
		d := s.detail(t, s.Keys.Plain)
		old := s.Has(t, s.Keys.Plain, f.ID)
		c := tracker.Change{Key: s.Keys.Plain, Field: f.ID, From: s.value(d, f.ID), To: sample.To}
		if isList(f) {
			c = tracker.Change{Key: s.Keys.Plain, Field: f.ID, Add: sample.Add}
		}
		o := s.do(t, c)[0]
		if !o.Done || o.Back == nil {
			return // there is no way back, and nobody works one out
		}
		if o.Back.Key != c.Key || o.Back.Field != c.Field || len(o.Back.With) > 0 {
			t.Fatalf("back is another change: %+v", o.Back)
		}
		// A third value of somebody else is not overwritten by the way back.
		if !isList(f) && sample.By != "" && sample.By != old {
			s.Set(t, s.Keys.Plain, f.ID, sample.By)
			if late := s.do(t, *o.Back)[0]; late.Done || s.Has(t, s.Keys.Plain, f.ID) != sample.By {
				t.Errorf("back replaced another's %q: %+v", sample.By, late)
			}
			s.Set(t, s.Keys.Plain, f.ID, sample.To)
		}
		if back := s.do(t, *o.Back)[0]; !back.Done {
			t.Fatalf("back: %+v", back)
		}
		if got := s.Has(t, s.Keys.Plain, f.ID); got != old && (!isList(f) || !slices.Equal(entries(got), entries(old))) {
			t.Errorf("back gives %q, and it was %q", got, old)
		}
	})
}

func (s *suite) own(t *testing.T) {
	sample := s.Own
	if sample == nil {
		t.Fatal("the board has fields of single tickets: the World needs Own")
	}
	read := func() (tracker.Detail, tracker.Field) {
		t.Helper()
		d := s.detail(t, s.Keys.Plain)
		i := slices.IndexFunc(d.Own, func(f tracker.Field) bool { return f.ID == sample.Field })
		if i < 0 || !strings.HasPrefix(sample.Field, tracker.OwnPrefix) {
			t.Fatalf("the ticket has no field %s: %+v", sample.Field, d.Own)
		}
		return d, d.Own[i]
	}
	_, f := read()
	c := tracker.Change{Key: s.Keys.Plain, Field: sample.Field, From: f.Seen, To: sample.To}
	s.Set(t, s.Keys.Plain, sample.Field, sample.By)
	if o := s.do(t, c)[0]; o.Done || o.Conflict == nil || s.Has(t, s.Keys.Plain, sample.Field) != sample.By {
		t.Errorf("another's value was not noticed: %+v", o)
	}
	_, f = read()
	c.From = f.Seen
	if o := s.do(t, c)[0]; !o.Done || s.Has(t, s.Keys.Plain, sample.Field) != sample.To {
		t.Errorf("the change: %+v", o)
	}
	writes := s.written()
	c.Field, c.From = tracker.OwnPrefix+"nothing", ""
	out, err := s.guard.Change(context.Background(), s.Board, []tracker.Change{c}, nil)
	if err == nil && (len(out) != 1 || out[0].Done) || s.written() != writes {
		t.Errorf("a field that the ticket has not: %+v, %v", out, err)
	}
}
