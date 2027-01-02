package trackertest

import (
	"context"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// Extras are what the cases of docs/tasks-contract.md need beside the World of the others. Each is
// left empty where the source does not do such a thing.
type Extras struct {
	// Whole says that the source holds every ticket that a list could be about. One that declares
	// Lists and does not is held to Large.
	Whole bool
	Large *Large
	// Cut makes the source cut its lists from now on.
	Cut func(t *testing.T)
	// Mine are the open tickets of the login, for a board with a filter that has Me.
	Mine []string
	// Hidden is an open ticket of a hidden type that another one holds.
	Hidden string
	// Found is a filter that only FilterFinder knows, for Lists.MoreFilters. Filtered has its value.
	Found string
	// Raw is a search in the source's own language, for Lists.Raw.
	Raw *Raw
	// Filtered has, by filter, a value that some open tickets have, where no ticket shows it.
	Filtered map[string]string
	// Asking is a move of Plain that asks for values, for a board with Can.Ask.
	Asking *Asking
	// Own is a field that Plain has beside the board's, for a board with Can.Own.
	Own *OwnSample
	// Twins are two entries of a ticket that read the same at the source.
	Twins *Twins
	// Outside is a ticket that is on none of the project's boards.
	Outside *Outside
	// Away makes the source take the next new ticket out of the project's boards at once, nil where
	// that cannot happen.
	Away func()
	// Lose makes the source not take one field of the next new ticket.
	Lose *Lose
	// Refuse makes the source refuse the next write and give this as its reason for the title.
	Refuse func(reason string)
}

// Raw is a condition in the source's language.
type Raw struct {
	Text string
	Want []string // the open tickets that it finds
	// Either is a condition with an "or" in it, and Where filters that leave some of what it finds.
	Either string
	Where  map[string][]string
	// Widening are texts that try to get out of the board's borders, or bring an order of their own.
	Widening []string
}

// Large is a source with 100000 tickets, each of which it makes only when it is asked for.
type Large struct {
	Source tracker.Source
	Board  string
	Made   func() int // tickets made so far
	Asked  func() int // requests so far
	Change func()     // changes a ticket, as a write would
}

// Asking is a move of Plain to another status, and the values that go with it.
type Asking struct {
	To string // the status
	// With holds the new values by field. One with none is cleared.
	With map[string][]string
	// Field is one of With that somebody else sets to Other meanwhile.
	Field, Other string
	// Withdraw makes the source stop offering the move, after the ticket was read.
	Withdraw func(t *testing.T)
	// Lookup is a field of the move with Find, where it has one.
	Lookup string
	// Untouched is a field that the move asks for and With leaves out, which has a value.
	Untouched string
}

// OwnSample is a field of one ticket, with the value that it gets and the one of somebody else.
type OwnSample struct{ Field, To, By string }

// Twins are the exact entries of a list of Key that read the same.
type Twins struct {
	Key, Field string
	Exact      [2]string
}

// Outside is a ticket of the source that is on none of the project's boards.
type Outside struct {
	Key, Title string
	// Moved takes a ticket of the board out of the project, and returns the key that it had.
	Moved func(t *testing.T) string
}

// Lose is a field that the source drops.
type Lose struct {
	Field string
	Do    func()
}

// more is a case beside those of today. when says whether the board has what it tries, and writes
// whether it needs a World of its own.
type more struct {
	name   string
	when   func(s *suite) bool
	writes func(s *suite) bool
	run    func(s *suite, t *testing.T)
}

func always(*suite) bool { return true }
func never(*suite) bool  { return false }

func lists(s *suite) bool { return s.board.Lists != nil }
func asks(s *suite) bool  { return s.board.Can.Ask }

// filters says whether the board has such a filter.
func (s *suite) filters(such func(tracker.Filter) bool) bool {
	return lists(s) && slices.ContainsFunc(s.board.Lists.Filters, such)
}

var mores = []more{
	{"refused lists", always, never, (*suite).refusedLists},
	{"refused values", always, never, (*suite).refusedValues},
	{"values beside labels", always, never, (*suite).beside},
	{"declared", lists, never, (*suite).declared},
	{"every", func(s *suite) bool { return s.filters(func(f tracker.Filter) bool { return f.Every }) }, never, (*suite).every},
	{"me", func(s *suite) bool { return s.filters(func(f tracker.Filter) bool { return f.Me != "" }) }, never, (*suite).me},
	{"direct", func(s *suite) bool {
		return s.filters(func(f tracker.Filter) bool { return f.ID == tracker.FieldParent })
	}, never, (*suite).direct},
	{"types", func(s *suite) bool { return len(s.board.Types) > 0 }, never, (*suite).types},
	{"hidden", func(s *suite) bool {
		return slices.ContainsFunc(s.board.Types, func(t tracker.Type) bool { return t.Hidden })
	}, never, (*suite).hidden},
	{"not", lists, never, (*suite).not},
	{"between", func(s *suite) bool { return s.filters(ranged) }, never, (*suite).between},
	{"more filters", func(s *suite) bool { return lists(s) && s.board.Lists.MoreFilters }, never, (*suite).moreFilters},
	{"flip", func(s *suite) bool {
		return lists(s) && slices.ContainsFunc(s.board.Lists.Sorts, func(by tracker.SortBy) bool { return by.Flip })
	}, never, (*suite).flip},
	{"raw", func(s *suite) bool { return lists(s) && s.board.Lists.Raw != "" }, never, (*suite).raw},
	{"tree", func(s *suite) bool { return lists(s) && s.board.Lists.Tree }, never, (*suite).tree},
	{"order view", func(s *suite) bool { return lists(s) && s.board.Lists.Order }, never, (*suite).orderView},
	{"pages", lists, never, (*suite).pages},
	{"sorts", lists, never, (*suite).sorts},
	{"cut", always, func(s *suite) bool { return s.Cut != nil }, (*suite).cut},
	{"large", func(s *suite) bool { return lists(s) && !s.Whole }, never, (*suite).large},
	{"groups", func(s *suite) bool { return lists(s) && len(s.board.Lists.Groups) > 0 }, never, (*suite).groups},
	{"hostile", always, never, (*suite).hostile},
	{"moving", lists, always, (*suite).moving},
	{"move with values", asks, always, (*suite).moveWithValues},
	{"move beyond what is asked", asks, always, (*suite).beyond},
	{"move without an answer", func(s *suite) bool { return asks(s) && s.Silence != nil }, always, (*suite).moveUnanswered},
	{"back", always, always, (*suite).back},
	{"own", func(s *suite) bool { return s.board.Can.Own }, always, (*suite).own},
	{"same names", always, func(s *suite) bool { return s.Twins != nil }, (*suite).sameNames},
	{"form", func(s *suite) bool { return s.board.Can.Create }, func(s *suite) bool { return s.Lose != nil }, (*suite).form},
	{"moved at once", func(s *suite) bool { return s.Away != nil && s.board.Can.Create }, always, (*suite).movedAtOnce},
	{"borders", func(s *suite) bool { return s.Outside != nil }, always, (*suite).borders},
	{"silent", always, always, (*suite).silent},
}

// started is a new World with its board.
func started(t *testing.T, world func(t *testing.T) World) *suite {
	t.Helper()
	s := &suite{World: world(t)}
	s.guard = tracker.Guard{Source: s.Source}
	boards, err := s.guard.Boards(context.Background())
	if err != nil {
		t.Fatalf("Boards: %v", err)
	}
	i := slices.IndexFunc(boards, func(b tracker.Board) bool { return b.ID == s.Board })
	if i < 0 {
		t.Fatalf("there is no board %q in %+v", s.Board, boards)
	}
	s.board = boards[i]
	return s
}

// runMore runs the cases of mores. Those that change nothing share one World.
func runMore(t *testing.T, world func(t *testing.T) World) {
	t.Helper()
	shared := started(t, world)
	for _, c := range mores {
		if !c.when(shared) {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			s := shared
			if c.writes(shared) {
				s = started(t, world)
			}
			c.run(s, t)
		})
	}
}

// written is how many writes there were, 0 where it cannot be told.
func (s *suite) written() int {
	if s.Writes == nil {
		return 0
	}
	return s.Writes()
}
