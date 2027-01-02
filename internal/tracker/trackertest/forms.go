package trackertest

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// distinct reports two that a user cannot tell apart, or a change cannot.
func distinct(t *testing.T, what string, words []string) {
	t.Helper()
	if got := sorted(words); len(slices.Compact(got)) != len(words) {
		t.Errorf("%s has one twice: %q", what, words)
	}
}

// offered are the values of the options, which a change gives, and so differ.
func offered(t *testing.T, fields []tracker.Field) {
	t.Helper()
	for _, f := range fields {
		var values []string
		for _, o := range f.Options {
			values = append(values, o.Value)
		}
		distinct(t, "the options of "+f.ID, values)
	}
}

func shownOn(t *testing.T, one tracker.Ticket) {
	t.Helper()
	distinct(t, "the labels of "+one.Key, one.Labels)
	distinct(t, "the people of "+one.Key, one.People)
	for id, values := range one.Extra {
		distinct(t, id+" of "+one.Key, values)
	}
}

func (s *suite) sameNames(t *testing.T) {
	offered(t, s.board.Fields)
	for _, one := range s.listed(t, tracker.Query{}) {
		shownOn(t, one)
	}
	d := s.detail(t, s.Keys.Plain)
	shownOn(t, d.Ticket)
	offered(t, d.Own)
	for _, move := range d.Moves {
		offered(t, move.Asks)
	}
	twins := s.Twins
	if twins == nil {
		return
	}
	d = s.detail(t, twins.Key)
	var words []string
	for shown, exact := range d.Names[twins.Field] {
		if exact == twins.Exact[0] {
			words = append(words, shown)
		}
	}
	if len(words) != 1 {
		t.Fatalf("no word stands for %q: %+v", twins.Exact[0], d.Names[twins.Field])
	}
	o := s.do(t, tracker.Change{Key: twins.Key, Field: twins.Field, Remove: d.Names[twins.Field][words[0]]})[0]
	if got := entries(s.Has(t, twins.Key, twins.Field)); !o.Done || slices.Contains(got, twins.Exact[0]) || !slices.Contains(got, twins.Exact[1]) {
		t.Errorf("removing one of two that read the same: %+v, now %q", o, got)
	}
}

// kinds are the types that a new ticket can have, "" where there is no choice.
func (s *suite) kinds() []string {
	f, ok := s.board.Field(tracker.FieldType)
	if !ok || !f.New {
		return []string{""}
	}
	if f.Options == nil {
		return f.Values
	}
	var out []string
	for _, o := range f.Options {
		out = append(out, o.Value)
	}
	return out
}

func (s *suite) formOf(t *testing.T, kind string) tracker.Form {
	t.Helper()
	form, err := s.guard.Form(context.Background(), s.Board, kind)
	if err != nil {
		t.Fatalf("Form(%q): %v", kind, err)
	}
	var ids []string
	for _, f := range form.Fields {
		if f.ID == "" || f.Name == "" || f.Kind == "" || f.Values == nil {
			t.Errorf("a field of the form of %q is not whole: %+v", kind, f)
		}
		ids = append(ids, f.ID)
	}
	distinct(t, "the form of "+kind, ids)
	offered(t, form.Fields)
	if form.Problem == "" && !slices.Contains(ids, tracker.FieldTitle) {
		t.Errorf("the form of %q has no title", kind)
	}
	return form
}

// filled is a new ticket of the type with what the World gives one.
func (s *suite) filled(kind string, form tracker.Form) map[string][]string {
	out := map[string][]string{tracker.FieldTitle: {newTitle}}
	for _, f := range form.Fields {
		if values, ok := s.New[f.ID]; ok {
			out[f.ID] = values
		}
	}
	if kind != "" {
		out[tracker.FieldType] = []string{kind}
	}
	return out
}

func (s *suite) form(t *testing.T) {
	ctx := context.Background()
	forms := map[string]tracker.Form{}
	everywhere := map[string]bool{}
	for _, kind := range s.kinds() {
		forms[kind] = s.formOf(t, kind)
		for _, f := range forms[kind].Fields {
			everywhere[f.ID] = true
		}
	}
	writes := s.written()
	refused := func(what string, fields map[string][]string) {
		t.Helper()
		if _, err := s.guard.Create(ctx, s.Board, tracker.New{Fields: fields}); !refusal(err) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for kind, form := range forms {
		if form.Problem != "" || len(form.Blocked) > 0 {
			refused("a ticket of the type "+kind, s.filled(kind, form))
			continue
		}
		for id := range everywhere {
			if id != tracker.FieldType && !slices.ContainsFunc(form.Fields, func(f tracker.Field) bool { return f.ID == id }) {
				fields := s.filled(kind, form)
				fields[id] = []string{"x"}
				refused("a ticket of the type "+kind+" with "+id, fields)
			}
		}
	}
	if s.written() != writes {
		t.Error("something was written")
	}
	if s.Lose == nil {
		return
	}
	kind := ""
	if of := s.New[tracker.FieldType]; len(of) > 0 {
		kind = of[0]
	}
	form := s.formOf(t, kind)
	fields := s.filled(kind, form)
	if fields[s.Lose.Field] == nil {
		t.Fatalf("the World gives no value to %s", s.Lose.Field)
	}
	s.Lose.Do()
	made, err := s.guard.Create(ctx, s.Board, tracker.New{Fields: fields})
	if err != nil || !slices.Equal(made.Lost, []string{s.Lose.Field}) {
		t.Errorf("a ticket that lost %s: %q, %v", s.Lose.Field, made.Lost, err)
	}
}

// movedAtOnce makes a ticket that the source moves elsewhere before it is read back. It is made, and
// the key that it has now is not the board's to show.
func (s *suite) movedAtOnce(t *testing.T) {
	fields := map[string][]string{tracker.FieldTitle: {newTitle}}
	maps.Copy(fields, s.New)
	s.Away()
	made, err := s.guard.Create(context.Background(), s.Board, tracker.New{Fields: fields})
	if err != nil || !made.Unread || made.Ticket.Key != "" || made.Ticket.URL != "" {
		t.Errorf("a ticket that is not on the board: %q %q, unread %v, %v", made.Ticket.Key, made.Ticket.URL, made.Unread, err)
	}
}
