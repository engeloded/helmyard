package tracker

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// catalog is an office with more filters than its board names.
type catalog struct {
	*office
	looks *[]string
}

func (c catalog) FindFilters(_ context.Context, _, text string) ([]Filter, error) {
	*c.looks = append(*c.looks, text)
	if c.fail != nil {
		return nil, c.fail
	}
	// It finds by name, as a search would: only one of them has the id that was asked for.
	return []Filter{{ID: "other", Name: "a\nb"}, {ID: "sprint", Name: "Sprint", Find: true}}, nil
}

func TestTheGuardHoldsWhatASourceSaysOfItsLists(t *testing.T) {
	top, some := "", map[string][]string{"labels": {"x"}}
	ends := func(filter, from, to string) Query {
		return Query{Between: map[string]Range{filter: {From: from, To: to}}}
	}
	for name, c := range map[string]struct {
		q    Query
		want Reason
	}{
		"dates":                 {ends("due", "2030-01-01", "2030-01-01"), ""},
		"numbers in order":      {ends("points", "9", "10"), ""},
		"one end":               {ends("points", "", "-1.5"), ""},
		"no end":                {ends("due", "", ""), Invalid},
		"a wrong date":          {ends("due", "2030-13-01", ""), Invalid},
		"a wrong number":        {ends("points", "1e3", ""), Invalid},
		"dates out of order":    {ends("due", "2030-02-01", "2030-01-01"), Invalid},
		"numbers out of order":  {ends("points", "10", "9"), Invalid},
		"ends of a choice":      {ends("status", "1", ""), Unsupported},
		"ends of nothing":       {ends("nothing", "1", ""), Unsupported},
		"left out":              {Query{Not: some}, ""},
		"has a value":           {Query{Not: map[string][]string{"labels": {""}}}, ""},
		"has a value, unsaid":   {Query{Not: map[string][]string{"status": {""}}}, Unsupported},
		"out of nothing":        {Query{Not: map[string][]string{"nothing": {"x"}}}, Unsupported},
		"out of no values":      {Query{Not: map[string][]string{"status": {}}}, Invalid},
		"a sort turned":         {Query{Sort: "due", Flip: true}, ""},
		"one that does not":     {Query{Sort: "urgent", Flip: true}, Unsupported},
		"the first, that not":   {Query{Flip: true}, Unsupported},
		"a search of its own":   {Query{Raw: "x = 1"}, ""},
		"one of two lines":      {Query{Raw: "x\ny"}, Invalid},
		"hidden ones":           {Query{Hidden: true}, ""},
		"the tree, left out":    {Query{Under: &top, Not: some}, Unsupported},
		"the tree, between":     {Query{Under: &top, Between: map[string]Range{"due": {From: "2030-01-01"}}}, Unsupported},
		"the tree, searched":    {Query{Under: &top, Raw: "x"}, Unsupported},
		"too many filters":      {Query{Where: manyFilters(maxFilters), Not: some}, Invalid},
		"one that is looked up": {Query{Where: map[string][]string{"sprint": {"9"}}}, ""},
		"one that is not there": {Query{Where: map[string][]string{"sprin": {"9"}}}, Unsupported},
		"a long one":            {Query{Where: map[string][]string{strings.Repeat("x", MaxWord+1): {"9"}}}, Unsupported},
	} {
		o, looks := newOffice(), []string{}
		l := o.board.Lists
		l.MoreFilters, l.Raw = true, "Own"
		l.Filters = append(l.Filters, Filter{ID: "due", Name: "Due", Kind: Date}, Filter{ID: "points", Name: "Points", Kind: Number})
		o.board.Types = []Type{{Name: "Part", Level: -1, Hidden: true}}
		_, err := Guard{catalog{o, &looks}}.List(context.Background(), "a", c.q)
		if c.want == "" && (err != nil || o.calls != 1) || c.want != "" && (err == nil || As(err).Reason != c.want || o.calls != 0) {
			t.Errorf("%s: %v, %d calls", name, err, o.calls)
		}
		if name == "a long one" && len(looks) > 0 {
			t.Errorf("a long id went to the source")
		}
	}
}

func manyFilters(n int) map[string][]string {
	out := map[string][]string{}
	for id := range many(n) {
		out[id] = []string{"x"}
	}
	return out
}

// What is not declared never reaches the adapter.
func TestTheGuardAsksForNoFilterThatIsNotDeclared(t *testing.T) {
	ctx := context.Background()
	o, looks := newOffice(), []string{}
	g := Guard{catalog{o, &looks}}
	sprint := Query{Where: map[string][]string{"sprint": {"9"}}}
	for name, use := range map[string]func() error{
		"a list":      func() error { _, err := g.List(ctx, "a", sprint); return err },
		"the filters": func() error { _, err := g.FindFilters(ctx, "a", "sp"); return err },
		"its values":  func() error { _, err := g.Find(ctx, "a", "sprint", "", At{Filter: true}); return err },
		"a search":    func() error { _, err := g.List(ctx, "a", Query{Raw: "x"}); return err },
		"hidden ones": func() error { _, err := g.List(ctx, "a", Query{Hidden: true}); return err },
	} {
		if err := use(); err == nil || As(err).Reason != Unsupported || o.calls != 0 || len(looks) != 0 {
			t.Errorf("%s: %v, %d calls, looked for %q", name, err, o.calls, looks)
		}
	}
	o.board.Lists.MoreFilters = true
	found, err := g.FindFilters(ctx, "a", "sp\u202e")
	if err != nil || len(found) != 2 || found[0].Name != "a b" || !slices.Equal(looks, []string{"sp"}) {
		t.Errorf("%+v, %v, %q", found, err, looks)
	}
	if offers, err := g.Find(ctx, "a", "sprint", "", At{Filter: true}); err != nil || len(offers) == 0 {
		t.Errorf("the values of a filter that is looked up: %v", err)
	}
	o.fail = &Error{Reason: Invalid, Message: "No.", Fields: map[string]string{"sprint": "two\nlines"}}
	for name, use := range map[string]func() error{
		"the filters": func() error { _, err := g.FindFilters(ctx, "a", "sp"); return err },
		"a list":      func() error { _, err := g.List(ctx, "a", sprint); return err },
		"its values":  func() error { _, err := g.Find(ctx, "a", "sprint", "", At{Filter: true}); return err },
	} {
		if err := use(); err == nil || As(err).Fields["sprint"] != "two lines" {
			t.Errorf("%s: %v, %q", name, err, As(err).Fields)
		}
	}
}

// Without lists, a board can still hide types.
func TestTheGuardLetsHiddenTypesBeAskedForWithoutLists(t *testing.T) {
	o := newOffice()
	o.board.Lists, o.board.Types = nil, []Type{{Name: "Part", Level: -1, Hidden: true}}
	if _, err := (Guard{o}).List(context.Background(), "a", Query{Hidden: true}); err != nil {
		t.Errorf("%v", err)
	}
	if _, err := (Guard{o}).List(context.Background(), "a", Query{Not: map[string][]string{"x": {"y"}}}); err == nil {
		t.Error("a filter without lists")
	}
}

// What no source declares is not in the JSON.
func TestWhatIsNewIsLeftOutWhileEmpty(t *testing.T) {
	for want, value := range map[string]any{
		`{"id":"f","name":""}`: Filter{ID: "f"}, `{"filters":null,"groups":null,"sorts":null}`: Lists{}, `{}`: Query{},
		`{"id":"s","name":""}`: SortBy{ID: "s"},
	} {
		if raw, err := json.Marshal(value); err != nil || string(raw) != want {
			t.Errorf("%s, %v", raw, err)
		}
	}
	for _, value := range []any{Ticket{}, Board{}} {
		raw, err := json.Marshal(value)
		if err != nil || strings.Contains(string(raw), `"level"`) || strings.Contains(string(raw), `"types"`) {
			t.Errorf("%s, %v", raw, err)
		}
	}
}

// anything has a filter of every id, and counts what it is asked.
type anything struct {
	*office
	asked *int
}

func (a anything) FindFilters(_ context.Context, _, text string) ([]Filter, error) {
	*a.asked++
	return []Filter{{ID: text, Name: text, Every: true}}, nil
}

func TestTheGuardAsksForAFilterOnce(t *testing.T) {
	o, asked := newOffice(), 0
	o.board.Lists.MoreFilters = true
	q := Query{Where: manyFilters(maxFilters)}
	for id := range q.Where {
		q.Every = append(q.Every, id)
	}
	if _, err := (Guard{anything{o, &asked}}).List(context.Background(), "a", q); err != nil || asked != maxFilters {
		t.Errorf("%v, asked %d times for %d filters", err, asked, maxFilters)
	}
}

// "Has none of this prefix" needs a filter of that prefix.
func TestAPrefixOfLabelsTakesNoNone(t *testing.T) {
	none := map[string][]string{"labels:area": {""}}
	for name, q := range map[string]Query{"where": {Where: none}, "not": {Not: none}} {
		o := newOffice()
		if _, err := (Guard{o}).List(context.Background(), "a", q); err == nil || As(err).Reason != Unsupported || o.calls != 0 {
			t.Errorf("%s: %v", name, err)
		}
		o.board.Lists.Filters = append(o.board.Lists.Filters, Filter{ID: "labels:area", Name: "Area", None: true})
		if _, err := (Guard{o}).List(context.Background(), "a", q); err != nil {
			t.Errorf("%s, declared: %v", name, err)
		}
	}
}
