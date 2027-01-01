package jiracloud

import (
	"context"
	"slices"

	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// answers is what Jira says of one ticket and what hangs on it.
type answers struct {
	full             jira.Full
	members, parents []jira.Issue
	moves            []jira.Move
	editable         []string
	notes            []jira.Note
	more, canComment bool
}

func (s *Source) ask(ctx context.Context, key string) (a answers, err error) {
	err = s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		if a.full, err = c.Read(ctx, login, key); err != nil {
			return err
		}
		if a.notes, a.more, err = c.Notes(ctx, login, a.full.Key); err != nil {
			return err
		}
		if a.members, _, err = c.Search(ctx, login, `parent = "`+a.full.Key+`" ORDER BY created ASC`); err != nil {
			return err
		}
		if a.full.Parent != "" {
			if a.parents, err = c.Fetch(ctx, login, []string{a.full.Parent}); err != nil {
				return err
			}
		}
		if s.Write {
			if a.moves, err = c.Moves(ctx, login, a.full.Key); err == nil {
				a.editable, err = c.Editable(ctx, login, a.full.Key)
			}
			if err == nil {
				a.canComment, err = c.CanComment(ctx, login, a.full.Key)
			}
		}
		return err
	})
	return a, err
}

// Read asks for the ticket, what it holds and where it can go.
func (s *Source) Read(ctx context.Context, board, key string) (tracker.Detail, error) {
	if err := on(board, key); err != nil {
		return tracker.Detail{}, err
	}
	a, err := s.ask(ctx, key)
	if err != nil {
		return tracker.Detail{}, problem(err)
	}
	full := a.full
	d := tracker.Detail{
		Ticket: s.ticket(full.Issue), Text: markdown(full.Description), Members: []tracker.Ref{}, DependsOn: []tracker.Ref{}, Blocks: []tracker.Ref{},
		ReplacedBy: []tracker.Ref{}, Moves: []tracker.Status{}, Comments: []tracker.Comment{}, MoreComments: a.more, CanComment: a.canComment, Editable: []string{},
	}
	for _, i := range a.members {
		d.Members = append(d.Members, s.ref(i))
	}
	if len(a.parents) == 1 {
		epic := s.ref(a.parents[0])
		d.Epic = &epic
	}
	for _, l := range full.Links {
		if l.Blocks {
			d.Blocks = append(d.Blocks, s.linked(l))
		} else {
			d.DependsOn = append(d.DependsOn, s.linked(l))
		}
	}
	for _, move := range a.moves {
		to := tracker.Status{Name: move.To, State: stateOf(move.Category)}
		if !move.Asks && to.Name != full.Status && !slices.Contains(d.Moves, to) {
			d.Moves = append(d.Moves, to)
		}
	}
	for _, field := range []string{tracker.FieldTitle, tracker.FieldPriority, tracker.FieldLabels} {
		if slices.Contains(a.editable, inJira[field]) && (field != tracker.FieldTitle || tracker.Editable(full.Summary)) {
			d.Editable = append(d.Editable, field)
		}
	}
	if full.Summary != d.Title {
		d.Exact = map[string]string{tracker.FieldTitle: full.Summary}
	}
	if len(d.Moves) > 0 {
		d.Editable = append(d.Editable, tracker.FieldStatus)
	}
	for _, note := range a.notes {
		d.Comments = append(d.Comments, tracker.Comment{ID: note.ID, Author: note.Author, At: when(note.Created), Text: markdown(note.Body)})
	}
	d.MarkAway(func(key string) bool { return on(board, key) == nil })
	return d, nil
}

// History is Jira's changelog.
func (s *Source) History(ctx context.Context, board, key string) (tracker.History, error) {
	if err := on(board, key); err != nil {
		return tracker.History{}, err
	}
	out := tracker.History{Events: []tracker.Event{}}
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) error {
		steps, more, err := c.Changelog(ctx, login, key)
		out.Truncated = more
		for _, step := range slices.Backward(steps) {
			for _, item := range step.Items {
				e := tracker.Event{At: when(step.Created), Who: step.Author, What: tracker.Clean(item.Field, tracker.MaxWord)}
				if item.Field == "description" {
					e.Quiet = true
				} else {
					e.From, e.To = tracker.Clean(item.From, tracker.MaxTitle), tracker.Clean(item.To, tracker.MaxTitle)
				}
				if e.What == "summary" {
					e.What = "Title"
				}
				out.Events = append(out.Events, e)
			}
		}
		return err
	})
	return out, problem(err)
}
