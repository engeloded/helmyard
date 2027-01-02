package tracker

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// List is Source.List for what the board can list.
func (g Guard) List(ctx context.Context, board string, q Query) (Listing, error) {
	b, err := g.board(ctx, board)
	if err != nil {
		return Listing{}, err
	}
	if err := g.asked(ctx, b, &q); err != nil {
		return Listing{}, err
	}
	out, err := g.Source.List(ctx, board, q)
	return out, told(err)
}

// Groups is Grouper.Groups for what the board can group by.
func (g Guard) Groups(ctx context.Context, board string, q Query, by string) ([]Group, error) {
	b, err := g.board(ctx, board)
	if err != nil {
		return nil, err
	}
	q.After, q.Limit = "", 0 // the groups are those of the whole list
	if err := g.asked(ctx, b, &q); err != nil {
		return nil, err
	}
	source, ok := g.Source.(Grouper)
	if !ok || !b.Lists.groups(by) {
		return nil, Fail(Unsupported, "This board cannot group tickets that way.")
	}
	out, err := source.Groups(ctx, board, q, by)
	return out, told(err)
}

// asked holds a query to what the board can list, and cleans its words.
func (g Guard) asked(ctx context.Context, b Board, q *Query) error {
	q.Text = Clean(q.Text, MaxTitle)
	if q.Closed && !b.Can.Closed || q.Text != "" && !b.Can.Search {
		return offered(b, false)
	}
	if q.Hidden && !slices.ContainsFunc(b.Types, func(t Type) bool { return t.Hidden }) {
		return noListing()
	}
	if b.Lists == nil {
		q.Busy = nil
		if q.filtered() || q.Sort != "" || q.Flip || q.Under != nil || len(q.Only) > 0 || q.After != "" || q.Limit != 0 {
			return noListing()
		}
		return nil
	}
	if err := b.Lists.takes(*q); err != nil {
		return err
	}
	return g.filters(ctx, b, *q)
}

// filtered says whether the query narrows the list by more than words.
func (q Query) filtered() bool {
	return len(q.Where) > 0 || len(q.Not) > 0 || len(q.Between) > 0 || len(q.Every) > 0 || q.Raw != ""
}

func noListing() error { return Fail(Unsupported, "This board cannot list tickets that way.") }

// takes holds all of a query but its filters to the lists.
func (l *Lists) takes(q Query) error {
	switch {
	case q.Sort != "" && !slices.ContainsFunc(l.Sorts, func(s SortBy) bool { return s.ID == q.Sort }):
		return noListing()
	case q.Flip && !l.flips(q.Sort), q.Raw != "" && l.Raw == "":
		return noListing()
	case q.Under != nil && (!l.Tree || !l.TreeFilters && (q.Text != "" || q.filtered())):
		return noListing()
	case q.Limit < 0 || q.Limit > MaxPage:
		return Fail(Invalid, fmt.Sprintf("A page has at most %d tickets.", MaxPage))
	case len(q.Only) > MaxOnly:
		return Fail(Invalid, fmt.Sprintf("At most %d tickets can be asked for by key.", MaxOnly))
	case len(q.Where)+len(q.Not)+len(q.Between) > maxFilters || len(q.Every) > maxFilters || len(q.After) > maxAfter:
		return Fail(Invalid, "That asks for too much at once.")
	case !line(q.Raw):
		return Fail(Invalid, "A search is one line, without control characters.")
	case q.Under != nil && !line(*q.Under) || slices.ContainsFunc(q.Only, func(key string) bool { return key == "" || !line(key) }):
		return Fail(Invalid, "That is no key of a ticket.")
	}
	return nil
}

// flips says whether the sort, "" for the first, can be turned round.
func (l *Lists) flips(sort string) bool {
	for _, s := range l.Sorts {
		if s.ID == sort || sort == "" {
			return s.Flip
		}
	}
	return false
}

// filters holds the filters of a query to those that the board has.
func (g Guard) filters(ctx context.Context, b Board, q Query) error {
	// A source is asked once for an id, however often the query names it.
	known := map[string]Filter{}
	of := func(id string) (f Filter, err error) {
		f, ok := known[id]
		if !ok {
			if f, err = g.filterOf(ctx, b, id); err == nil {
				known[id] = f
			}
		}
		return f, err
	}
	for _, named := range []map[string][]string{q.Where, q.Not} {
		for id, values := range named {
			f, err := of(id)
			if err == nil {
				err = f.takes(values)
			}
			if err != nil {
				return err
			}
		}
	}
	for id, ends := range q.Between {
		f, err := of(id)
		if err == nil {
			err = f.spans(ends)
		}
		if err != nil {
			return err
		}
	}
	for _, id := range q.Every {
		f, err := of(id)
		if _, given := q.Where[id]; err != nil || !f.Every || !given {
			return cmp.Or(err, noListing())
		}
	}
	return nil
}

// filterOf is the board's filter of that id: a declared one, or else the one that the source itself
// says has just that id.
func (g Guard) filterOf(ctx context.Context, b Board, id string) (Filter, error) {
	if b.Lists == nil {
		return Filter{}, noListing()
	}
	if f, ok := b.Lists.filter(id); ok {
		return f, nil
	}
	source, ok := g.Source.(FilterFinder)
	if !ok || !b.Lists.MoreFilters || id == "" || strings.HasPrefix(id, FieldLabels+":") || utf8.RuneCountInString(id) > MaxWord || !line(id) {
		return Filter{}, noListing()
	}
	found, err := source.FindFilters(ctx, b.ID, id)
	if err != nil {
		return Filter{}, told(err)
	}
	if i := slices.IndexFunc(found, func(f Filter) bool { return f.ID == id }); i >= 0 {
		return found[i], nil
	}
	return Filter{}, noListing()
}

// FindFilters is FilterFinder.FindFilters for a board with more filters than it names.
func (g Guard) FindFilters(ctx context.Context, board, text string) ([]Filter, error) {
	b, err := g.board(ctx, board)
	if err != nil {
		return nil, err
	}
	source, ok := g.Source.(FilterFinder)
	if !ok || b.Lists == nil || !b.Lists.MoreFilters {
		return nil, noListing()
	}
	found, err := source.FindFilters(ctx, board, Clean(text, MaxTitle))
	if err != nil {
		return nil, told(err)
	}
	out := make([]Filter, 0, min(len(found), MaxOffers))
	for _, f := range found[:min(len(found), MaxOffers)] {
		f.Name = Clean(f.Name, MaxTitle)
		out = append(out, f)
	}
	return out, nil
}

func (f Filter) takes(values []string) error {
	if len(values) == 0 || len(values) > maxNamed {
		return Fail(Invalid, f.Name+" has no value, or too many.")
	}
	for _, value := range values {
		if value == "" && !f.None {
			return noListing()
		}
		if !line(value) {
			return Fail(Invalid, f.Name+" is one line, without control characters.")
		}
	}
	return nil
}

// spans holds the ends of a range to the filter: dates or numbers, at least one, and in order.
func (f Filter) spans(r Range) error {
	if f.Kind != Date && f.Kind != Number {
		return noListing()
	}
	if r.From == "" && r.To == "" {
		return Fail(Invalid, f.Name+" needs a beginning or an end.")
	}
	for _, end := range []string{r.From, r.To} {
		if end == "" {
			continue
		}
		if err := fits(Field{Name: f.Name, Kind: f.Kind}, end); err != nil {
			return err
		}
	}
	if r.From != "" && r.To != "" && after(f.Kind, r.From, r.To) {
		return Fail(Invalid, f.Name+" ends before it begins.")
	}
	return nil
}

// after says whether the first of two good values is the later one.
func after(kind Kind, a, b string) bool {
	if kind == Date {
		return a > b
	}
	x, _ := new(big.Rat).SetString(a)
	y, _ := new(big.Rat).SetString(b)
	return x == nil || y == nil || x.Cmp(y) > 0
}

// groups says whether the list can be grouped by this: each group is a further filter, so it has
// to be one that is declared.
func (l *Lists) groups(by string) bool {
	if l == nil || !slices.Contains(l.Groups, by) {
		return false
	}
	_, ok := l.filter(by)
	return ok
}

// filter returns the declared filter of that id. One for labels stands for those of a prefix too.
func (l *Lists) filter(id string) (Filter, bool) {
	// The id comes from the request, and a prefix goes on to the source.
	if id == FieldLabels+":" || utf8.RuneCountInString(id) > MaxWord || !line(id) {
		return Filter{}, false
	}
	for prefixed := false; ; prefixed = true {
		if i := slices.IndexFunc(l.Filters, func(f Filter) bool { return f.ID == id }); i >= 0 {
			f := l.Filters[i]
			// "Has none of this prefix" is a question of its own, for a prefix that is declared.
			f.None = f.None && !prefixed
			return f, true
		}
		if !strings.HasPrefix(id, FieldLabels+":") {
			return Filter{}, false
		}
		id = FieldLabels
	}
}

// line reports a short text that can be one line: of a key, a value or an id.
func line(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, unicode.IsControl) && utf8.RuneCountInString(text) <= MaxTitle
}
