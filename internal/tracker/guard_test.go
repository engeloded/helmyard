package tracker

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// desk is a source with one board that can do a little, and one that cannot be used.
type desk struct {
	Source
	can   Can
	calls int
}

func (d *desk) Boards(context.Context) ([]Board, error) {
	return []Board{{ID: "a", Can: d.can, WhyNot: "Turn it on.", Fields: []Field{
		{ID: "title", Name: "Title", Kind: Line, Change: true, New: true, Required: true}, {ID: "status", Name: "Status", Kind: Choice, Change: true, Bulk: true},
		{ID: "size", Name: "Size", Kind: Choice, Values: []string{"S", "M"}, Change: true, Bulk: true}, {ID: "labels", Name: "Labels", Kind: List, Change: true, New: true},
		{ID: "text", Name: "Text", Kind: Text, Change: true},
	}}, {ID: "b", Problem: "It is broken."}}, nil
}

func (d *desk) Change(_ context.Context, _ string, changes []Change, _ []string) ([]Outcome, error) {
	d.calls++
	return make([]Outcome, len(changes)), nil
}

func (d *desk) Create(context.Context, string, New) (Made, error) { d.calls++; return Made{}, nil }

func (d *desk) Comment(context.Context, string, string, string) error { d.calls++; return nil }

func TestTheGuardRefusesWhatIsNotOffered(t *testing.T) {
	ctx := context.Background()
	d := &desk{can: Can{Create: true, Comment: true, Bulk: Each}}
	g := Guard{d}
	many := func(n int, field string) (out []Change) {
		for i := range n {
			out = append(out, Change{Key: strings.Repeat("k", i+1), Field: field, To: "S"})
		}
		return out
	}
	for name, c := range map[string]struct {
		board   string
		changes []Change
		want    Reason
	}{
		"fine":                 {"a", []Change{{Key: "k", Field: "title", From: "x", To: "y"}}, ""},
		"as many as can be":    {"a", many(MaxChanges, "size"), ""},
		"one more":             {"a", many(MaxChanges+1, "size"), Invalid},
		"none":                 {"a", nil, Invalid},
		"one ticket twice":     {"a", []Change{{Key: "k", Field: "size", To: "S"}, {Key: "k", Field: "size", To: "M"}}, Invalid},
		"not for many":         {"a", many(2, "title"), Unsupported},
		"no such field":        {"a", many(1, "owner"), Unsupported},
		"no such board":        {"c", many(1, "size"), NotFound},
		"a broken board":       {"b", many(1, "size"), NotSetUp},
		"no such value":        {"a", []Change{{Key: "k", Field: "size", To: "XXL"}}, Invalid},
		"two lines":            {"a", []Change{{Key: "k", Field: "title", To: "a\nb"}}, Invalid},
		"no title":             {"a", []Change{{Key: "k", Field: "title", To: " "}}, Invalid},
		"too long":             {"a", []Change{{Key: "k", Field: "text", To: strings.Repeat("x", MaxText+1)}}, Invalid},
		"text of many lines":   {"a", []Change{{Key: "k", Field: "text", To: "a\nb"}}, ""},
		"a whole list":         {"a", []Change{{Key: "k", Field: "labels", To: "x"}}, Invalid},
		"added and removed":    {"a", []Change{{Key: "k", Field: "labels", Add: "x", Remove: "y"}}, Invalid},
		"an entry for a value": {"a", []Change{{Key: "k", Field: "size", Add: "S"}}, Invalid},
		"an entry":             {"a", []Change{{Key: "k", Field: "labels", Add: "x"}}, ""},
	} {
		d.calls = 0
		_, err := g.Change(ctx, c.board, c.changes, nil)
		if c.want == "" && (err != nil || d.calls != 1) || c.want != "" && (err == nil || As(err).Reason != c.want || d.calls != 0) {
			t.Errorf("%s: %v, %d calls", name, err, d.calls)
		}
	}
	for name, fields := range map[string]map[string][]string{
		"without the title": {"labels": {"x"}}, "with an unknown field": {"title": {"x"}, "size": {"S"}}, "with two titles": {"title": {"x", "y"}},
	} {
		if _, err := g.Create(ctx, "a", New{fields}); err == nil {
			t.Error("made a ticket", name)
		}
	}
	if err := g.Comment(ctx, "a", "k", "\n "); err == nil {
		t.Error("an empty comment was sent")
	}
	d.can, d.calls = Can{}, 0
	_, made := g.Create(ctx, "a", New{map[string][]string{"title": {"x"}}})
	_, listed := g.List(ctx, "a", Query{Text: "x"})
	_, old := g.History(ctx, "a", "k")
	for _, err := range []error{made, listed, old, g.Comment(ctx, "a", "k", "x")} {
		if err == nil || As(err).Reason != Unsupported || As(err).Message != "Turn it on." {
			t.Errorf("%v", err)
		}
	}
	if d.calls != 0 {
		t.Error("the source was asked")
	}
}

func TestDiffers(t *testing.T) {
	long := strings.Repeat("x", 600)
	for name, c := range map[string]struct {
		change       Change
		exact, shown string
		conflict     bool
	}{
		"as it was":                    {Change{From: "a", To: "b"}, "a", "a", false},
		"changed":                      {Change{From: "a", To: "b"}, "c", "c", true},
		"changed to the same":          {Change{From: "a", To: "b"}, "b", "b", false},
		"cut, as it was":               {Change{From: Seen(long+"1", long), To: "b"}, long + "1", long, false},
		"cut, changed in what was cut": {Change{From: Seen(long+"1", long), To: "b"}, long + "2", long, true},
		"cut, sent as it was shown":    {Change{From: long, To: "b"}, long + "1", long, true},
	} {
		got := Differs(c.change, c.exact, c.shown)
		if (got != nil) != c.conflict || got != nil && (got.Now != c.shown || Differs(Change{From: got.Seen, To: "b"}, c.exact, c.shown) != nil) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestOneByOneStops(t *testing.T) {
	changes := []Change{{Key: "a"}, {Key: "b"}, {Key: "c"}}
	run := func(ctx context.Context, second error) []Outcome {
		return OneByOne(ctx, changes, func(_ context.Context, c Change) (*Conflict, error) {
			if c.Key == "b" {
				return nil, second
			}
			return nil, nil
		})
	}
	if got := run(context.Background(), Fail(Invalid, "No.")); !got[0].Done || got[1].Error != "No." || !got[2].Done {
		t.Errorf("one that fails stopped the others: %+v", got)
	}
	if got := run(context.Background(), Fail(Limited, "Too often.")); got[2].Done || !strings.HasPrefix(got[2].Error, "Not tried.") {
		t.Errorf("%+v", got)
	}
	// Close to the end of the time nothing new is begun.
	ctx, cancel := context.WithTimeout(context.Background(), oneChange/2)
	defer cancel()
	for _, one := range run(ctx, nil) {
		if one.Done || !strings.HasPrefix(one.Error, "Not tried.") {
			t.Errorf("%+v", one)
		}
	}
}

func TestTheShelf(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &Shelf{Now: func() time.Time { return now }}
	asked := 0
	var answer error
	gate := make(chan struct{}, 9)
	get := func(fresh bool) Listing {
		t.Helper()
		out, err := s.Get(context.Background(), "a", fresh, func(context.Context) ([]Ticket, bool, error) {
			<-gate
			asked++
			return []Ticket{{Key: string(rune('0' + asked))}}, false, answer
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	settled := func() {
		t.Helper()
		s.mu.Lock()
		reading := s.lists["a"].reading
		s.mu.Unlock()
		if reading != nil {
			<-reading
		}
	}
	gate <- struct{}{}
	if l := get(false); len(l.Items) != 1 || l.Items[0].Key != "1" || l.Loading {
		t.Fatalf("the first: %+v", l)
	}
	if get(false); asked != 1 {
		t.Error("asked again at once")
	}
	now = now.Add(2 * shelfFresh)
	if l := get(false); l.Items[0].Key != "1" || !l.Loading {
		t.Errorf("an old list is given out while a new one is read: %+v", l)
	}
	gate <- struct{}{}
	settled()
	if l := get(false); l.Items[0].Key != "2" {
		t.Errorf("%+v", l)
	}
	// After a change nobody gets the list from before it.
	s.Outdate()
	gate <- struct{}{}
	if l := get(false); l.Items[0].Key != "3" {
		t.Errorf("%+v", l)
	}
	// What fails leaves the old one, and is not tried again at once, also not by the user if the source said so.
	answer = &Error{Reason: Limited, Message: "Too often.", Wait: time.Hour}
	gate <- struct{}{}
	if l := get(true); l.Items[0].Key != "3" || l.Problem == nil || l.Problem.RetryAt == nil {
		t.Errorf("%+v", l)
	}
	if get(true); asked != 4 {
		t.Error("asked although the source said to wait")
	}
	now, answer = now.Add(time.Hour), nil
	gate <- struct{}{}
	if l := get(true); l.Problem != nil || l.Items[0].Key != "5" {
		t.Errorf("%+v", l)
	}
	if found, at, ok := s.Find("5"); !ok || found.Key != "5" || !at.Equal(now) {
		t.Error("not found")
	}
	// Another list that was read later knows the newer title, whichever the map gives first.
	now = now.Add(time.Minute)
	for range 5 {
		_, err := s.Get(context.Background(), "another", true, func(context.Context) ([]Ticket, bool, error) { return []Ticket{{Key: "5", Title: "newer"}}, false, nil })
		if found, _, _ := s.Find("5"); err != nil || found.Title != "newer" {
			t.Errorf("%+v, %v", found, err)
		}
	}
}

func TestExactValues(t *testing.T) {
	for exact, want := range map[string]bool{"Two  spaces \u26a0\ufe0f": true, "": true, "a\nb": false, "a\x00": false, "a\u202eb": false, "a\u2067b": false, "\u05d0\u200f!": true, strings.Repeat("x", MaxTitle+1): false} {
		if Editable(exact) != want {
			t.Errorf("Editable(%q) is not %v", exact, want)
		}
	}
	long := strings.Repeat("x", MaxWord)
	for _, c := range []struct {
		exact, shown []string
		names        map[string]string
		more         bool
	}{
		{nil, []string{}, nil, false}, {[]string{"a", "b"}, []string{"a", "b"}, nil, false},
		{[]string{"a", "\u26a0\ufe0f stop"}, []string{"a", "\u26a0 stop"}, map[string]string{"\u26a0 stop": "\u26a0\ufe0f stop"}, false},
		{[]string{long + "1", long + "2"}, []string{long}, map[string]string{long: long + "1"}, true},
		{[]string{"a", "a\u200b"}, []string{"a"}, nil, true}, {[]string{"\u200b"}, []string{}, nil, true},
	} {
		if shown, names, more := Entries(c.exact); !slices.Equal(shown, c.shown) || !maps.Equal(names, c.names) || more != c.more {
			t.Errorf("Entries(%q) = %q, %q, %v", c.exact, shown, names, more)
		}
	}
	// Two that look the same make one less, and the list is cut all the same.
	many := []string{"\u26a0", "\u26a0\ufe0f"}
	for i := range 50 {
		many = append(many, fmt.Sprint(i))
	}
	if shown, _, more := Entries(many[:51]); len(shown) != 50 || !more {
		t.Errorf("%d, %v", len(shown), more)
	}
	if got := Plain([]string{"a", long + "1", "\u26a0\ufe0f"}); !slices.Equal(got, []string{"a"}) {
		t.Errorf("offered: %q", got)
	}
}
