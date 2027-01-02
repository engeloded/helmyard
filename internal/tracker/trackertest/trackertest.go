// Package trackertest is what every adapter has to pass. An adapter's test makes a World with a
// few tickets that each source can have. What a board says that it can is tried here, and what it
// says that it cannot has to be refused, so that nobody has to trust a declaration.
package trackertest

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/tracker"
)

// The tickets that a World has on its board. Titles and texts are the same in all.
const (
	PlainTitle = "Fix the login page"
	// NastyTitle has two spaces and a character that is not seen.
	NastyTitle = "Two  spaces and \u26a0\ufe0f a sign"
	NastyShown = "Two spaces and \u26a0 a sign"
	// TurnedTitle has a character that turns the writing direction, in a field of one line too.
	TurnedTitle = "Two  spaces and\u202e a turn"
	PlainText   = "## Steps\n\n1. Open it\n\n<script>alert(1)</script>"
)

// Keys are the World's tickets.
type Keys struct {
	Plain   string // open, PlainTitle, PlainText, the label "web", a member of Epic
	Nasty   string // open, NastyTitle
	Waiting string // open, waits for Plain
	Closed  string // done
	Epic    string // open, holds Plain
	Missing string // of the right form, and no ticket
}

// Sample is a change that the World's source allows for Plain.
type Sample struct {
	To  string // for a single value
	Add string // for a list
	// By is what somebody else sets meanwhile; "" leaves the case of a conflict out, as for lists.
	By string
}

// World is a source with tickets, and a way to them that goes past the adapter.
type World struct {
	Source tracker.Source
	Board  string
	Keys   Keys
	// Samples has one for each field that the board can change.
	Samples map[string]Sample
	// New are the fields of a new ticket beside its title.
	New map[string][]string
	// Set changes a single value behind the adapter's back.
	Set func(t *testing.T, key, field, value string)
	// Has reads the exact value past the adapter; the entries of a list are joined by commas.
	Has func(t *testing.T, key, field string) string
	// Writes counts what was written through the adapter, nil if it cannot be told.
	Writes func() int
	// ReadOnly is the same source where nothing can be written, nil if there is no such setting.
	ReadOnly tracker.Source
	// Drop makes the source take the next write and do nothing, nil if it cannot happen.
	Drop func()
	// Silence makes the source take the next write and give no answer, nil if it cannot happen.
	Silence func()
}

type suite struct {
	World
	guard tracker.Guard
	board tracker.Board
}

// Run runs all cases, each in a new World.
func Run(t *testing.T, world func(t *testing.T) World) {
	t.Helper()
	cases := []struct {
		name string
		run  func(s *suite, t *testing.T)
	}{
		{"boards", (*suite).boards}, {"list", (*suite).list}, {"search", (*suite).search}, {"read", (*suite).read}, {"exact", (*suite).exact},
		{"change", (*suite).change}, {"conflict", (*suite).conflict}, {"bulk", (*suite).bulk}, {"moves", (*suite).moves}, {"create", (*suite).create},
		{"comment", (*suite).comment}, {"history", (*suite).history}, {"refused", (*suite).refused}, {"read only", (*suite).readOnly}, {"lost writes", (*suite).lost},
		{"home", (*suite).home}, {"merge", (*suite).merge}, {"split", (*suite).split}, {"order", (*suite).order},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &suite{World: world(t)}
			s.guard = tracker.Guard{Source: s.Source}
			boards, err := s.guard.Boards(context.Background())
			if err != nil {
				t.Fatalf("Boards: %v", err)
			}
			i := slices.IndexFunc(boards, func(b tracker.Board) bool { return b.ID == s.Board })
			if i < 0 || boards[i].Problem != "" {
				t.Fatalf("there is no usable board %q in %+v", s.Board, boards)
			}
			s.board = boards[i]
			c.run(s, t)
		})
	}
}

// tried are the abilities that have a case here. A new one needs one.
var tried = []string{"Create", "Comment", "Comments", "History", "Closed", "Search", "Bulk", "Merge", "Split", "Order"}

func (s *suite) boards(t *testing.T) {
	about := s.Source.About()
	if about.ID == "" || about.Name == "" {
		t.Errorf("About = %+v", about)
	}
	can := reflect.ValueOf(s.board.Can)
	for i := range can.NumField() {
		if name := can.Type().Field(i).Name; !can.Field(i).IsZero() && !slices.Contains(tried, name) {
			t.Errorf("the board says that it can %s, and no case tries it", name)
		}
	}
	seen := map[string]bool{}
	for _, f := range s.board.Fields {
		if f.ID == "" || f.Name == "" || f.Kind == "" || f.Values == nil || seen[f.ID] {
			t.Errorf("a field that is not whole, or twice: %+v", f)
		}
		seen[f.ID] = true
		if _, ok := s.Samples[f.ID]; f.Change && !ok {
			t.Errorf("%s can be changed, and the World has no sample for it", f.ID)
		}
		if f.Bulk && (!f.Change || s.board.Can.Bulk == "") {
			t.Errorf("%s is offered for many tickets, and the board does not change many", f.ID)
		}
	}
	for _, id := range []string{tracker.FieldTitle, tracker.FieldStatus, tracker.FieldText} {
		if !seen[id] {
			t.Errorf("there is no field %s", id)
		}
	}
}

func (s *suite) listed(t *testing.T, q tracker.Query) map[string]tracker.Ticket {
	t.Helper()
	l, err := s.guard.List(context.Background(), s.Board, q)
	if err != nil || l.Problem != nil {
		t.Fatalf("List(%+v): %v, %+v", q, err, l.Problem)
	}
	if l.FetchedAt == nil {
		t.Error("the list does not say when it was read")
	}
	out := map[string]tracker.Ticket{}
	for _, item := range l.Items {
		if _, twice := out[item.Key]; twice {
			t.Errorf("%s is listed twice", item.Key)
		}
		if item.Labels == nil || item.People == nil || item.BlockedBy == nil || item.State == "" || item.Status == "" {
			t.Errorf("a ticket that is not whole: %+v", item)
		}
		out[item.Key] = item
	}
	return out
}

func (s *suite) list(t *testing.T) {
	opened := s.listed(t, tracker.Query{})
	plain, ok := opened[s.Keys.Plain]
	if !ok || plain.Title != PlainTitle || !slices.Contains(plain.Labels, "web") || plain.State.Closed() || plain.Parent != s.Keys.Epic {
		t.Errorf("the plain ticket is %+v", plain)
	}
	if !opened[s.Keys.Epic].IsEpic {
		t.Errorf("the epic is %+v", opened[s.Keys.Epic])
	}
	if got := opened[s.Keys.Waiting].BlockedBy; !slices.Equal(keys(got), []string{s.Keys.Plain}) || got[0].Title != PlainTitle || got[0].State.Closed() || got[0].Away {
		t.Errorf("the waiting ticket waits for %+v", got)
	}
	if plain.Created == "" || plain.Updated == "" || plain.Created > plain.Updated {
		t.Errorf("the plain ticket was made %q and changed %q", plain.Created, plain.Updated)
	}
	if parts := opened[s.Keys.Epic].Parts; parts != nil && (parts.Total != 1 || parts.Closed != 0) {
		t.Errorf("the epic holds %+v", parts)
	}
	if s.board.Parent == "" {
		t.Error("the board has no word for what holds others")
	}
	if _, ok := opened[s.Keys.Closed]; ok {
		t.Error("a closed ticket is among the open ones")
	}
	if s.board.Can.Closed {
		if closed := s.listed(t, tracker.Query{Closed: true})[s.Keys.Closed]; closed.State != tracker.Done {
			t.Errorf("the closed ticket is %+v", closed)
		}
	}
}

func (s *suite) search(t *testing.T) {
	if !s.board.Can.Search {
		return
	}
	found := s.listed(t, tracker.Query{Text: "login"})
	_, other := found[s.Keys.Waiting]
	if _, ok := found[s.Keys.Plain]; !ok || other {
		t.Errorf("found %v", found)
	}
	for _, text := range []string{`" OR is:closed`, `--help`, `") ORDER BY key`, `nothing has this`} {
		if found := s.listed(t, tracker.Query{Text: text}); len(found) != 0 {
			t.Errorf("%q finds %d tickets: it is not taken as mere words", text, len(found))
		}
	}
}

func keys(refs []tracker.Ref) (out []string) {
	for _, r := range refs {
		out = append(out, r.Key)
	}
	return out
}

func (s *suite) detail(t *testing.T, key string) tracker.Detail {
	t.Helper()
	d, err := s.guard.Read(context.Background(), s.Board, key)
	if err != nil {
		t.Fatalf("Read(%s): %v", key, err)
	}
	if d.Members == nil || d.DependsOn == nil || d.Blocks == nil || d.ReplacedBy == nil || d.Moves == nil || d.Editable == nil || d.Comments == nil {
		t.Errorf("a list of %s is nil", key)
	}
	return d
}

func (s *suite) read(t *testing.T) {
	plain := s.detail(t, s.Keys.Plain)
	for _, part := range []string{"Steps", "Open it", "alert(1)"} {
		if !strings.Contains(plain.Text, part) {
			t.Errorf("the text lacks %q: %q", part, plain.Text)
		}
	}
	if plain.Epic == nil || plain.Epic.Key != s.Keys.Epic || plain.Epic.Title == "" {
		t.Errorf("the epic is %+v", plain.Epic)
	}
	if got := keys(plain.Blocks); !slices.Equal(got, []string{s.Keys.Waiting}) {
		t.Errorf("it blocks %q", got)
	}
	if got := keys(s.detail(t, s.Keys.Waiting).DependsOn); !slices.Equal(got, []string{s.Keys.Plain}) {
		t.Errorf("the other depends on %q", got)
	}
	if got := keys(s.detail(t, s.Keys.Epic).Members); !slices.Contains(got, s.Keys.Plain) {
		t.Errorf("the epic has %q", got)
	}
	for _, id := range plain.Editable {
		if f, ok := s.board.Field(id); !ok || !f.Change {
			t.Errorf("%s is editable on the ticket and not on the board", id)
		}
	}
	for _, key := range []string{s.Keys.Missing, "", "x", "../../etc", s.Keys.Plain + "/x", "--help"} {
		if _, err := s.guard.Read(context.Background(), s.Board, key); reason(err) != tracker.NotFound {
			t.Errorf("Read(%q) = %v, want not found", key, err)
		}
	}
	if _, err := s.guard.Read(context.Background(), "no such board", s.Keys.Plain); reason(err) != tracker.NotFound {
		t.Errorf("another board: %v", err)
	}
}

func reason(err error) tracker.Reason {
	if err == nil {
		return ""
	}
	return tracker.As(err).Reason
}

// seen is what a page sends as From.
func seen(d tracker.Ticket, field, shown string) string {
	if exact, ok := d.Seen[field]; ok {
		return exact
	}
	return shown
}

func (s *suite) value(d tracker.Detail, field string) string {
	switch field {
	case tracker.FieldTitle:
		return seen(d.Ticket, field, d.Title)
	case tracker.FieldStatus:
		return d.Status
	case tracker.FieldType:
		return d.Type
	case tracker.FieldText:
		return d.Text
	case tracker.FieldPriority:
		if d.Priority == nil {
			return ""
		}
		return d.Priority.Name
	case tracker.FieldParent:
		return d.Parent
	}
	return seen(d.Ticket, field, strings.Join(d.Extra[field], ", "))
}

// named are the tickets that a relation of Plain shows, where the field is one.
func (s *suite) named(t *testing.T, field string) ([]tracker.Ref, bool) {
	switch field {
	case tracker.FieldMembers:
		return s.detail(t, s.Keys.Plain).Members, true
	case tracker.FieldDepends:
		return s.detail(t, s.Keys.Plain).DependsOn, true
	}
	return nil, false
}

func (s *suite) do(t *testing.T, changes ...tracker.Change) []tracker.Outcome {
	t.Helper()
	out, err := s.guard.Change(context.Background(), s.Board, changes, nil)
	if err != nil {
		t.Fatalf("Change(%+v): %v", changes, err)
	}
	if len(out) != len(changes) {
		t.Fatalf("%d outcomes for %d changes", len(out), len(changes))
	}
	return out
}

func (s *suite) exact(t *testing.T) {
	d := s.detail(t, s.Keys.Nasty)
	if d.Title != NastyShown {
		t.Errorf("shown as %q", d.Title)
	}
	if d.Seen[tracker.FieldTitle] == "" {
		t.Error("nothing says that the title is not shown as it is")
	}
	if l := s.listed(t, tracker.Query{})[s.Keys.Nasty]; l.Seen[tracker.FieldTitle] != d.Seen[tracker.FieldTitle] {
		t.Error("the list and the ticket differ in what was seen")
	}
	if !slices.Contains(d.Editable, tracker.FieldTitle) {
		return
	}
	// Editing begins with the title as it is, so a word more changes nothing else of it.
	if d.Exact[tracker.FieldTitle] != NastyTitle {
		t.Errorf("editing begins with %q", d.Exact[tracker.FieldTitle])
	}
	if o := s.do(t, tracker.Change{Key: s.Keys.Nasty, Field: tracker.FieldTitle, From: s.value(d, tracker.FieldTitle), To: NastyTitle + "!"})[0]; !o.Done || s.Has(t, s.Keys.Nasty, tracker.FieldTitle) != NastyTitle+"!" {
		t.Errorf("one sign more: %+v", o)
	}
	d = s.detail(t, s.Keys.Nasty)
	// Somebody else's title looks the same, and is another one.
	other := strings.Replace(NastyTitle, "  ", "   ", 1)
	s.Set(t, s.Keys.Nasty, tracker.FieldTitle, other)
	c := tracker.Change{Key: s.Keys.Nasty, Field: tracker.FieldTitle, From: s.value(d, tracker.FieldTitle), To: "Mine"}
	if o := s.do(t, c)[0]; o.Done || o.Conflict == nil {
		t.Fatalf("a title that only looks the same was replaced: %+v", o)
	} else if s.Has(t, s.Keys.Nasty, tracker.FieldTitle) != other {
		t.Fatal("the title was written in spite of the conflict")
	} else {
		c.From = o.Conflict.Seen
	}
	if o := s.do(t, c)[0]; !o.Done || s.Has(t, s.Keys.Nasty, tracker.FieldTitle) != "Mine" {
		t.Errorf("after the user has seen the other title: %+v", o)
	}
	s.Set(t, s.Keys.Nasty, tracker.FieldTitle, TurnedTitle)
	if d := s.detail(t, s.Keys.Nasty); slices.Contains(d.Editable, tracker.FieldTitle) {
		t.Errorf("%q would turn what is typed behind it", d.Exact[tracker.FieldTitle])
	}
}

// each calls run for every field that can be changed, in a fixed order.
func (s *suite) each(t *testing.T, run func(t *testing.T, f tracker.Field, sample Sample)) {
	for _, f := range s.board.Fields {
		if f.Change {
			t.Run(f.ID, func(t *testing.T) { run(t, f, s.Samples[f.ID]) })
		}
	}
}

func isList(f tracker.Field) bool { return f.Kind == tracker.List || f.Kind == tracker.Tickets }

func (s *suite) change(t *testing.T) {
	s.each(t, func(t *testing.T, f tracker.Field, sample Sample) {
		before := s.detail(t, s.Keys.Plain)
		if !slices.Contains(before.Editable, f.ID) {
			t.Fatalf("%s is not editable on the plain ticket: %q", f.ID, before.Editable)
		}
		if !isList(f) {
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
			return
		}
		has := func() []string {
			return strings.FieldsFunc(s.Has(t, s.Keys.Plain, f.ID), func(r rune) bool { return r == ',' })
		}
		old := has()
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
		if o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: f.ID, Remove: sample.Add})[0]; !o.Done || !slices.Equal(has(), old) {
			t.Errorf("removing: %+v, now %q, before %q", o, has(), old)
		}
	})
}

func (s *suite) conflict(t *testing.T) {
	s.each(t, func(t *testing.T, f tracker.Field, sample Sample) {
		if isList(f) || sample.By == "" {
			return
		}
		before := s.detail(t, s.Keys.Plain)
		s.Set(t, s.Keys.Plain, f.ID, sample.By)
		c := tracker.Change{Key: s.Keys.Plain, Field: f.ID, From: s.value(before, f.ID), To: sample.To}
		o := s.do(t, c)[0]
		if o.Done || o.Conflict == nil {
			t.Fatalf("another's change was not noticed: %+v", o)
		}
		if o.Conflict.Now != sample.By || o.Conflict.To != sample.To || o.Conflict.Field != f.ID || o.Conflict.Seen == "" {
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
	o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldStatus, From: d.Status, To: "No such status"})[0]
	if o.Done || o.Error == "" || s.Has(t, s.Keys.Plain, tracker.FieldStatus) != d.Status {
		t.Errorf("a status that there is not: %+v", o)
	}
	for _, move := range d.Moves {
		if !move.State.Closed() {
			continue
		}
		if o := s.do(t, tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldStatus, From: d.Status, To: move.Name})[0]; !o.Done {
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

func (s *suite) history(t *testing.T) {
	ctx := context.Background()
	if !s.board.Can.History {
		if _, err := s.guard.History(ctx, s.Board, s.Keys.Plain); reason(err) != tracker.Unsupported {
			t.Errorf("a board without a history: %v", err)
		}
		return
	}
	s.Set(t, s.Keys.Plain, tracker.FieldTitle, "Another title")
	h, err := s.guard.History(ctx, s.Board, s.Keys.Plain)
	if err != nil || len(h.Events) == 0 {
		t.Fatalf("History = %+v, %v", h, err)
	}
	if e := h.Events[0]; e.What != "Title" || e.From != PlainTitle || e.To != "Another title" || e.At == "" {
		t.Errorf("the newest event is %+v", e)
	}
	if _, err := s.guard.History(ctx, s.Board, s.Keys.Missing); reason(err) != tracker.NotFound {
		t.Errorf("the history of nothing: %v", err)
	}
}

func (s *suite) refused(t *testing.T) {
	changes := map[string]tracker.Change{
		"an unknown field": {Field: "nothing", To: "x"},
		"no field":         {},
	}
	for _, f := range s.board.Fields {
		switch {
		case !f.Change:
			changes[f.ID+", which cannot be changed"] = tracker.Change{Field: f.ID, To: "x"}
		case isList(f):
			changes[f.ID+" as one value"] = tracker.Change{Field: f.ID, To: "x"}
			changes[f.ID+" added and removed"] = tracker.Change{Field: f.ID, Add: "x", Remove: "y"}
		case f.Kind == tracker.Choice && f.ID != tracker.FieldStatus:
			changes[f.ID+" with a value that there is not"] = tracker.Change{Field: f.ID, To: "nothing of the kind"}
		default:
			changes[f.ID+" with a zero byte"] = tracker.Change{Field: f.ID, To: "a\x00b"}
		}
	}
	for name, c := range changes {
		c.Key = s.Keys.Plain
		if _, err := s.guard.Change(context.Background(), s.Board, []tracker.Change{c}, nil); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func (s *suite) readOnly(t *testing.T) {
	if s.ReadOnly == nil {
		return
	}
	guard := tracker.Guard{Source: s.ReadOnly}
	boards, err := guard.Boards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range boards {
		if b.Can.Create || b.Can.Comment || b.Can.Bulk != "" || b.WhyNot == "" {
			t.Errorf("a board that can only be read says %+v, %q", b.Can, b.WhyNot)
		}
		for _, f := range b.Fields {
			if f.Change || f.Bulk {
				t.Errorf("%s offers %s", b.ID, f.ID)
			}
		}
	}
	d, err := guard.Read(context.Background(), s.Board, s.Keys.Plain)
	if err != nil || len(d.Moves) > 0 || len(d.Editable) > 0 || d.CanComment {
		t.Errorf("a ticket that can only be read: %q, %+v, %v", d.Editable, d.Moves, err)
	}
	if _, err := guard.Change(context.Background(), s.Board, []tracker.Change{{Key: s.Keys.Plain, Field: tracker.FieldTitle, From: PlainTitle, To: "x"}}, nil); reason(err) != tracker.Unsupported {
		t.Errorf("a change: %v", err)
	}
	if err := guard.Comment(context.Background(), s.Board, s.Keys.Plain, "x"); reason(err) != tracker.Unsupported {
		t.Errorf("a comment: %v", err)
	}
}

func (s *suite) lost(t *testing.T) {
	c := tracker.Change{Key: s.Keys.Plain, Field: tracker.FieldTitle, From: PlainTitle, To: "Mine"}
	if s.Drop != nil {
		s.Drop()
		if o := s.do(t, c)[0]; o.Done || o.Error == "" {
			t.Errorf("a write that the source dropped: %+v", o)
		}
	}
	if s.Silence != nil {
		s.Silence()
		before := s.Writes()
		if o := s.do(t, c)[0]; o.Done || !o.Unsure || o.Error == "" {
			t.Errorf("a write without an answer: %+v", o)
		}
		if n := s.Writes() - before; n != 1 {
			t.Errorf("it was sent %d times", n)
		}
	}
}

func (s *suite) home(t *testing.T) {
	s.listed(t, tracker.Query{})
	home, ok := s.Source.Home(s.Board, s.Keys.Plain, "")
	if !ok || home.Ticket.Title != PlainTitle || home.Missing || home.Board == "" || home.Epic.Key != s.Keys.Epic {
		t.Errorf("Home = %+v, %v", home, ok)
	}
	if epic, ok := s.Source.Home(s.Board, s.Keys.Epic, ""); !ok || epic.Epic.Key != s.Keys.Epic || epic.Epic.Title == "" {
		t.Errorf("an epic is in the group of its own tickets: %+v, %v", epic, ok)
	}
	if home, ok := s.Source.Home(s.Board, "no key", ""); ok {
		t.Errorf("no key has the home %+v", home)
	}
	if s.Source.Changed().IsZero() {
		t.Error("nothing says when the lists changed")
	}
}
