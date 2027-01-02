package trackertest

import (
	"bytes"
	"context"
	"log"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

func (s *suite) refusedValues(t *testing.T) {
	changes := map[string][]tracker.Change{}
	one := func(name string, c tracker.Change) {
		c.Key = s.Keys.Plain
		changes[name] = []tracker.Change{c}
	}
	for _, f := range s.board.Fields {
		if !f.Change {
			continue
		}
		bad := map[tracker.Kind]string{tracker.Date: "2030-13-01", tracker.Number: "1 or 2"}[f.Kind]
		if bad != "" {
			one(f.ID+" that is none", tracker.Change{Field: f.ID, To: bad})
		}
		if f.Options != nil && !f.Free && f.ID != tracker.FieldStatus {
			if f.Kind.Many() {
				one(f.ID+" outside its options", tracker.Change{Field: f.ID, Add: "nothing of the kind"})
			} else {
				one(f.ID+" outside its options", tracker.Change{Field: f.ID, To: "nothing of the kind"})
			}
		}
		if f.Kind == tracker.People {
			one(f.ID+" as one value", tracker.Change{Field: f.ID, To: "x"})
		}
	}
	move := tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldStatus, From: "x", To: "y", Move: "x"}
	own := tracker.Change{Key: s.Keys.Plain, Field: tracker.OwnPrefix + "nothing", To: "x"}
	other := func(c tracker.Change) []tracker.Change {
		two := c
		two.Key = s.Keys.Waiting
		return []tracker.Change{c, two}
	}
	if !s.board.Can.Ask {
		one("a move by its id", move)
		one("values for a move", tracker.Change{Field: tracker.FieldStatus, From: "x", To: "y", With: map[string]tracker.Given{"x": {To: []string{"y"}}}})
	} else {
		changes["a move for many"] = other(move)
		one("a value that goes nowhere", tracker.Change{Field: tracker.FieldStatus, From: "x", To: "y", Move: "x", With: map[string]tracker.Given{"x": {}}})
	}
	if !s.board.Can.Own {
		one("a field of one ticket", own)
	} else {
		changes["a field of one ticket for many"] = other(own)
	}
	calls, writes := 0, s.written()
	guard := tracker.Guard{Source: heard{s.Source, &calls}}
	for name, c := range changes {
		if _, err := guard.Change(context.Background(), s.Board, c, nil); !refusal(err) || calls != 0 {
			t.Errorf("%s: %v, and the source was asked %d times", name, err, calls)
			calls = 0
		}
	}
	for _, f := range s.board.Fields {
		if f.Find {
			continue
		}
		if _, err := guard.Find(context.Background(), s.Board, f.ID, "x", tracker.At{}); !refusal(err) || calls != 0 {
			t.Errorf("looking up %s: %v, %d", f.ID, err, calls)
			calls = 0
		}
	}
	if s.written() != writes {
		t.Error("something was written")
	}
}

// leftOut reports that a change did nothing: it was refused as a whole, or for its ticket.
func (s *suite) leftOut(t *testing.T, what string, c tracker.Change) {
	t.Helper()
	writes := s.written()
	out, err := s.guard.Change(context.Background(), s.Board, []tracker.Change{c}, nil)
	if err == nil && (len(out) != 1 || out[0].Done) || s.written() != writes {
		t.Errorf("%s: %+v, %v", what, out, err)
	}
}

func (s *suite) borders(t *testing.T) {
	ctx, out := context.Background(), s.Outside
	if _, err := s.guard.Read(ctx, s.Board, out.Key); reason(err) != tracker.NotFound {
		t.Errorf("reading %s: %v", out.Key, err)
	}
	for _, f := range s.board.Fields {
		s.border(t, f)
	}
	if out.Moved == nil {
		return
	}
	gone := out.Moved(t)
	if _, err := s.guard.Read(ctx, s.Board, gone); reason(err) != tracker.NotFound {
		t.Errorf("reading %s, which was moved away: %v", gone, err)
	}
	s.leftOut(t, "a change of a ticket that was moved away", tracker.Change{Key: gone, Field: tracker.FieldTitle, To: "x"})
}

// marker stands in what no error and no log may repeat.
const marker = "zq7marker"

// caught runs run, and gives what was logged meanwhile.
func caught(run func()) string {
	var logged bytes.Buffer
	before := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(before)
	run()
	return logged.String()
}

func (s *suite) silent(t *testing.T) {
	ctx := context.Background()
	var words []string
	note := func(err error) {
		if err != nil {
			words = append(words, err.Error())
		}
	}
	changed := func(c tracker.Change) (o tracker.Outcome) {
		out, err := s.guard.Change(ctx, s.Board, []tracker.Change{c}, nil)
		note(err)
		if len(out) == 1 {
			o = out[0]
			words = append(words, o.Error)
		}
		return o
	}
	logged := caught(func() {
		s.Set(t, s.Keys.Plain, tracker.FieldTitle, "Title "+marker)
		s.Set(t, s.Keys.Plain, tracker.FieldText, "Text "+marker)
		d := s.detail(t, s.Keys.Plain)
		changed(tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldTitle, From: "not what is there", To: "x"})
		changed(tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldStatus, From: s.value(d, tracker.FieldStatus), To: "No such status"})
		changed(tracker.Change{Key: s.Keys.Plain, Field: "nothing", To: "x"})
		_, err := s.guard.Read(ctx, s.Board, s.Keys.Missing)
		note(err)
		note(s.guard.Comment(ctx, s.Board, s.Keys.Missing, "x"))
		_, err = s.guard.Look(ctx, s.Board, tracker.Plan{Merge: &tracker.Merge{Keys: []string{s.Keys.Missing}, Into: s.Keys.Plain}})
		note(err)
		if s.Drop != nil {
			s.Drop()
			if o := changed(tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldTitle, From: s.value(d, tracker.FieldTitle), To: "Mine"}); o.Done {
				t.Errorf("a write that the source dropped: %+v", o)
			}
		}
		if s.Refuse == nil {
			return
		}
		why := "No, because of " + marker
		s.Refuse(why)
		o := changed(tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldTitle, From: s.value(d, tracker.FieldTitle), To: "Mine"})
		if o.Done || o.Fields[tracker.FieldTitle] != why {
			t.Errorf("the reader is not told the reason: %+v", o)
		}
		if s.board.Can.Create {
			s.Refuse(why)
			fields := map[string][]string{tracker.FieldTitle: {"x"}}
			for id, values := range s.New {
				fields[id] = values
			}
			_, err := s.guard.Create(ctx, s.Board, tracker.New{Fields: fields})
			if e := tracker.As(err); err == nil || e.Fields[tracker.FieldTitle] != why {
				t.Errorf("a new ticket that is refused: %v", err)
			}
			note(err)
		}
	})
	for _, said := range append(words, logged) {
		if strings.Contains(said, marker) {
			t.Errorf("an error or the log repeats a ticket's words: %q", said)
		}
	}
}

// border tries to reach the ticket outside by one field.
func (s *suite) border(t *testing.T, f tracker.Field) {
	t.Helper()
	ctx, out := context.Background(), s.Outside
	if f.Find {
		offers, err := s.guard.Find(ctx, s.Board, f.ID, out.Title, tracker.At{Key: s.Keys.Plain})
		if err != nil || slices.ContainsFunc(offers, func(o tracker.Offer) bool { return strings.Contains(o.Value+" "+o.Label, out.Key) }) {
			t.Errorf("looking up %s offers %+v, %v", f.ID, offers, err)
		}
	}
	relation := f.Kind == tracker.Tickets || f.ID == tracker.FieldParent
	if !relation {
		return
	}
	if f.Change {
		c := tracker.Change{Key: s.Keys.Waiting, Field: f.ID, Add: out.Key}
		if !f.Kind.Many() {
			c = tracker.Change{Key: s.Keys.Waiting, Field: f.ID, From: s.Has(t, s.Keys.Waiting, f.ID), To: out.Key}
		}
		s.leftOut(t, "a relation to "+out.Key+" by "+f.ID, c)
	}
	if f.New && s.board.Can.Create {
		writes := s.written()
		fields := map[string][]string{tracker.FieldTitle: {"x"}, f.ID: {out.Key}}
		for id, values := range s.New {
			if id != f.ID {
				fields[id] = values
			}
		}
		if _, err := s.guard.Create(ctx, s.Board, tracker.New{Fields: fields}); err == nil || s.written() != writes {
			t.Errorf("a new ticket with %s %s: %v", f.ID, out.Key, err)
		}
	}
}
