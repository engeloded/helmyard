package trackertest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// able is the suite with, as Plain, the ticket that can change the field: a board can change what one
// ticket cannot, such as the members of one that holds none.
func (s *suite) able(t *testing.T, field string) *suite {
	t.Helper()
	keys := []string{s.Keys.Plain, s.Holder}
	for _, key := range keys {
		if key != "" && slices.Contains(s.detail(t, key).Editable, field) {
			other := *s
			other.Keys.Plain = key
			return &other
		}
	}
	t.Fatalf("%s is editable on none of %q", field, keys)
	return nil
}

func (s *suite) change(t *testing.T) {
	s.each(t, func(t *testing.T, f tracker.Field, sample Sample) {
		s := s.able(t, f.ID)
		before := s.detail(t, s.Keys.Plain)
		if isList(f) {
			s.changeEntries(t, f, sample)
		} else {
			s.changeValue(t, f, sample, before)
		}
	})
}

func (s *suite) changeValue(t *testing.T, f tracker.Field, sample Sample, before tracker.Detail) {
	t.Helper()
	c := tracker.Change{Key: s.Keys.Plain, Field: f.ID, From: s.value(before, f.ID), To: sample.To}
	if o := s.do(t, c)[0]; !o.Done || o.Key != s.Keys.Plain {
		t.Fatalf("the change: %+v", o)
	}
	if got := s.Has(t, s.Keys.Plain, f.ID); got != sample.To {
		t.Errorf("the source has %q", got)
	}
	after := s.detail(t, s.Keys.Plain)
	if got := s.value(after, f.ID); got != sample.To {
		t.Errorf("read back as %q", got)
	}
	if f.Required || f.Kind == tracker.Text || slices.Contains([]string{tracker.FieldTitle, tracker.FieldStatus, tracker.FieldType, tracker.FieldPriority}, f.ID) {
		return
	}
	if o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: f.ID, From: s.value(after, f.ID)})[0]; !o.Done || s.Has(t, s.Keys.Plain, f.ID) != "" {
		t.Errorf("taking it away: %+v", o)
	}
}

func (s *suite) changeEntries(t *testing.T, f tracker.Field, sample Sample) {
	t.Helper()
	has := func() []string {
		return strings.FieldsFunc(s.Has(t, s.Keys.Plain, f.ID), func(r rune) bool { return r == ',' })
	}
	old := has()
	before, _ := s.named(t, f.ID)
	if o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: f.ID, Add: sample.Add})[0]; !o.Done || !slices.Contains(has(), sample.Add) {
		t.Fatalf("adding: %+v, now %q", o, has())
	}
	if refs, ok := s.named(t, f.ID); ok && !slices.Contains(keys(refs), sample.Add) {
		t.Errorf("read back as %+v", refs)
	}
	for _, value := range old {
		if !slices.Contains(has(), value) {
			t.Errorf("%q was lost by adding another", value)
		}
	}
	remove := sample.Add
	if refs, ok := s.named(t, f.ID); ok {
		remove = cmp.Or(entryOf(before, refs), remove)
	}
	if o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: f.ID, Remove: remove})[0]; !o.Done || !slices.Equal(has(), old) {
		t.Errorf("removing: %+v, now %q, before %q", o, has(), old)
	}
}

// entryOf is what removes the relation that is in refs and was not before: a source can give it an
// id of its own only with it. "" where what added it removes it.
func entryOf(before, refs []tracker.Ref) string {
	for _, r := range refs {
		if !slices.Contains(before, r) {
			return r.Entry
		}
	}
	return ""
}

func (s *suite) conflict(t *testing.T) {
	s.each(t, func(t *testing.T, f tracker.Field, sample Sample) {
		if isList(f) || sample.By == "" {
			return
		}
		s := s.able(t, f.ID)
		before := s.detail(t, s.Keys.Plain)
		s.Set(t, s.Keys.Plain, f.ID, sample.By)
		c := tracker.Change{Key: s.Keys.Plain, Field: f.ID, From: s.value(before, f.ID), To: sample.To}
		o := s.do(t, c)[0]
		if o.Done || o.Conflict == nil {
			t.Fatalf("another's change was not noticed: %+v", o)
		}
		if o.Conflict.Now != s.label(f.ID, sample.By) || o.Conflict.To != sample.To || o.Conflict.Field != f.ID || o.Conflict.Seen == "" {
			t.Errorf("the conflict is %+v", o.Conflict)
		}
		if got := s.Has(t, s.Keys.Plain, f.ID); got != sample.By {
			t.Errorf("another's %q was replaced by %q", sample.By, got)
		}
	})
	title, ok := s.Samples[tracker.FieldTitle]
	if f, _ := s.board.Field(tracker.FieldTitle); !ok || !f.Change {
		return
	}
	// Another field that somebody else changed is no conflict.
	before := s.detail(t, s.Keys.Waiting)
	s.Set(t, s.Keys.Waiting, tracker.FieldText, "Another text")
	if o := s.do(t, tracker.Change{Key: s.Keys.Waiting, Field: tracker.FieldTitle, From: s.value(before, tracker.FieldTitle), To: title.To})[0]; !o.Done {
		t.Errorf("another field was taken for a conflict: %+v", o)
	}
	if got := s.Has(t, s.Keys.Waiting, tracker.FieldText); !strings.Contains(got, "Another text") {
		t.Errorf("another's text is now %q", got)
	}
}

func (s *suite) bulk(t *testing.T) {
	if s.board.Can.Bulk == "" {
		return
	}
	add := func(key string) tracker.Change {
		return tracker.Change{Key: key, Field: tracker.FieldLabels, Add: s.Samples[tracker.FieldLabels].Add}
	}
	out := s.do(t, add(s.Keys.Plain), add(s.Keys.Missing), add(s.Keys.Waiting))
	want := s.board.Can.Bulk == tracker.Each
	for i, key := range []string{s.Keys.Plain, s.Keys.Missing, s.Keys.Waiting} {
		if out[i].Key != key || out[i].Done != (want && i != 1) || !out[i].Done && out[i].Error == "" {
			t.Errorf("outcome %d is %+v", i, out[i])
		}
	}
	for _, key := range []string{s.Keys.Plain, s.Keys.Waiting} {
		if has := slices.Contains(strings.Split(s.Has(t, key, tracker.FieldLabels), ","), s.Samples[tracker.FieldLabels].Add); has != want {
			t.Errorf("%s has the label: %v, want %v", key, has, want)
		}
	}
	for _, o := range s.do(t, add(s.Keys.Epic), add(s.Keys.Nasty)) {
		if !o.Done {
			t.Errorf("two good ones: %+v", o)
		}
	}
	many := make([]tracker.Change, tracker.MaxChanges+1)
	for i := range many {
		many[i] = add(s.Keys.Plain + strings.Repeat("0", i))
	}
	for name, changes := range map[string][]tracker.Change{"too many": many, "none": nil, "one twice": {add(s.Keys.Plain), add(s.Keys.Plain)}} {
		if _, err := s.guard.Change(context.Background(), s.Board, changes, nil); reason(err) != tracker.Invalid {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func (s *suite) moves(t *testing.T) {
	d := s.detail(t, s.Keys.Plain)
	f, _ := s.board.Field(tracker.FieldStatus)
	if !f.Change {
		if len(d.Moves) > 0 {
			t.Errorf("moves without a way to make them: %+v", d.Moves)
		}
		return
	}
	if len(d.Moves) == 0 {
		t.Fatal("the plain ticket can go nowhere")
	}
	if can := s.listed(t, tracker.Query{})[s.Keys.Plain].CanGo; can != nil {
		for _, move := range d.Moves {
			if !slices.Contains(can, move.Name) || len(can) != len(d.Moves) {
				t.Errorf("the list says that it can go to %q, and the ticket %+v", can, d.Moves)
			}
		}
	}
	for _, move := range d.Moves {
		if move.Name == d.Status || move.State == "" {
			t.Errorf("a move to %+v from %s", move, d.Status)
		}
	}
	from := s.value(d, tracker.FieldStatus)
	o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldStatus, From: from, To: "No such status"})[0]
	if o.Done || o.Error == "" || s.Has(t, s.Keys.Plain, tracker.FieldStatus) != from {
		t.Errorf("a status that there is not: %+v", o)
	}
	for _, move := range d.Moves {
		if !move.State.Closed() {
			continue
		}
		to := s.option(tracker.FieldStatus, move.Name)
		if o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldStatus, From: from, To: to})[0]; !o.Done {
			t.Fatalf("closing it: %+v", o)
		}
		if got := s.detail(t, s.Keys.Plain); got.Status != move.Name || got.State != move.State {
			t.Errorf("it is %s now, want %+v", got.Status, move)
		}
		if _, still := s.listed(t, tracker.Query{})[s.Keys.Plain]; still {
			t.Error("the list still has it as open right after the change")
		}
		return
	}
	t.Error("the plain ticket cannot be closed")
}

const newTitle = `"Quotes", $HOME and 'more'`

func (s *suite) create(t *testing.T) {
	fields := map[string][]string{tracker.FieldTitle: {newTitle}, tracker.FieldText: {"One\n\n- `two`\n"}}
	for id, values := range s.New {
		fields[id] = values
	}
	if !s.board.Can.Create {
		if _, err := s.guard.Create(context.Background(), s.Board, tracker.New{Fields: fields}); reason(err) != tracker.Unsupported {
			t.Errorf("a board that takes no ticket: %v", err)
		}
		return
	}
	made, err := s.guard.Create(context.Background(), s.Board, tracker.New{Fields: fields})
	if err != nil || made.Ticket.Key == "" || made.Ticket.Title != newTitle || len(made.Lost) > 0 {
		t.Fatalf("Create = %+v, %v", made, err)
	}
	d := s.detail(t, made.Ticket.Key)
	if d.Title != newTitle || !strings.Contains(d.Text, "One") || !strings.Contains(d.Text, "two") {
		t.Errorf("the new ticket is %+v", d)
	}
	for id, values := range s.New {
		if f, _ := s.board.Field(id); !isList(f) && s.value(d, id) != values[0] {
			t.Errorf("%s is %q, want %q", id, s.value(d, id), values[0])
		}
	}
	if _, ok := s.listed(t, tracker.Query{})[made.Ticket.Key]; !ok && s.Writes == nil {
		t.Error("the list does not have the new ticket")
	}
	for name, fields := range map[string]map[string][]string{
		"no title": {tracker.FieldTitle: {"  "}}, "an unknown field": {tracker.FieldTitle: {"x"}, "nothing": {"x"}}, "a line break": {tracker.FieldTitle: {"a\nb"}},
	} {
		if _, err := s.guard.Create(context.Background(), s.Board, tracker.New{Fields: fields}); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func (s *suite) comment(t *testing.T) {
	ctx := context.Background()
	if can := s.detail(t, s.Keys.Plain).CanComment; can != s.board.Can.Comment {
		t.Errorf("the board says %v to comments, and the plain ticket %v", s.board.Can.Comment, can)
	}
	err := s.guard.Comment(ctx, s.Board, s.Keys.Plain, "First line\nsecond *line*")
	if !s.board.Can.Comment {
		if reason(err) != tracker.Unsupported {
			t.Errorf("a board without comments: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("Comment: %v", err)
	}
	d := s.detail(t, s.Keys.Plain)
	if len(d.Comments) == 0 {
		t.Fatal("the comment is not there")
	}
	last := d.Comments[len(d.Comments)-1]
	if last.ID == "" || last.Author == "" || last.At == "" || !strings.Contains(last.Text, "First line") || !strings.Contains(last.Text, "second") {
		t.Errorf("the comment is %+v", last)
	}
	if s.Drop != nil {
		s.Drop()
		if err := s.guard.Comment(ctx, s.Board, s.Keys.Plain, "Nobody reads this"); err == nil || !tracker.As(err).Unsure {
			t.Errorf("a comment that the source dropped: %v", err)
		}
	}
	if err := s.guard.Comment(ctx, s.Board, s.Keys.Plain, " \n"); reason(err) != tracker.Invalid {
		t.Errorf("an empty comment: %v", err)
	}
	if err := s.guard.Comment(ctx, s.Board, s.Keys.Missing, "x"); reason(err) != tracker.NotFound {
		t.Errorf("a comment on nothing: %v", err)
	}
}
