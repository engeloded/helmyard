package jiracloud

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// Boards are the user's own tickets and the projects of the configuration. Jira is asked about
// the projects in the background, and waited for only a moment if nothing is known of them: the
// user's own tickets are there without an answer.
func (s *Source) Boards(ctx context.Context) ([]tracker.Board, error) {
	s.mu.Lock()
	keep := boardsKeep
	if !s.complete {
		keep = boardsAgain
	}
	if s.reading == nil && (s.tried.IsZero() || time.Since(s.tried) >= keep) {
		s.reading, s.tried = make(chan struct{}), time.Now()
		go s.renew(context.WithoutCancel(ctx), s.reading)
	}
	kept, reading := s.boards, s.reading
	s.mu.Unlock()
	if kept == nil && reading != nil && len(s.Projects) > 0 {
		timer := time.NewTimer(boardsWait)
		defer timer.Stop()
		select {
		case <-reading:
		case <-timer.C:
		case <-ctx.Done():
		}
		s.mu.Lock()
		kept = s.boards
		s.mu.Unlock()
	}
	out := []tracker.Board{s.own()}
	if kept != nil {
		return append(out, kept...), nil
	}
	for _, key := range s.Projects {
		b := s.board(key, key, jira.Project{}, false)
		b.Problem = notYet
		out = append(out, b)
	}
	return out, nil
}

func (s *Source) renew(ctx context.Context, done chan struct{}) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(s.roundFor, time.Minute))
	defer cancel()
	s.mu.Lock()
	before := s.boards
	s.mu.Unlock()
	boards, complete := s.readBoards(ctx, before)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boards, s.complete, s.renewed, s.reading = boards, complete, time.Now().UTC(), nil
	close(done)
}

// readBoards asks for the projects. What fails is as it was before, or says why. With many of them the
// time may not be enough: the next round begins with those that are missing.
func (s *Source) readBoards(ctx context.Context, before []tracker.Board) (out []tracker.Board, complete bool) {
	var priorities []string
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		priorities, err = c.Priorities(ctx, login)
		return err
	})
	s.mu.Lock()
	if err == nil {
		s.priorities = priorities
	}
	if s.read == nil {
		s.read, s.lacks = map[string]time.Time{}, map[string]map[string][]string{}
	}
	round, read := s.tried, maps.Clone(s.read)
	s.mu.Unlock()
	complete = err == nil
	if !stops(err) {
		err = nil // an error of the priorities alone says nothing of the projects
	}
	boards := map[string]tracker.Board{}
	// Those that were read the longest ago come first, and one read lately is left as it is.
	order := slices.Clone(s.Projects)
	slices.SortStableFunc(order, func(a, b string) int { return read[a].Compare(read[b]) })
	for _, key := range order {
		i := slices.IndexFunc(before, func(b tracker.Board) bool { return b.ID == key })
		if at := read[key]; i >= 0 && !at.IsZero() && round.Sub(at) < boardsKeep {
			continue
		}
		if ctx.Err() != nil {
			complete = false
			break
		}
		var p jira.Project
		failure := err
		if failure == nil {
			failure = s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
				p, err = c.Project(ctx, login, key, s.Write)
				return err
			})
		}
		if failure == nil {
			boards[key] = s.board(key, p.Name, p, false)
			s.mu.Lock()
			s.read[key] = round
			s.lacks[key] = p.Lacks
			s.mu.Unlock()
			continue
		}
		complete = false
		if ctx.Err() != nil {
			break // the time of this round is over, which says nothing of the project
		}
		if stops(failure) {
			err = failure
		}
		failed := tracker.As(problem(failure))
		if i < 0 || before[i].Problem != "" || failed.Reason == tracker.NotFound {
			b := s.board(key, key, jira.Project{}, false)
			b.Problem = failed.Message
			if failed.Reason == tracker.NotFound {
				b.Problem = "Jira has no such project, or your login may not see it."
			}
			boards[key] = b
		}
	}
	out = []tracker.Board{}
	for _, key := range s.Projects {
		if b, ok := boards[key]; ok {
			out = append(out, b)
		} else if i := slices.IndexFunc(before, func(b tracker.Board) bool { return b.ID == key }); i >= 0 {
			out = append(out, before[i])
		} else {
			b := s.board(key, key, jira.Project{}, false)
			b.Problem = notYet
			out = append(out, b)
		}
	}
	return out, complete
}

const notYet = "Jira has not answered yet. This is tried again."

// stops says whether the error is one that the next request would meet too: of the login, of a limit
// or of the connection.
func stops(err error) bool {
	if err == nil {
		return false
	}
	var e *jira.Error
	return errors.As(err, &e) && slices.Contains([]jira.Reason{jira.ReasonToken, jira.ReasonAuth, jira.ReasonRateLimited, jira.ReasonUnreachable, jira.ReasonTimeout}, e.Reason)
}

func (s *Source) board(id, name string, p jira.Project, own bool) tracker.Board {
	s.mu.Lock()
	priorities := slices.Clone(s.priorities)
	s.mu.Unlock()
	if priorities == nil {
		priorities = []string{}
	}
	if name == "" {
		name = id
	}
	edit, move := s.Write && (own || p.Edit), s.Write && (own || p.Move)
	b := tracker.Board{ID: id, Name: name, Parent: "Epic", Statuses: []tracker.Status{}, Can: tracker.Can{
		Comments: true, Comment: s.Write && (own || p.Comment), History: true, Create: s.Write && p.Create && len(p.Types) > 0,
		// The user's own query says which tickets these are, so nothing can be added to it.
		Closed: !own, Search: !own,
	}}
	statuses := []string{}
	for _, status := range p.Statuses {
		b.Statuses = append(b.Statuses, tracker.Status{Name: status.Name, State: stateOf(status.Category)})
		statuses = append(statuses, status.Name)
	}
	types := p.Types
	if types == nil {
		types = []string{}
	}
	// The form is the same for every type, so a field is offered if one of them has it.
	offered := func(id string) bool {
		return len(types) == 0 || slices.ContainsFunc(types, func(t string) bool { return !slices.Contains(p.Lacks[t], id) })
	}
	b.Fields = []tracker.Field{
		{ID: tracker.FieldTitle, Name: "Title", Kind: tracker.Line, Values: []string{}, Change: edit, New: true, Required: true},
		{ID: tracker.FieldType, Name: "Type", Kind: tracker.Choice, Values: types, New: true, Required: true},
		{ID: tracker.FieldStatus, Name: "Status", Kind: tracker.Choice, Values: statuses, Change: move, Bulk: move},
		{ID: tracker.FieldPriority, Name: "Priority", Kind: tracker.Choice, Values: priorities, Change: edit, Bulk: edit, New: offered("priority")},
		{ID: tracker.FieldLabels, Name: "Labels", Kind: tracker.List, Values: []string{}, Change: edit, Bulk: edit, New: offered("labels")},
		{ID: tracker.FieldPeople, Name: "Assignee", Kind: tracker.List, Values: []string{}},
		{ID: tracker.FieldText, Name: "Description", Kind: tracker.Text, Values: []string{}, New: offered("description")},
	}
	if edit || move {
		b.Can.Bulk = tracker.Each
	}
	switch {
	case !s.Write:
		b.WhyNot = readOnly
	case !own && !p.Edit:
		b.WhyNot = "Your login may not change tickets in this project."
	}
	if p.MoreTypes {
		// A list of a board has no mark that it is cut short, so it is said here.
		b.WhyNot = strings.TrimSpace(b.WhyNot + " Not every ticket type is offered for a new ticket: make one of another type in Jira.")
	}
	return b
}

// own is the board of the user's tickets, with the statuses that they have now.
func (s *Source) own() tracker.Board {
	b := s.board(mine, "My tickets", jira.Project{}, true)
	state := s.Cache.State()
	names := []string{}
	for _, key := range state.Mine {
		issue := state.Issues[key]
		if issue.Status != "" && !slices.Contains(names, issue.Status) {
			names = append(names, issue.Status)
			b.Statuses = append(b.Statuses, tracker.Status{Name: issue.Status, State: stateOf(issue.StatusCategory)})
		}
	}
	for i := range b.Fields {
		if b.Fields[i].ID == tracker.FieldStatus {
			b.Fields[i].Values = names
		}
	}
	return b
}
