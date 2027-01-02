package tracker

import "context"

// Offer is one value that can be chosen: what a change gives, and what the user reads.
type Offer struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count *int   `json:"count,omitempty"` // of tickets that have it, where somebody counted
}

// Form is what a new ticket of one type is given.
type Form struct {
	Fields []Field `json:"fields"`
	// Blocked names the required fields that cannot be given here.
	Blocked []string `json:"blocked,omitempty"`
	// Problem says why a ticket of this type cannot be made here, and URL leads to where it can.
	Problem string `json:"problem,omitempty"`
	URL     string `json:"url,omitempty"`
}

// FormGiver is a Source whose types of tickets have forms of their own. Without it a new ticket has
// the board's fields with New.
type FormGiver interface {
	Form(ctx context.Context, board, kind string) (Form, error)
}

// At says what a value is looked up for.
type At struct {
	Key  string `json:"key,omitempty"`  // a ticket that is changed
	Type string `json:"type,omitempty"` // of a new ticket
	Move string `json:"move,omitempty"` // Status.Move
	// Filter asks for the values that tickets have, to list them by one.
	Filter bool `json:"filter,omitempty"`
}

// Finder is a Source that looks values up: for the fields and filters with Find. It offers nothing
// of outside the project's boards.
type Finder interface {
	Find(ctx context.Context, board, field, text string, at At) ([]Offer, error)
}

// MaxOffers is how many values one look can give.
const MaxOffers = 20
