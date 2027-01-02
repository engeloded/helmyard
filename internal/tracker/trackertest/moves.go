package trackertest

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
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
	if i < 0 || d.Moves[i].Move == "" || len(d.Moves[i].Asks) == 0 {
		t.Fatalf("there is no move to %s that asks: %+v", a.To, d.Moves)
	}
	c := tracker.Change{
		Key: s.Keys.Plain, Field: tracker.FieldStatus, From: s.value(d, tracker.FieldStatus), To: s.option(tracker.FieldStatus, a.To),
		Move: d.Moves[i].Move, With: map[string]tracker.Given{},
	}
	fields := d.Moves[i].Asks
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

// moved is what the source has in the fields of a move, and the status.
func (s *suite) moved(t *testing.T) map[string]string {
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
	d, c := s.asked(t)
	a := s.Asking
	if a.Lookup != "" {
		offers, err := s.guard.Find(context.Background(), s.Board, a.Lookup, "", tracker.At{Key: d.Key, Move: c.Move})
		if err != nil || len(offers) == 0 {
			t.Errorf("looking %s up for the move: %+v, %v", a.Lookup, offers, err)
		}
	}
	// Somebody else set one of the fields since the user saw it: nothing is written.
	s.Set(t, s.Keys.Plain, a.Field, a.Other)
	before, writes := s.moved(t), s.written()
	o := s.do(t, c)[0]
	if o.Done || o.Conflict == nil || o.Conflict.Field != a.Field {
		t.Errorf("another's value was not noticed: %+v", o)
	}
	if got := s.moved(t); !equal(got, before) || s.written() != writes {
		t.Errorf("a move with a conflict wrote: %v, before %v", got, before)
	}
	// Somebody else moved it there meanwhile: the values are not in, so it is not done.
	d, c = s.asked(t)
	s.Set(t, s.Keys.Plain, tracker.FieldStatus, c.To)
	if o := s.do(t, c)[0]; o.Done {
		t.Errorf("it counts as done without its values: %+v", o)
	}
	s.Set(t, s.Keys.Plain, tracker.FieldStatus, s.value(d, tracker.FieldStatus))
	_, c = s.asked(t)
	untouched := s.Has(t, s.Keys.Plain, a.Untouched)
	if untouched == "" {
		t.Fatalf("%s has no value, so nobody sees whether it is kept", a.Untouched)
	}
	o = s.do(t, c)[0]
	if !o.Done || s.Has(t, s.Keys.Plain, tracker.FieldStatus) != c.To {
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

// beyond tries what a move does not take: each is refused and writes nothing.
func (s *suite) beyond(t *testing.T) {
	d, good := s.asked(t)
	a := s.Asking
	fields := d.Moves[slices.IndexFunc(d.Moves, func(m tracker.Status) bool { return m.Name == a.To })].Asks
	nothing := func(what string, change func(c *tracker.Change)) {
		t.Helper()
		c := good
		c.With = maps.Clone(good.With)
		change(&c)
		before, writes := s.untouched(t), s.written()
		out, err := s.guard.Change(context.Background(), s.Board, []tracker.Change{c}, nil)
		if err == nil && (len(out) != 1 || out[0].Done) || s.written() != writes || !maps.Equal(s.untouched(t), before) {
			t.Errorf("%s: %+v, %v", what, out, err)
		}
	}
	nothing("a move that there is not", func(c *tracker.Change) { c.Move = "nothing of the kind" })
	nothing("a field that the move does not ask for", func(c *tracker.Change) {
		c.With[tracker.FieldTitle] = tracker.Given{From: s.value(d, tracker.FieldTitle), To: []string{"Written by a move"}}
	})
	required := 0
	for _, f := range fields {
		given := func(to ...string) func(c *tracker.Change) {
			return func(c *tracker.Change) {
				c.With[f.ID] = tracker.Given{From: f.Seen, To: append([]string{}, to...)}
			}
		}
		if f.Options != nil && !f.Free {
			nothing("an unknown option of "+f.ID, given("nothing of the kind"))
		}
		if bad := map[tracker.Kind]string{tracker.Date: "2030-13-01", tracker.Number: "1 or 2"}[f.Kind]; bad != "" {
			nothing(f.ID+" of another kind", given(bad))
		}
		if !f.Kind.Many() && len(f.Options) > 1 {
			nothing("two values of "+f.ID, given(f.Options[0].Value, f.Options[1].Value))
		}
		if f.Required {
			required++
			nothing("a move without "+f.ID, func(c *tracker.Change) { delete(c.With, f.ID) })
			nothing("a move that clears "+f.ID, given())
		}
		if !f.Find {
			offers, err := s.guard.Find(context.Background(), s.Board, f.ID, "", tracker.At{Key: d.Key, Move: good.Move})
			if err == nil && len(offers) > 0 {
				t.Errorf("%s is not looked up, and gives %+v", f.ID, offers)
			}
		}
	}
	if required == 0 || a.Withdraw == nil {
		t.Fatal("the World needs a move with a required field, and Asking.Withdraw")
	}
	// What was asked when the ticket was read does not count, only what is asked now.
	a.Withdraw(t)
	nothing("a move that was withdrawn meanwhile", func(*tracker.Change) {})
}

// untouched is what no refused move changes.
func (s *suite) untouched(t *testing.T) map[string]string {
	t.Helper()
	out := s.moved(t)
	out[tracker.FieldTitle] = s.Has(t, s.Keys.Plain, tracker.FieldTitle)
	return out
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
		s := s.able(t, f.ID)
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
		o.Back = sent(t, *o.Back)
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

// sent is a change as the daemon takes it from a page, which got it as JSON.
func sent(t *testing.T, c tracker.Change) *tracker.Change {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var in tracker.ChangeIn
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	out, err := in.Whole()
	if err != nil {
		t.Fatalf("%s is not taken back: %v", raw, err)
	}
	return &out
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
