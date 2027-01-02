package tracker

import "context"

// Query says which tickets of a board are asked for. All but Closed, Text and Fresh needs a board
// with Lists.
type Query struct {
	Text   string `json:"text,omitempty"`   // only those that hold it: each word in the title or the text
	Closed bool   `json:"closed,omitempty"` // closed ones too
	Fresh  bool   `json:"fresh,omitempty"`  // the user asked for a new look
	// Hidden asks for the tickets of hidden types too. A key that is asked for, in Only or as the
	// whole Text, finds such a ticket without it.
	Hidden bool `json:"hidden,omitempty"`
	// Where holds, by filter, the values of which a ticket has one. "" is "has none".
	Where map[string][]string `json:"where,omitempty"`
	// Not holds, by filter, values that a ticket has none of. One without a value stays, unless ""
	// is named: that is "has a value".
	Not map[string][]string `json:"not,omitempty"`
	// Between holds, by a filter of dates or numbers, the ends of what a ticket's value is in.
	Between map[string]Range `json:"between,omitempty"`
	// Every names the filters of Where of which a ticket needs all values.
	Every []string `json:"every,omitempty"`
	Sort  string   `json:"sort,omitempty"` // "" is the board's first
	Flip  bool     `json:"flip,omitempty"` // the sort turned round, where it allows that
	// Raw is a condition in the source's own search language. It is joined with the board's borders
	// and never widens them.
	Raw string `json:"raw,omitempty"`
	// Under asks for one level of the tree: what is in this ticket, "" for the top.
	Under *string  `json:"under,omitempty"`
	Only  []string `json:"only,omitempty"` // just these keys, at most MaxOnly
	// Busy are the keys that have a session. The daemon sets them, and a cursor never holds them.
	Busy []string `json:"-"`
	// After is where the page before ended: its Listing.Next, which the daemon has opened.
	After string `json:"after,omitempty"`
	// Limit is the most that a page has, 1 to MaxPage. 0 is for Guard alone: all that the source
	// holds in memory.
	Limit int `json:"limit,omitempty"`
}

// The bounds of a Query.
const (
	MaxPage = 100
	MaxOnly = 100
)

// Range is what lies between two ends, both included. One of them can be empty. A date is a whole
// day in the time zone that the source uses for the login.
type Range struct {
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// Place is where a ticket stands in the tree or in the order of work.
type Place struct {
	Passed bool `json:"passed,omitempty"` // it is there only for what is below it
	Holds  bool `json:"holds,omitempty"`  // something is below it
	Frees  int  `json:"frees,omitempty"`  // how many wait for it
}

// Lists is how a board's tickets can be asked for. What it does not name is refused. The source
// says which filters and sorts there are, under its own names.
type Lists struct {
	// Own says that the board is the user's own query, such as "My tickets": no filter on the login
	// is then set in advance.
	Own     bool     `json:"own,omitempty"`
	Filters []Filter `json:"filters"` // in the page's order
	// MoreFilters says that further filters are looked up by name: see FilterFinder.
	MoreFilters bool `json:"more_filters,omitempty"`
	// Groups are the ids of the filters whose values can be groups. Each is one of Filters, "state"
	// too.
	Groups []string `json:"groups"`
	Sorts  []SortBy `json:"sorts"` // the first is the default
	// Raw is the name of the source's search language, such as "JQL", where Query.Raw is taken.
	Raw  string `json:"raw,omitempty"`
	Tree bool   `json:"tree,omitempty"`
	// TreeFilters says that Under works together with filters and words.
	TreeFilters bool `json:"tree_filters,omitempty"`
	Order       bool `json:"order,omitempty"` // the view of what can start
}

// SortBy is one order of a list. The ids of docs/tasks-contract.md mean the same everywhere, and a
// source can have others of its own.
type SortBy struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Flip bool   `json:"flip,omitempty"` // Query.Flip turns it round
}

// Filter is one thing that tickets can be asked for by. Labels with a prefix are the filter
// "labels:PREFIX", with the whole label as the value.
type Filter struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is the shape of its values, "" for a Choice. Query.Between needs Date or Number.
	Kind Kind `json:"kind,omitempty"`
	// Main stands on the page at once, and the others are added when wanted.
	Main bool `json:"main,omitempty"`
	// Me is the value that means this login, where the filter has people and the source knows it.
	Me    string `json:"me,omitempty"`
	Every bool   `json:"every,omitempty"` // can ask for all of the values
	None  bool   `json:"none,omitempty"`  // can ask for those without a value, and for those with one
	Find  bool   `json:"find,omitempty"`  // values are looked up: see Finder
	// Direct says that it finds direct ones only, as "in a parent" does where what is further below
	// is not found.
	Direct bool `json:"direct,omitempty"`
}

// FilterFinder is a Source with more filters than a board can name: Lists.MoreFilters. It returns
// those whose name holds the text, and the one whose ID the text is, which comes first.
type FilterFinder interface {
	FindFilters(ctx context.Context, board, text string) ([]Filter, error)
}

// Group is one of the parts of a list, which a further filter gives.
type Group struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	State State  `json:"state,omitempty"`
	Count *int   `json:"count,omitempty"` // nil where nobody counts
}

// Grouper is a Source that tells the groups of a list, in the order of their meaning. by is one of
// Lists.Groups.
type Grouper interface {
	Groups(ctx context.Context, board string, q Query, by string) ([]Group, error)
}
