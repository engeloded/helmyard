package trackertest

// The cases of what a source says of itself: its types, filters and sorts.

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

func ranged(f tracker.Filter) bool { return f.Kind == tracker.Date || f.Kind == tracker.Number }

// refusedShapes adds the queries that ask for what the lists do not declare.
func (s *suite) refusedShapes(l *tracker.Lists, queries map[string]tracker.Query) {
	values := map[string][]string{"nothing": {"x"}}
	queries["leaving out of another filter"] = tracker.Query{Not: values}
	queries["the ends of another filter"] = tracker.Query{Between: map[string]tracker.Range{"nothing": {From: "1"}}}
	if l.Raw == "" {
		queries["a search of its own"] = tracker.Query{Raw: "x"}
	} else {
		queries["a search of two lines"] = tracker.Query{Raw: "x\ny"}
	}
	if !slices.ContainsFunc(s.board.Types, func(t tracker.Type) bool { return t.Hidden }) {
		queries["hidden ones"] = tracker.Query{Hidden: true}
	}
	if len(l.Sorts) == 0 || !l.Sorts[0].Flip {
		queries["the first sort turned"] = tracker.Query{Flip: true}
	}
	for _, by := range l.Sorts {
		if !by.Flip {
			queries[by.ID+" turned"] = tracker.Query{Sort: by.ID, Flip: true}
		}
	}
	for _, f := range l.Filters {
		refusedEnds(f, queries)
	}
}

func refusedEnds(f tracker.Filter, queries map[string]tracker.Query) {
	ends := func(name string, r tracker.Range) {
		queries[name+" of "+f.ID] = tracker.Query{Between: map[string]tracker.Range{f.ID: r}}
	}
	if !f.None {
		queries["none of "+f.ID] = tracker.Query{Where: map[string][]string{f.ID: {""}}}
		queries["any of "+f.ID] = tracker.Query{Not: map[string][]string{f.ID: {""}}}
	}
	if !ranged(f) {
		ends("ends", tracker.Range{From: "1"})
		return
	}
	low, high := "2", "10"
	if f.Kind == tracker.Date {
		low, high = "2030-02-01", "2030-10-01"
	}
	ends("no end", tracker.Range{})
	ends("a wrong end", tracker.Range{From: "soon"})
	ends("ends out of order", tracker.Range{From: high, To: low})
}

func (s *suite) open(t *testing.T) []tracker.Ticket {
	t.Helper()
	return s.walk(t, tracker.Query{}, tracker.MaxPage)
}

// types holds each ticket to a type of the board, and its level to that type's.
func (s *suite) types(t *testing.T) {
	typed := map[string]tracker.Type{}
	for _, one := range s.board.Types {
		id := cmp.Or(one.ID, one.Name)
		if _, twice := typed[id]; twice || one.Name == "" {
			t.Errorf("a type that is twice or has no name: %+v", one)
		}
		typed[id] = one
	}
	if f, ok := s.board.Field(tracker.FieldType); ok {
		for _, o := range f.Options {
			if _, ok := typed[o.Value]; !ok {
				t.Errorf("a new ticket can be of %q, which is no type", o.Value)
			}
		}
	}
	for _, one := range s.open(t) {
		kind, ok := typed[s.given(one, tracker.FieldType, one.Type)]
		// A source can have tickets of no type, and can go by what a ticket holds for its level.
		level := ok && one.Level == kind.Level || !ok && one.Type == "" && one.Level == 0 || one.Level == 1 && s.holds(t, one)
		if !ok && one.Type != "" || !level || one.IsEpic != (one.Level >= 1) {
			t.Errorf("%s is a %q of level %d, epic %v: %+v", one.Key, one.Type, one.Level, one.IsEpic, kind)
		}
	}
}

// holds says whether other tickets are in this one.
func (s *suite) holds(t *testing.T, one tracker.Ticket) bool {
	t.Helper()
	return one.Parts != nil && one.Parts.Total > 0 || slices.ContainsFunc(s.open(t), func(o tracker.Ticket) bool { return o.Parent == one.Key })
}

func (s *suite) hidden(t *testing.T) {
	if s.Hidden == "" {
		t.Fatal("the World needs Hidden")
	}
	all := s.walk(t, tracker.Query{Hidden: true}, tracker.MaxPage)
	i := slices.IndexFunc(all, func(one tracker.Ticket) bool { return one.Key == s.Hidden })
	if i < 0 || all[i].Parent == "" {
		t.Fatalf("asked for, %s is not there in another one: %q", s.Hidden, keysOf(all))
	}
	if got := keysOf(s.open(t)); slices.Contains(got, s.Hidden) {
		t.Errorf("%s is listed without being asked for", s.Hidden)
	}
	if got := keys(s.detail(t, all[i].Parent).Members); !slices.Contains(got, s.Hidden) {
		t.Errorf("what holds %s shows %q", s.Hidden, got)
	}
	if s.board.Lists != nil {
		if got := keysOf(s.walk(t, tracker.Query{Only: []string{s.Hidden}}, tracker.MaxPage)); !slices.Equal(got, []string{s.Hidden}) {
			t.Errorf("asked for by its key alone, %s gives %q", s.Hidden, got)
		}
	}
	if !s.board.Can.Search {
		return
	}
	if got := keysOf(s.walk(t, tracker.Query{Text: s.Hidden}, tracker.MaxPage)); !slices.Contains(got, s.Hidden) {
		t.Errorf("the key of %s does not find it: %q", s.Hidden, got)
	}
	s.keyFiltered(t, all[i])
}

// keyFiltered looks for the key of a hidden ticket with a filter that leaves it out: a key lifts
// only what hides it.
func (s *suite) keyFiltered(t *testing.T, one tracker.Ticket) {
	t.Helper()
	if s.board.Lists == nil {
		return
	}
	for _, f := range s.board.Lists.Filters {
		if values, _ := s.values(one, f.ID); len(values) > 0 {
			q := tracker.Query{Text: one.Key, Not: map[string][]string{f.ID: values[:1]}}
			if got := keysOf(s.walk(t, q, tracker.MaxPage)); slices.Contains(got, one.Key) {
				t.Errorf("the key of %s gets past %s: %q", one.Key, f.ID, got)
			}
			return
		}
	}
	t.Errorf("%s has no value of any filter", one.Key)
}

// direct holds the filter "parent" to what it says of how far down it finds, with a ticket in a
// ticket in another one.
func (s *suite) direct(t *testing.T) {
	all := s.open(t)
	i := slices.IndexFunc(s.board.Lists.Filters, func(f tracker.Filter) bool { return f.ID == tracker.FieldParent })
	f, parents := s.board.Lists.Filters[i], map[string]string{}
	for _, one := range all {
		parents[one.Key] = one.Parent
	}
	for _, one := range all {
		child, top := one.Parent, parents[one.Parent]
		if top == "" {
			continue
		}
		got := keysOf(s.walk(t, tracker.Query{Where: map[string][]string{f.ID: {top}}}, 2))
		if !slices.Contains(got, child) || slices.Contains(got, one.Key) == f.Direct {
			t.Errorf("in %s, direct %v, are %q: %s is in %s, which is in it", top, f.Direct, got, one.Key, child)
		}
		return
	}
	t.Fatal("the World needs a ticket in a ticket in another one")
}

// not leaves out one value of each filter, and then those without one: the others stay.
func (s *suite) not(t *testing.T) {
	all := s.open(t)
	for _, f := range s.board.Lists.Filters {
		out := []string{s.Filtered[f.ID]}
		for _, one := range all {
			if values, _ := s.values(one, f.ID); out[0] == "" && len(values) > 0 {
				out[0] = values[0]
			}
		}
		if f.None {
			out = append(out, "")
		}
		for _, v := range out {
			s.without(t, f, v, all)
		}
	}
}

func (s *suite) without(t *testing.T, f tracker.Filter, value string, all []tracker.Ticket) {
	t.Helper()
	got := keysOf(s.walk(t, tracker.Query{Not: map[string][]string{f.ID: {value}}}, 2))
	where := keysOf(s.walk(t, tracker.Query{Where: map[string][]string{f.ID: {value}}}, 2))
	var want []string
	for _, one := range all {
		if !slices.Contains(where, one.Key) {
			want = append(want, one.Key)
		}
	}
	if !slices.Equal(sorted(got), sorted(want)) {
		t.Errorf("without %q of %s there are %q, want %q", value, f.ID, got, want)
	}
}

// between asks for the values that the tickets show, with each end alone and with both.
func (s *suite) between(t *testing.T) {
	all := s.open(t)
	for _, f := range s.board.Lists.Filters {
		if !ranged(f) {
			continue
		}
		if !shows(all, f.ID) {
			s.betweenUnshown(t, f)
			continue
		}
		var values []string
		for _, one := range all {
			has, _ := s.values(one, f.ID)
			values = append(values, has...)
		}
		order := func(a, b string) int {
			if f.Kind == tracker.Date {
				return strings.Compare(a, b)
			}
			x, _ := new(big.Rat).SetString(a)
			y, _ := new(big.Rat).SetString(b)
			return x.Cmp(y)
		}
		slices.SortFunc(values, order)
		values = slices.Compact(values)
		if len(values) < 2 {
			t.Errorf("the World needs two values of %s", f.ID)
			continue
		}
		low, high := values[0], values[len(values)-1]
		for _, r := range []tracker.Range{{From: low, To: low}, {From: high}, {To: low}, {From: low, To: high}} {
			var want []string
			for _, one := range all {
				has, _ := s.values(one, f.ID)
				if slices.ContainsFunc(has, func(v string) bool {
					return (r.From == "" || order(v, r.From) >= 0) && (r.To == "" || order(v, r.To) <= 0)
				}) {
					want = append(want, one.Key)
				}
			}
			got := keysOf(s.walk(t, tracker.Query{Between: map[string]tracker.Range{f.ID: r}}, 2))
			if !slices.Equal(sorted(got), sorted(want)) {
				t.Errorf("%s between %+v gives %q, want %q", f.ID, r, got, want)
			}
		}
	}
}

// betweenUnshown tries the ends of a field that no ticket shows, by the value in Filtered.
func (s *suite) betweenUnshown(t *testing.T, f tracker.Filter) {
	t.Helper()
	value := s.Filtered[f.ID]
	want := keysOf(s.walk(t, tracker.Query{Where: map[string][]string{f.ID: {value}}}, 2))
	got := keysOf(s.walk(t, tracker.Query{Between: map[string]tracker.Range{f.ID: {From: value, To: value}}}, 2))
	if value == "" || len(want) == 0 || !slices.Equal(sorted(got), sorted(want)) {
		t.Errorf("%s between %q and itself gives %q, and that value %q", f.ID, value, got, want)
	}
}

func (s *suite) moreFilters(t *testing.T) {
	ctx := context.Background()
	named := func(text string) []tracker.Filter {
		found, err := s.guard.FindFilters(ctx, s.Board, text)
		if err != nil {
			t.Fatalf("FindFilters(%q): %v", text, err)
		}
		return found
	}
	i := slices.IndexFunc(named(""), func(f tracker.Filter) bool { return f.ID == s.Found })
	if i < 0 || s.Filtered[s.Found] == "" {
		t.Fatalf("the World needs Found, with a value in Filtered, among %+v", named(""))
	}
	f := named("")[i]
	if slices.ContainsFunc(s.board.Lists.Filters, func(o tracker.Filter) bool { return o.ID == f.ID }) {
		t.Errorf("%s is declared too", f.ID)
	}
	if !s.offered(f) {
		t.Errorf("%s has no values to offer", f.ID)
	}
	for what, text := range map[string]string{"its name": f.Name, "its id": f.ID} {
		if found := named(text); !slices.ContainsFunc(found, func(o tracker.Filter) bool { return o.ID == f.ID }) {
			t.Errorf("by %s it is not found: %+v", what, found)
		}
	}
	all := keysOf(s.open(t))
	got := keysOf(s.walk(t, tracker.Query{Where: map[string][]string{f.ID: {s.Filtered[f.ID]}}}, 2))
	rest := keysOf(s.walk(t, tracker.Query{Not: map[string][]string{f.ID: {s.Filtered[f.ID]}}}, 2))
	if len(got) == 0 || !slices.Equal(sorted(append(got, rest...)), sorted(all)) {
		t.Errorf("%s gives %q, and without it %q, of %q", f.ID, got, rest, all)
	}
}

// flip turns each sort that allows it: the same tickets, in another order that holds over pages.
func (s *suite) flip(t *testing.T) {
	for _, by := range s.board.Lists.Sorts {
		if !by.Flip {
			continue
		}
		q := tracker.Query{Sort: by.ID, Flip: true}
		plain := keysOf(s.walk(t, tracker.Query{Sort: by.ID}, tracker.MaxPage))
		turned := keysOf(s.walk(t, q, tracker.MaxPage))
		if !slices.Equal(sorted(turned), sorted(plain)) || slices.Equal(turned, plain) {
			t.Errorf("%s turned gives %q, and else %q", by.ID, turned, plain)
		}
		if small := keysOf(s.walk(t, q, 2)); !slices.Equal(small, turned) {
			t.Errorf("%s turned: small pages give %q, large ones %q", by.ID, small, turned)
		}
	}
}

// rawFiltered joins an "or" of the source's language with filters, which hold for both of its sides.
func (s *suite) rawFiltered(t *testing.T) {
	t.Helper()
	found := func(q tracker.Query) []string { return sorted(keysOf(s.walk(t, q, 2))) }
	either, where := found(tracker.Query{Raw: s.Raw.Either}), found(tracker.Query{Where: s.Raw.Where})
	var want []string
	for _, key := range either {
		if slices.Contains(where, key) {
			want = append(want, key)
		}
	}
	if len(want) == 0 || len(want) == len(either) {
		t.Fatalf("Raw.Where has to leave some of %q, and it leaves %q", either, want)
	}
	if got := found(tracker.Query{Raw: s.Raw.Either, Where: s.Raw.Where}); !slices.Equal(got, want) {
		t.Errorf("%q with %v gives %q, want %q", s.Raw.Either, s.Raw.Where, got, want)
	}
}

// raw holds the source's own language inside the board's borders.
func (s *suite) raw(t *testing.T) {
	if s.Raw == nil || s.Raw.Either == "" || len(s.Raw.Where) == 0 || len(s.Raw.Widening) == 0 {
		t.Fatal("the World needs Raw, with Either, Where and Widening")
	}
	s.rawFiltered(t)
	all := keysOf(s.open(t))
	got := keysOf(s.walk(t, tracker.Query{Raw: s.Raw.Text}, 2))
	if !slices.Equal(sorted(got), sorted(s.Raw.Want)) {
		t.Errorf("%q gives %q, want %q", s.Raw.Text, got, s.Raw.Want)
	}
	page, err := s.guard.List(context.Background(), s.Board, tracker.Query{Raw: s.Raw.Text, Limit: 2})
	if err != nil || page.Total != nil {
		t.Errorf("such a list has no total: %v, %v", page.Total, err)
	}
	for _, text := range s.Raw.Widening {
		l, err := s.guard.List(context.Background(), s.Board, tracker.Query{Raw: text, Limit: tracker.MaxPage})
		if err != nil && !refusal(err) || slices.ContainsFunc(l.Items, func(one tracker.Ticket) bool { return !slices.Contains(all, one.Key) }) {
			t.Errorf("%q gets out of the board: %q, %v", text, keysOf(l.Items), err)
		}
	}
}
