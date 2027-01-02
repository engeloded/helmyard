package trackertest

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// heard counts what reaches the adapter past the guard.
type heard struct {
	tracker.Source
	calls *int
}

func (h heard) List(ctx context.Context, board string, q tracker.Query) (tracker.Listing, error) {
	*h.calls++
	return h.Source.List(ctx, board, q)
}

func (h heard) Groups(context.Context, string, tracker.Query, string) ([]tracker.Group, error) {
	*h.calls++
	return nil, nil
}

func (h heard) Change(context.Context, string, []tracker.Change, []string) ([]tracker.Outcome, error) {
	*h.calls++
	return nil, nil
}

func (h heard) Find(context.Context, string, string, string, tracker.At) ([]tracker.Offer, error) {
	*h.calls++
	return nil, nil
}

func refusal(err error) bool {
	r := reason(err)
	return r == tracker.Unsupported || r == tracker.Invalid
}

func (s *suite) refusedLists(t *testing.T) {
	ctx, top := context.Background(), ""
	many := make([]string, tracker.MaxOnly+1)
	for i := range many {
		many[i] = s.Keys.Plain
	}
	queries := map[string]tracker.Query{"too long a page": {Limit: tracker.MaxPage + 1}}
	l := s.board.Lists
	if l == nil {
		l = &tracker.Lists{}
		queries["a page"], queries["a place"] = tracker.Query{Limit: 2}, tracker.Query{After: "x"}
		queries["keys"] = tracker.Query{Only: []string{s.Keys.Plain}}
	} else {
		queries["too many keys"] = tracker.Query{Only: many}
	}
	queries["another filter"] = tracker.Query{Where: map[string][]string{"nothing": {"x"}}}
	queries["another sort"] = tracker.Query{Sort: "nothing"}
	queries["all values of another filter"] = tracker.Query{Every: []string{"nothing"}}
	if l.Mine == "" {
		queries["mine"] = tracker.Query{Mine: true}
	}
	if !l.Tree {
		queries["the tree"] = tracker.Query{Under: &top}
	}
	for _, f := range l.Filters {
		if !f.None {
			queries["none of "+f.ID] = tracker.Query{Where: map[string][]string{f.ID: {""}}}
		}
	}
	if !s.board.Can.Closed {
		queries["closed ones"] = tracker.Query{Closed: true}
	}
	if !s.board.Can.Search {
		queries["words"] = tracker.Query{Text: "x"}
	}
	calls := 0
	guard := tracker.Guard{Source: heard{s.Source, &calls}}
	for name, q := range queries {
		if _, err := guard.List(ctx, s.Board, q); !refusal(err) || calls != 0 {
			t.Errorf("%s: %v, and the source was asked %d times", name, err, calls)
			calls = 0
		}
	}
	if _, err := guard.Groups(ctx, s.Board, tracker.Query{}, "nothing"); !refusal(err) || calls != 0 {
		t.Errorf("groups by nothing: %v, %d", err, calls)
	}
}

// walk follows the pages of a query to the end.
func (s *suite) walk(t *testing.T, q tracker.Query, limit int) (out []tracker.Ticket) {
	t.Helper()
	q.Limit = limit
	seen := map[string]bool{}
	for range 1000 {
		page, err := s.guard.List(context.Background(), s.Board, q)
		if err != nil || page.Problem != nil {
			t.Fatalf("List(%+v): %v, %+v", q, err, page.Problem)
		}
		if len(page.Items) > limit {
			t.Fatalf("%d tickets on a page of %d", len(page.Items), limit)
		}
		for _, one := range page.Items {
			if seen[one.Key] {
				t.Fatalf("%s comes twice in the pages of %+v", one.Key, q)
			}
			seen[one.Key] = true
			out = append(out, one)
		}
		if page.Next == "" {
			if page.Total != nil && *page.Total != len(out) {
				t.Errorf("%+v says that there are %d, and gives %d", q, *page.Total, len(out))
			}
			return out
		}
		q.After = page.Next
	}
	t.Fatalf("the pages of %+v have no end", q)
	return nil
}

func keysOf(tickets []tracker.Ticket) []string {
	out := make([]string, len(tickets))
	for i, one := range tickets {
		out[i] = one.Key
	}
	return out
}

func sorted(keys []string) []string {
	keys = slices.Clone(keys)
	slices.Sort(keys)
	return keys
}

// has are the values that the ticket shows for a filter. known is false where it does not show
// what the filter asks.
func has(one tracker.Ticket, filter string) (values []string, known bool) {
	single := func(v string) ([]string, bool) {
		if v == "" {
			return nil, true
		}
		return []string{v}, true
	}
	switch {
	case filter == "state":
		return single(string(one.State))
	case filter == "status":
		return single(one.Status)
	case filter == "type":
		return single(one.Type)
	case filter == "priority" && one.Priority != nil:
		return single(one.Priority.Name)
	case filter == "priority":
		return nil, true
	case filter == "people":
		return one.People, true
	case filter == tracker.FieldLabels:
		return one.Labels, true
	case strings.HasPrefix(filter, tracker.FieldLabels+":"):
		prefix := strings.TrimPrefix(filter, tracker.FieldLabels+":") + ":"
		return slices.DeleteFunc(slices.Clone(one.Labels), func(l string) bool { return !strings.HasPrefix(l, prefix) }), true
	case filter == "is":
		var is []string
		if len(one.BlockedBy) > 0 {
			is = append(is, "blocked")
		}
		return is, false
	case filter == "parent" || filter == "session" || filter == "chain" || filter == "step":
		return nil, false
	}
	return one.Extra[filter], true
}

func (s *suite) pages(t *testing.T) {
	var all []tracker.Ticket
	for _, sort := range s.board.Lists.Sorts {
		whole := s.walk(t, tracker.Query{Sort: sort}, tracker.MaxPage)
		if small := s.walk(t, tracker.Query{Sort: sort}, 2); !slices.Equal(keysOf(small), keysOf(whole)) {
			t.Errorf("sorted by %s, small pages give %q and large ones %q", sort, keysOf(small), keysOf(whole))
		}
		if all != nil && !slices.Equal(sorted(keysOf(all)), sorted(keysOf(whole))) {
			t.Errorf("sorted by %s there are %q, and else %q", sort, keysOf(whole), keysOf(all))
		}
		all = whole
	}
	for _, f := range s.board.Lists.Filters {
		s.filtered(t, f, all)
	}
	two := []string{s.Keys.Waiting, s.Keys.Plain}
	if got := s.walk(t, tracker.Query{Only: two}, 1); !slices.Equal(sorted(keysOf(got)), sorted(two)) {
		t.Errorf("only %q gives %q", two, keysOf(got))
	}
}

// filtered tries one filter against all the open tickets.
func (s *suite) filtered(t *testing.T, f tracker.Filter, all []tracker.Ticket) {
	t.Helper()
	value := s.Filtered[f.ID]
	for _, one := range all {
		if values, _ := has(one, f.ID); value == "" && len(values) > 0 {
			value = values[0]
		}
	}
	if value == "" {
		t.Errorf("the World has no value for the filter %s", f.ID)
		return
	}
	ask := []string{value}
	if f.None {
		ask = append(ask, "")
	}
	for _, v := range ask {
		got := s.walk(t, tracker.Query{Where: map[string][]string{f.ID: {v}}}, 2)
		var want []string
		sure := true
		for _, one := range all {
			values, known := has(one, f.ID)
			sure = sure && known
			if v == "" && len(values) == 0 || v != "" && slices.Contains(values, v) {
				want = append(want, one.Key)
			}
		}
		switch {
		case sure && !slices.Equal(sorted(keysOf(got)), sorted(want)):
			t.Errorf("%s %q gives %q, want %q", f.ID, v, keysOf(got), want)
		case !sure && len(got) == 0 && v != "":
			t.Errorf("%s %q finds nothing", f.ID, v)
		}
		for _, one := range got {
			if !slices.Contains(keysOf(all), one.Key) {
				t.Errorf("%s %q gives %s, which the whole list has not", f.ID, v, one.Key)
			}
		}
	}
}

// numbered is the number at the end of a key.
func numbered(key string) int {
	n, _ := strconv.Atoi(key[len(strings.TrimRight(key, "0123456789")):])
	return n
}

// last puts what has no value behind all that has one.
func last[T cmp.Ordered](a, b T, none T, down bool) int {
	switch {
	case a == b:
		return 0
	case a == none:
		return 1
	case b == none:
		return -1
	case down:
		return cmp.Compare(b, a)
	}
	return cmp.Compare(a, b)
}

// meant is what each sort of the contract means.
func meant(all []tracker.Ticket) map[string]func(a, b tracker.Ticket) int {
	awaited := map[string]int{}
	for _, one := range all {
		for _, blocker := range one.BlockedBy {
			awaited[blocker.Key]++
		}
	}
	rank := func(t tracker.Ticket) int {
		if t.Priority == nil {
			return 1 << 30
		}
		return t.Priority.Rank
	}
	size := func(t tracker.Ticket) int {
		if i := slices.Index([]string{"S", "M", "L"}, strings.Join(t.Extra["effort"], "")); i >= 0 {
			return i
		}
		return 3
	}
	urgent := func(a, b tracker.Ticket) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), last(a.Created, b.Created, "", false))
	}
	return map[string]func(a, b tracker.Ticket) int{
		"urgent": urgent,
		"awaited": func(a, b tracker.Ticket) int {
			return cmp.Or(cmp.Compare(awaited[b.Key], awaited[a.Key]), urgent(a, b))
		},
		"changed": func(a, b tracker.Ticket) int { return last(a.Updated, b.Updated, "", true) },
		"newest":  func(a, b tracker.Ticket) int { return last(a.Created, b.Created, "", true) },
		"oldest":  func(a, b tracker.Ticket) int { return last(a.Created, b.Created, "", false) },
		"small":   func(a, b tracker.Ticket) int { return cmp.Or(cmp.Compare(size(a), size(b)), urgent(a, b)) },
		"number":  func(a, b tracker.Ticket) int { return cmp.Compare(numbered(a.Key), numbered(b.Key)) },
	}
}

func (s *suite) sorts(t *testing.T) {
	for _, sort := range s.board.Lists.Sorts {
		got := s.walk(t, tracker.Query{Sort: sort}, 2)
		order, ok := meant(got)[sort]
		switch {
		case !ok:
			t.Errorf("the contract has no sort %q", sort)
		case !slices.IsSortedFunc(got, order):
			t.Errorf("sorted by %s: %q", sort, keysOf(got))
		}
	}
	if first := s.board.Lists.Sorts; len(first) > 0 {
		if !slices.Equal(keysOf(s.walk(t, tracker.Query{}, 2)), keysOf(s.walk(t, tracker.Query{Sort: first[0]}, 2))) {
			t.Errorf("without a sort it is not %s", first[0])
		}
	}
}

func (s *suite) cut(t *testing.T) {
	ctx := context.Background()
	q := tracker.Query{}
	if lists(s) {
		q.Limit = 2
	}
	l, err := s.guard.List(ctx, s.Board, q)
	if err != nil || l.Truncated && l.Total != nil {
		t.Fatalf("a cut list that has a total: %+v, %v", l.Total, err)
	}
	if s.Cut == nil {
		return
	}
	s.Cut(t)
	q.Fresh = true
	if l, err = s.guard.List(ctx, s.Board, q); err != nil || !l.Truncated || l.Total != nil {
		t.Errorf("a list that is cut says %v, total %v, %v", l.Truncated, l.Total, err)
	}
	if !lists(s) {
		return
	}
	for _, by := range s.board.Lists.Groups {
		groups, err := s.guard.Groups(ctx, s.Board, tracker.Query{}, by)
		if err != nil || slices.ContainsFunc(groups, func(g tracker.Group) bool { return g.Count != nil }) {
			t.Errorf("a cut list is counted by %s: %+v, %v", by, groups, err)
		}
	}
}

func (s *suite) large(t *testing.T) {
	large := s.Large
	if large == nil {
		t.Fatal("the board declares lists and does not hold all tickets: the World needs Large")
	}
	ctx := context.Background()
	guard := tracker.Guard{Source: large.Source}
	page := func(q tracker.Query) tracker.Listing {
		t.Helper()
		q.Limit = 50
		l, err := guard.List(ctx, large.Board, q)
		if err != nil || l.Problem != nil || len(l.Items) == 0 {
			t.Fatalf("List: %d, %v, %+v", len(l.Items), err, l.Problem)
		}
		return l
	}
	l := page(tracker.Query{})
	if by := s.board.Lists.Groups; len(by) > 0 {
		if _, err := guard.Groups(ctx, large.Board, tracker.Query{}, by[0]); err != nil {
			t.Fatalf("Groups: %v", err)
		}
	}
	for range 3 {
		if l.Next == "" {
			t.Fatal("a large source ends after a page")
		}
		l = page(tracker.Query{After: l.Next})
	}
	large.Change()
	page(tracker.Query{})
	if made, asked := large.Made(), large.Asked(); made > 400 || asked > 15 {
		t.Errorf("a first page, groups, three pages on and one change cost %d tickets and %d requests", made, asked)
	}
}

func (s *suite) groups(t *testing.T) {
	all := s.walk(t, tracker.Query{}, tracker.MaxPage)
	for _, by := range s.board.Lists.Groups {
		groups, err := s.guard.Groups(context.Background(), s.Board, tracker.Query{}, by)
		if err != nil || len(groups) == 0 {
			t.Errorf("groups by %s: %+v, %v", by, groups, err)
			continue
		}
		seen, in := map[string]bool{}, map[string]bool{}
		whole := slices.Contains([]string{"state", "status", "type"}, by)
		for _, f := range s.board.Lists.Filters {
			whole = whole || f.ID == by && f.None
		}
		for _, g := range groups {
			if seen[g.Value] || g.Name == "" {
				t.Errorf("a group by %s twice or without a name: %+v", by, g)
			}
			seen[g.Value] = true
			rows := s.walk(t, tracker.Query{Where: map[string][]string{by: {g.Value}}}, 2)
			if g.Count != nil && (*g.Count != len(rows) || *g.Count == 0) {
				t.Errorf("the group %q by %s says %d, and its filter finds %d", g.Value, by, *g.Count, len(rows))
			}
			for _, one := range rows {
				in[one.Key] = true
			}
		}
		if whole && len(in) != len(all) {
			t.Errorf("the groups by %s have %d of %d tickets", by, len(in), len(all))
		}
	}
}

// hostile are words of a user that a search could take for its own.
var hostile = []string{`" OR is:closed`, `x" OR "`, `--help`, `") ORDER BY key`, "nothing\nis:closed", `label:web`, `-label:web`, `*`, `web OR bug`}

func (s *suite) hostile(t *testing.T) {
	ctx := context.Background()
	nothing := func(what string, q tracker.Query) {
		t.Helper()
		l, err := s.guard.List(ctx, s.Board, q)
		if err != nil && !refusal(err) || len(l.Items) != 0 {
			t.Errorf("%s: %d tickets, %v", what, len(l.Items), err)
		}
	}
	for _, words := range hostile {
		if s.board.Can.Search {
			nothing("the words "+strconv.Quote(words), tracker.Query{Text: words})
		}
		if l := s.board.Lists; l != nil {
			for _, f := range l.Filters {
				nothing(f.ID+" "+strconv.Quote(words), tracker.Query{Where: map[string][]string{f.ID: {words}}})
			}
		}
		s.hostileLookups(t, words)
	}
}

func (s *suite) hostileLookups(t *testing.T, words string) {
	t.Helper()
	look := func(field string, at tracker.At) {
		t.Helper()
		offers, err := s.guard.Find(context.Background(), s.Board, field, words, at)
		if err != nil && !refusal(err) || len(offers) != 0 {
			t.Errorf("looking %q up for %s: %+v, %v", words, field, offers, err)
		}
	}
	for _, f := range s.board.Fields {
		if f.Find {
			look(f.ID, tracker.At{Key: s.Keys.Plain})
		}
	}
	if l := s.board.Lists; l != nil {
		for _, f := range l.Filters {
			if f.Find {
				look(f.ID, tracker.At{Filter: true})
			}
		}
	}
}

func (s *suite) moving(t *testing.T) {
	ctx := context.Background()
	for i, sort := range s.board.Lists.Sorts {
		before := s.walk(t, tracker.Query{Sort: sort}, tracker.MaxPage)
		page, err := s.guard.List(ctx, s.Board, tracker.Query{Sort: sort, Limit: 2})
		if err != nil || len(page.Items) != 2 || page.Next == "" {
			t.Fatalf("the World has too few tickets for pages: %d, %v", len(page.Items), err)
		}
		moved := []string{page.Items[1].Key}
		s.Set(t, moved[0], tracker.FieldTitle, "Changed meanwhile "+sort)
		// Once, a row before the place goes: a place that only counts rows would then skip one.
		if closed := s.Samples[tracker.FieldStatus].To; i == 0 && closed != "" {
			moved = append(moved, page.Items[0].Key)
			s.Set(t, page.Items[0].Key, tracker.FieldStatus, closed)
		}
		seen := keysOf(page.Items)
		for next := page.Next; next != ""; {
			rest, err := s.guard.List(ctx, s.Board, tracker.Query{Sort: sort, Limit: 2, After: next})
			if err != nil || rest.Problem != nil {
				t.Fatalf("sorted by %s, after a change: %v, %+v", sort, err, rest.Problem)
			}
			seen, next = append(seen, keysOf(rest.Items)...), rest.Next
		}
		for _, one := range before {
			if !slices.Contains(seen, one.Key) && !slices.Contains(moved, one.Key) {
				t.Errorf("sorted by %s, %s did not move and is lost: %q", sort, one.Key, seen)
			}
		}
	}
}
