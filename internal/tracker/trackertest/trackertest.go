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

	"github.com/engeloded/sessionbay/internal/tracker"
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
	// Extras are what the cases of lists, moves with values and forms need.
	Extras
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
	runMore(t, world)
}

// tried are the abilities that have a case here. A new one needs one.
var tried = []string{"Create", "Comment", "Comments", "History", "Closed", "Search", "Bulk", "Merge", "Split", "Order", "Own", "Ask"}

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

func isList(f tracker.Field) bool { return f.Kind.Many() }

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
