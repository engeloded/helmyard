package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// inProgress is the status that is meant where a source has several for work that is under way.
const inProgress = "In Progress"

type startedBody struct {
	inProject
	Key string `json:"key"`
}

// startedMove says what became of a ticket when a session was started from it.
type startedMove struct {
	Moved  bool   `json:"moved"`
	Status string `json:"status,omitempty"`
	// Unsure says that no answer came: it may have been moved.
	Unsure bool `json:"unsure,omitempty"`
	// Why is what the user should know about a ticket that could not be moved.
	Why string `json:"why,omitempty"`
}

// taskStarted moves a ticket to In Progress, once the page has started a session from it. With
// start_moves_ticket off in the project it does not even ask the source.
func (s *Server) taskStarted(w http.ResponseWriter, r *http.Request) {
	changeTickets(s, w, r, func(ctx context.Context, p tracker.Project, b startedBody) (any, error) {
		if !s.cfg.Config.Projects[p.Name].Tasks.StartMoves {
			return startedMove{}, nil
		}
		return moveToDoing(ctx, p.Tickets(), b.Board, b.Key)
	})
}

// moveToDoing moves a ticket that waits. One that is under way or closed stays as it is.
func moveToDoing(ctx context.Context, tickets tracker.Source, board, key string) (startedMove, error) {
	ticket, err := tickets.Read(ctx, board, key)
	if err != nil {
		return startedMove{}, err
	}
	if ticket.State != tracker.Todo && ticket.State != tracker.Later {
		return startedMove{}, nil
	}
	to := doingMove(ticket.Moves)
	if to == "" {
		why, err := whyNoMove(ctx, tickets, board)
		return startedMove{Why: why}, err
	}
	value, err := statusValues(ctx, tickets, board)
	if err != nil {
		return startedMove{}, err
	}
	from := cmp.Or(ticket.Seen[tracker.FieldStatus], value(ticket.Status))
	outcomes, err := tickets.Change(ctx, board, []tracker.Change{{Key: ticket.Key, Field: tracker.FieldStatus, From: from, To: value(to)}}, nil)
	if err != nil {
		return startedMove{}, err
	}
	for _, o := range outcomes {
		switch {
		case o.Done:
			return startedMove{Moved: true, Status: to}, nil
		case o.Error != "": // also with a conflict, which then only says what is there
			return startedMove{Unsure: o.Unsure, Why: o.Error}, nil
		case o.Conflict != nil:
			return startedMove{Why: "Somebody else changed its status meanwhile."}, nil
		}
	}
	return startedMove{Why: "Its status was not changed."}, nil
}

// doingMove is the status to move to, "" when none is meant without a doubt. A move that requires
// a value is the user's to make.
func doingMove(moves []tracker.Status) string {
	var doing []string
	for _, m := range moves {
		required := slices.ContainsFunc(m.Asks, func(f tracker.Field) bool { return f.Required })
		if m.State == tracker.Doing && !required && !slices.Contains(doing, m.Name) {
			doing = append(doing, m.Name)
		}
	}
	if i := slices.IndexFunc(doing, func(name string) bool { return strings.EqualFold(name, inProgress) }); i >= 0 {
		return doing[i]
	}
	if len(doing) == 1 {
		return doing[0]
	}
	return ""
}

// statusValues gives what a change says for a status: where the field has Options, the value of the
// one with that name, if one alone has it.
func statusValues(ctx context.Context, tickets tracker.Source, board string) (func(name string) string, error) {
	boards, err := tickets.Boards(ctx)
	if err != nil {
		return nil, err
	}
	var options []tracker.Offer
	for _, b := range boards {
		if f, ok := b.Field(tracker.FieldStatus); ok && b.ID == board {
			options = f.Options
		}
	}
	return func(name string) string {
		var values []string
		for _, o := range options {
			if o.Label == name {
				values = append(values, o.Value)
			}
		}
		if len(values) == 1 {
			return values[0]
		}
		return name
	}, nil
}

func whyNoMove(ctx context.Context, tickets tracker.Source, board string) (string, error) {
	boards, err := tickets.Boards(ctx)
	if err != nil {
		return "", err
	}
	for _, b := range boards {
		if f, ok := b.Field(tracker.FieldStatus); b.ID == board && (!ok || !f.Change) && b.WhyNot != "" {
			return b.WhyNot, nil
		}
	}
	return "It has no one status that means in progress to go to.", nil
}
