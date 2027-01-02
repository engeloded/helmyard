package tracker

import "context"

// Query says which tickets of a board are asked for. All but Closed, Text and Fresh needs a board
// with Lists.
type Query struct {
	Text   string `json:"text,omitempty"`   // only those that hold it: each word in the title or the text
	Closed bool   `json:"closed,omitempty"` // closed ones too
	Fresh  bool   `json:"fresh,omitempty"`  // the user asked for a new look
	Mine   bool   `json:"mine,omitempty"`
	// Where holds, by filter, the values of which a ticket has one. "" is "has none".
	Where map[string][]string `json:"where,omitempty"`
	// Every names the filters of Where of which a ticket needs all values.
	Every []string `json:"every,omitempty"`
	Sort  string   `json:"sort,omitempty"` // "" is the board's first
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

// Place is where a ticket stands in the tree or in the order of work.
type Place struct {
	Passed bool `json:"passed,omitempty"` // it is there only for what is below it
	Holds  bool `json:"holds,omitempty"`  // something is below it
	Frees  int  `json:"frees,omitempty"`  // how many wait for it
}

// Lists is how a board's tickets can be asked for. What it does not name is refused.
type Lists struct {
	Mine    string   `json:"mine,omitempty"` // "", "choice", or "always" for a board that is only the user's own
	Filters []Filter `json:"filters"`        // in the page's order
	// Groups are the ids of the filters whose values can be groups. Each is one of Filters, "state"
	// too.
	Groups []string `json:"groups"`
	Sorts  []string `json:"sorts"` // the first is the default
	Tree   bool     `json:"tree,omitempty"`
	// TreeFilters says that Under works together with filters and words.
	TreeFilters bool `json:"tree_filters,omitempty"`
	Order       bool `json:"order,omitempty"` // the view of what can start
}

// Filter is one thing that tickets can be asked for by. Labels with a prefix are the filter
// "labels:PREFIX", with the whole label as the value.
type Filter struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Every bool   `json:"every,omitempty"` // can ask for all of the values
	None  bool   `json:"none,omitempty"`  // can ask for those without a value
	Find  bool   `json:"find,omitempty"`  // values are looked up: see Finder
	// Direct says that it finds direct ones only, as "in a parent" does where what is further below
	// is not found.
	Direct bool `json:"direct,omitempty"`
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
