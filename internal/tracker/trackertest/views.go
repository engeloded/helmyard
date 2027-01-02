package trackertest

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// triedLists are the abilities of Lists that have a case here. A new one needs one.
var triedLists = []string{"Own", "Filters", "MoreFilters", "Groups", "Sorts", "Raw", "Tree", "TreeFilters", "Order"}

func (s *suite) declared(t *testing.T) {
	lists := reflect.ValueOf(*s.board.Lists)
	for i := range lists.NumField() {
		if name := lists.Type().Field(i).Name; !lists.Field(i).IsZero() && !slices.Contains(triedLists, name) {
			t.Errorf("the board declares %s, and no case tries it", name)
		}
	}
	for _, by := range s.board.Lists.Groups {
		if !slices.ContainsFunc(s.board.Lists.Filters, func(f tracker.Filter) bool { return f.ID == by }) {
			t.Errorf("the group %s is no filter, so its tickets cannot be listed", by)
		}
	}
	for _, f := range s.board.Lists.Filters {
		if !s.offered(f) {
			t.Errorf("%s has no values to offer", f.ID)
		}
	}
}

// offered says whether the page can tell which values to offer for the filter.
func (s *suite) offered(f tracker.Filter) bool {
	if f.Find || f.Kind != "" && f.Kind != tracker.Choice && f.Kind != tracker.List {
		return true
	}
	switch f.ID {
	case "is", "step", "session", "chain": // the contract says which values there are
		return true
	case "state", tracker.FieldStatus:
		return len(s.board.Statuses) > 0
	case tracker.FieldType:
		if len(s.board.Types) > 0 {
			return true
		}
	}
	field, ok := s.board.Field(f.ID)
	return ok && len(field.Values)+len(field.Options) > 0
}

func (s *suite) every(t *testing.T) {
	all := s.walk(t, tracker.Query{}, tracker.MaxPage)
	for _, f := range s.board.Lists.Filters {
		if f.Every && !s.everyOf(t, f, all) {
			t.Errorf("the World needs a ticket with two values of %s, and one with only one of them", f.ID)
		}
	}
}

// everyOf asks for two values of a ticket at once, and says whether there were two that tell the
// difference.
func (s *suite) everyOf(t *testing.T, f tracker.Filter, all []tracker.Ticket) bool {
	t.Helper()
	with := func(values ...string) (out []string) {
		for _, one := range all {
			has, _ := s.values(one, f.ID)
			if !slices.ContainsFunc(values, func(v string) bool { return !slices.Contains(has, v) }) {
				out = append(out, one.Key)
			}
		}
		return out
	}
	for _, one := range all {
		values, _ := s.values(one, f.ID)
		for _, other := range values[min(1, len(values)):] {
			two := []string{values[0], other}
			both := with(two...)
			if len(both) == len(with(two[0])) && len(both) == len(with(two[1])) {
				continue
			}
			got := s.walk(t, tracker.Query{Where: map[string][]string{f.ID: two}, Every: []string{f.ID}}, 2)
			if !slices.Equal(sorted(keysOf(got)), sorted(both)) {
				t.Errorf("all of %q of %s gives %q, want %q", two, f.ID, keysOf(got), both)
			}
			return true
		}
	}
	return false
}

// me asks for the tickets of the login through each filter that says which value that is. On a
// board that is the user's own, that can be all of them.
func (s *suite) me(t *testing.T) {
	all := keysOf(s.walk(t, tracker.Query{}, tracker.MaxPage))
	if len(s.Mine) == 0 || !s.board.Lists.Own && len(s.Mine) == len(all) {
		t.Fatal("the World needs Mine: some of the open tickets, and not all")
	}
	for _, f := range s.board.Lists.Filters {
		if f.Me == "" {
			continue
		}
		got := keysOf(s.walk(t, tracker.Query{Where: map[string][]string{f.ID: {f.Me}}}, 2))
		if !slices.Equal(sorted(got), sorted(s.Mine)) {
			t.Errorf("%s of the login gives %q, want %q", f.ID, got, s.Mine)
		}
	}
}

// placed follows the pages of a query, with the places of the tickets.
func (s *suite) placed(t *testing.T, q tracker.Query) (out []tracker.Ticket, places map[string]tracker.Place) {
	t.Helper()
	q.Limit, places = 2, map[string]tracker.Place{}
	for range 1000 {
		page, err := s.guard.List(context.Background(), s.Board, q)
		if err != nil || page.Problem != nil {
			t.Fatalf("List(%+v): %v, %+v", q, err, page.Problem)
		}
		for _, one := range page.Items {
			if slices.ContainsFunc(out, func(o tracker.Ticket) bool { return o.Key == one.Key }) {
				t.Fatalf("%s comes twice in %+v", one.Key, q)
			}
			place, ok := page.Places[one.Key]
			if !ok {
				t.Fatalf("%s has no place in %+v", one.Key, q)
			}
			out, places[one.Key] = append(out, one), place
		}
		if page.Next == "" {
			return out, places
		}
		q.After = page.Next
	}
	t.Fatalf("the pages of %+v have no end", q)
	return nil, nil
}

// waiting is how many of the tickets wait for each.
func waiting(all []tracker.Ticket) map[string]int {
	out := map[string]int{}
	for _, one := range all {
		for _, blocker := range one.BlockedBy {
			out[blocker.Key]++
		}
	}
	return out
}

func (s *suite) tree(t *testing.T) {
	all := s.walk(t, tracker.Query{}, tracker.MaxPage)
	waits := waiting(all)
	var reached []string
	var level func(under string) int
	level = func(under string) int {
		rows, places := s.placed(t, tracker.Query{Under: &under})
		for _, one := range rows {
			place := places[one.Key]
			if under != "" && one.Parent != under || slices.Contains(reached, one.Key) || place.Passed || place.Frees != waits[one.Key] {
				t.Errorf("under %q: %s, %+v, held by %q", under, one.Key, place, one.Parent)
				continue
			}
			reached = append(reached, one.Key)
			if below := level(one.Key); place.Holds != (below > 0) {
				t.Errorf("%s says that it holds: %v, and has %d below", one.Key, place.Holds, below)
			}
		}
		return len(rows)
	}
	level("")
	if !slices.Equal(sorted(reached), sorted(keysOf(all))) {
		t.Errorf("the tree has %q, and the list %q", reached, keysOf(all))
	}
	child := slices.IndexFunc(all, func(one tracker.Ticket) bool { return one.Parent != "" })
	if child < 0 {
		t.Fatal("the World needs a ticket in another one")
	}
	if s.board.Lists.TreeFilters && s.board.Can.Search {
		s.sought(t, all[child])
	}
}

// sought looks for one ticket in the tree: what holds it is there only for it.
func (s *suite) sought(t *testing.T, child tracker.Ticket) {
	t.Helper()
	top := ""
	found := keysOf(s.walk(t, tracker.Query{Text: child.Title}, tracker.MaxPage))
	rows, places := s.placed(t, tracker.Query{Under: &top, Text: child.Title})
	if !slices.Contains(keysOf(rows), child.Parent) || places[child.Parent].Passed == slices.Contains(found, child.Parent) {
		t.Errorf("looking for %s, the top has %q with %+v", child.Key, keysOf(rows), places)
	}
	rows, places = s.placed(t, tracker.Query{Under: &child.Parent, Text: child.Title})
	if !slices.Contains(keysOf(rows), child.Key) || places[child.Key].Passed {
		t.Errorf("looking for %s, under %s are %q with %+v", child.Key, child.Parent, keysOf(rows), places)
	}
}

// orderView tries what can start: the groups of "step", whose rows say how many wait for them.
func (s *suite) orderView(t *testing.T) {
	if !slices.Contains(s.board.Lists.Groups, "step") {
		t.Fatal("the order of work is the groups by step")
	}
	groups, err := s.guard.Groups(context.Background(), s.Board, tracker.Query{}, "step")
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	waits := waiting(s.walk(t, tracker.Query{}, tracker.MaxPage))
	for _, g := range groups {
		rows, places := s.placed(t, tracker.Query{Where: map[string][]string{"step": {g.Value}}})
		for _, one := range rows {
			if places[one.Key].Frees != waits[one.Key] {
				t.Errorf("%s frees %d, want %d", one.Key, places[one.Key].Frees, waits[one.Key])
			}
		}
	}
}
