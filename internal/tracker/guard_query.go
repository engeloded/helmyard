package tracker

import (
	"context"
	"fmt"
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
	if err := asked(b, &q); err != nil {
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
	if err := asked(b, &q); err != nil {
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
func asked(b Board, q *Query) error {
	q.Text = Clean(q.Text, MaxTitle)
	if q.Closed && !b.Can.Closed || q.Text != "" && !b.Can.Search {
		return offered(b, false)
	}
	if b.Lists == nil {
		q.Busy = nil
		if q.Mine || len(q.Where) > 0 || len(q.Every) > 0 || q.Sort != "" || q.Under != nil || len(q.Only) > 0 || q.After != "" || q.Limit != 0 {
			return noListing()
		}
		return nil
	}
	if err := b.Lists.takes(*q); err != nil {
		return err
	}
	return b.Lists.filters(*q)
}

func noListing() error { return Fail(Unsupported, "This board cannot list tickets that way.") }

// takes holds all of a query but its filters to the lists.
func (l *Lists) takes(q Query) error {
	switch {
	case q.Mine && l.Mine == "", q.Sort != "" && !slices.Contains(l.Sorts, q.Sort):
		return noListing()
	case q.Under != nil && (!l.Tree || !l.TreeFilters && (q.Mine || q.Text != "" || len(q.Where) > 0)):
		return noListing()
	case q.Limit < 0 || q.Limit > MaxPage:
		return Fail(Invalid, fmt.Sprintf("A page has at most %d tickets.", MaxPage))
	case len(q.Only) > MaxOnly:
		return Fail(Invalid, fmt.Sprintf("At most %d tickets can be asked for by key.", MaxOnly))
	case len(q.Where) > maxFilters || len(q.Every) > maxFilters || len(q.After) > maxAfter:
		return Fail(Invalid, "That asks for too much at once.")
	case q.Under != nil && !line(*q.Under) || slices.ContainsFunc(q.Only, func(key string) bool { return key == "" || !line(key) }):
		return Fail(Invalid, "That is no key of a ticket.")
	}
	return nil
}

// filters holds the filters of a query to those that are declared.
func (l *Lists) filters(q Query) error {
	for id, values := range q.Where {
		f, ok := l.filter(id)
		if !ok {
			return noListing()
		}
		if err := f.takes(values); err != nil {
			return err
		}
	}
	for _, id := range q.Every {
		f, ok := l.filter(id)
		if _, given := q.Where[id]; !ok || !f.Every || !given {
			return noListing()
		}
	}
	return nil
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
	for {
		if i := slices.IndexFunc(l.Filters, func(f Filter) bool { return f.ID == id }); i >= 0 {
			return l.Filters[i], true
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
