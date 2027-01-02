package tracker

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// MaxParts is how many tickets one can be split into at once.
const MaxParts = 20

// What becomes of a ticket that is split.
const (
	SplitClose = "close" // it is closed and leads to the parts
	SplitKeep  = "keep"  // it goes on beside them
	SplitHold  = "hold"  // it holds them
)

// Plan changes how tickets hang together: one of Merge, Split and Move.
type Plan struct {
	Merge *Merge `json:"merge,omitempty"`
	Split *Split `json:"split,omitempty"`
	Move  *Move  `json:"move,omitempty"`
	// Confirmed are the keys of tickets that may be changed although somebody works on them: those
	// that Look.Active named.
	Confirmed []string `json:"confirmed,omitempty"`
}

// Merge closes tickets into another one, which takes in what they say.
type Merge struct {
	Keys []string `json:"keys"`
	Into string   `json:"into"`
}

// Split makes new tickets out of one. What a Part does not say it takes from that one.
type Split struct {
	Key      string `json:"key"`
	Original string `json:"original"` // SplitClose, SplitKeep or SplitHold
	Parts    []Part `json:"parts"`
}

// Part is one of the new tickets.
type Part struct {
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
}

// Move puts tickets into an epic in this order, before another one there or at the end. It also
// orders those that are in it already. With To "" it only takes them out.
type Move struct {
	Keys []string `json:"keys"`
	// From is the only epic that they leave, "" for every one that is not finished. The same as To it
	// is a new order, which is no work on the tickets: nobody is asked about those in progress.
	From   string `json:"from,omitempty"`
	To     string `json:"to"`
	Before string `json:"before,omitempty"`
}

// Look is what a Plan would do, or did.
type Look struct {
	// Code is what Apply needs, "" while a problem keeps the plan from being done.
	Code string `json:"code,omitempty"`
	// Done says that it happened.
	Done    bool       `json:"done"`
	Created []Ref      `json:"created"` // with the keys that they get if nobody else makes one before
	Closed  []Replaced `json:"closed"`
	Changed []Touched  `json:"changed"`
	Holders []Held     `json:"holders"` // the epics whose list changes
	// Active are tickets that somebody works on. Apply needs them in Plan.Confirmed.
	Active   []Ref    `json:"active"`
	Notes    []string `json:"notes"`
	Problems []string `json:"problems"`
	// Copy says that the source keeps a copy of the whole board from before.
	Copy bool `json:"copy,omitempty"`
}

// Replaced is a ticket that is closed, and where its work goes on.
type Replaced struct {
	Ref
	By []string `json:"by"`
}

// Held is an epic with the tickets that it holds then, in their order.
type Held struct {
	Ref
	Holds []string `json:"holds"`
}

// Touched is a ticket of which these fields change, by name.
type Touched struct {
	Ref
	Fields []string `json:"fields"`
}

// Restructurer is a Source that can merge, split or order. Nothing changes without Apply, and that
// does only what Look told: with the Code of a board that has changed since, it does nothing and
// gives a new Look.
type Restructurer interface {
	Look(ctx context.Context, board string, p Plan) (Look, error)
	Apply(ctx context.Context, board string, p Plan, code string) (Look, error)
}

func (g Guard) restructurer(ctx context.Context, board string, p Plan) (Restructurer, error) {
	b, err := g.board(ctx, board)
	if err != nil {
		return nil, err
	}
	var can bool
	given := 0
	for _, one := range []struct{ asked, can bool }{{p.Merge != nil, b.Can.Merge}, {p.Split != nil, b.Can.Split}, {p.Move != nil, b.Can.Order}} {
		if one.asked {
			given, can = given+1, one.can
		}
	}
	if given != 1 {
		return nil, Fail(Invalid, "One of merge, split and move has to be given.")
	}
	r, ok := g.Source.(Restructurer)
	if err := offered(b, can && ok); err != nil {
		return nil, err
	}
	return r, p.check()
}

func (p Plan) check() error {
	switch {
	case p.Merge != nil:
		if p.Merge.Into == "" || slices.Contains(p.Merge.Keys, p.Merge.Into) {
			return Fail(Invalid, "Say which ticket stays, and which others go into it.")
		}
		return named(p.Merge.Keys)
	case p.Move != nil:
		if slices.Contains(p.Move.Keys, p.Move.To) {
			return Fail(Invalid, "A ticket cannot hold itself.")
		}
		if p.Move.To == "" && p.Move.Before != "" {
			return Fail(Invalid, "There is no order outside of an epic.")
		}
		if p.Move.To == "" && p.Move.From != "" {
			return Fail(Invalid, "Tickets are taken out of every epic, and not of one.")
		}
		return named(p.Move.Keys)
	}
	s := p.Split
	if s.Key == "" || !slices.Contains([]string{SplitClose, SplitKeep, SplitHold}, s.Original) {
		return Fail(Invalid, "Say which ticket is split, and what becomes of it.")
	}
	if len(s.Parts) == 0 || len(s.Parts) == 1 && s.Original == SplitClose {
		return Fail(Invalid, "A ticket that is closed by the split needs two new ones, and any other at least one.")
	}
	if len(s.Parts) > MaxParts {
		return Fail(Invalid, fmt.Sprintf("A ticket can be split into at most %d.", MaxParts))
	}
	for _, part := range s.Parts {
		if strings.TrimSpace(part.Title) == "" {
			return Fail(Invalid, "Each new ticket needs a title.")
		}
		if err := fits(Field{Name: "Title", Kind: Line}, part.Title); err != nil {
			return err
		}
		if err := prose("The text", part.Text); err != nil {
			return err
		}
	}
	return nil
}

func named(keys []string) error {
	if len(keys) == 0 {
		return Fail(Invalid, "No ticket is named.")
	}
	if len(keys) > MaxChanges {
		return Fail(Invalid, fmt.Sprintf("At most %d tickets can be changed at once.", MaxChanges))
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if key == "" || seen[key] {
			return Fail(Invalid, "Each ticket is named once.")
		}
		seen[key] = true
	}
	return nil
}

// Look is Restructurer.Look for what the board can do.
func (g Guard) Look(ctx context.Context, board string, p Plan) (Look, error) {
	r, err := g.restructurer(ctx, board, p)
	if err != nil {
		return Look{}, err
	}
	out, err := r.Look(ctx, board, p)
	return out, told(err)
}

// Apply is Restructurer.Apply for what the board can do.
func (g Guard) Apply(ctx context.Context, board string, p Plan, code string) (Look, error) {
	r, err := g.restructurer(ctx, board, p)
	if err != nil {
		return Look{}, err
	}
	if code == "" {
		return Look{}, Fail(Invalid, "Look at what would happen first.")
	}
	out, err := r.Apply(ctx, board, p, code)
	return out, told(err)
}
