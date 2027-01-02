package github

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// offers are the values that a repository has for its issues. across is a board of several.
type offers struct {
	labels, people, milestones []string
	across                     bool
	cut                        bool // there are more milestones than are listed
}

// fields are those of a board where the login can change some issue, and where manage says that it
// can change all of them, with their labels, people, milestone and relations.
func fields(o offers, change, manage bool) []tracker.Field {
	labels, people := append([]string{}, o.labels...), append([]string{}, o.people...)
	// On a board of several repositories each has milestones of its own: the title is looked up there.
	milestone := tracker.Field{ID: fieldMilestone, Name: nameMilestone, Kind: tracker.Line, Values: []string{}, Change: manage}
	if !o.across {
		milestone.Kind, milestone.Values, milestone.Bulk, milestone.New = tracker.Choice, append([]string{""}, o.milestones...), manage, manage // "" is none
	}
	if o.cut { // a choice of these alone would refuse the others: the title is looked up
		milestone.Kind, milestone.Values = tracker.Line, o.milestones
	}
	return []tracker.Field{
		{ID: tracker.FieldTitle, Name: "Title", Kind: tracker.Line, Values: []string{}, Change: change, New: true, Required: true},
		{ID: tracker.FieldStatus, Name: "Status", Kind: tracker.Choice, Values: []string{open, completed, notPlanned}, Change: change, Bulk: manage},
		{ID: tracker.FieldLabels, Name: "Labels", Kind: tracker.List, Values: labels, Change: manage, Bulk: manage, New: manage},
		{ID: tracker.FieldPeople, Name: "Assignees", Kind: tracker.List, Values: people, Change: manage, Bulk: manage, New: manage},
		milestone,
		{ID: tracker.FieldParent, Name: nameParent, Kind: tracker.Line, Values: []string{}, Change: manage, New: manage},
		{ID: tracker.FieldMembers, Name: nameMembers, Kind: tracker.Tickets, Values: []string{}, Change: manage},
		{ID: tracker.FieldDepends, Name: nameDepends, Kind: tracker.Tickets, Values: []string{}, Change: manage},
		{ID: tracker.FieldText, Name: "Description", Kind: tracker.Text, Values: []string{}, Change: change, New: true},
	}
}

// Boards are the user's own issues and the repositories of the configuration. What the login may do
// in a repository is asked for now and then.
func (s *Source) Boards(ctx context.Context) ([]tracker.Board, error) {
	s.mu.Lock()
	kept := s.boards
	fresh := time.Since(s.since) < boardsKeep
	s.mu.Unlock()
	if kept != nil && fresh {
		return kept, nil
	}
	out := []tracker.Board{s.board(mine, "My issues", offers{across: true}, true, true)}
	sure := true
	if len(s.Repos) > 0 {
		var found []tracker.Board
		var err error
		found, sure, err = s.repositories(ctx, kept)
		if err != nil {
			if kept != nil {
				s.mu.Lock()
				s.since = time.Now().Add(boardsWait - boardsKeep)
				s.mu.Unlock()
				return kept, nil // what was true a while ago is better than no page
			}
			for _, repo := range s.Repos {
				b := s.board(repo, repo, offers{}, false, false)
				b.Problem = tracker.As(err).Message
				out = append(out, b)
			}
			return out, nil // not kept: the next look asks again
		}
		out = append(out, found...)
		out[0].WhyNot = strings.TrimSpace(out[0].WhyNot + s.missing())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boards, s.since = out, time.Now()
	if !sure {
		s.since = time.Time{} // the next look asks again
	}
	return out, nil
}

// follow notes what GitHub calls the repository now, and returns the error if that is another name.
func (s *Source) follow(repo, called string) error {
	moved := stays(repo, called)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.renamed, strings.ToLower(repo))
	if moved != nil && called != "" {
		if s.renamed == nil {
			s.renamed = map[string]string{}
		}
		s.renamed[strings.ToLower(repo)] = tracker.Clean(called, tracker.MaxWord)
	}
	return moved
}

// missing says which repositories "My issues" cannot show.
func (s *Source) missing() (out string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, repo := range s.Repos {
		if now := s.renamed[strings.ToLower(repo)]; now != "" {
			out += fmt.Sprintf(" Issues of %s are missing here: GitHub now calls it %s.", repo, now)
		}
	}
	return out
}

func (s *Source) board(id, name string, o offers, change, manage bool) tracker.Board {
	change, manage = s.Write && change, s.Write && manage
	b := tracker.Board{ID: id, Name: name, Parent: "Parent issue", Statuses: statuses, Fields: fields(o, change, manage),
		Can: tracker.Can{Comments: true, History: true, Closed: true, Search: true, Comment: s.Write, Create: s.Write && id != mine}}
	if manage {
		b.Can.Bulk = tracker.Each
	}
	if !s.Write {
		b.WhyNot = readOnly
	}
	return b
}

// repositories asks for the boards. One that GitHub failed to tell of is as it was before, and sure
// is false then.
func (s *Source) repositories(ctx context.Context, before []tracker.Board) (out []tracker.Board, sure bool, err error) {
	type repository struct {
		Name       string `json:"nameWithOwner"`
		Permission string `json:"viewerPermission"`
		HasIssues  bool   `json:"hasIssuesEnabled"`
		Archived   bool   `json:"isArchived"`
		Labels     names  `json:"labels"`
		People     struct {
			Nodes []actor `json:"nodes"`
		} `json:"assignableUsers"`
		Milestones struct {
			Total int         `json:"totalCount"`
			Nodes []milestone `json:"nodes"`
		} `json:"milestones"`
	}
	query, variables := aliased(s.Repos, func(string) string {
		return `nameWithOwner viewerPermission hasIssuesEnabled isArchived labels(first:100,orderBy:{field:NAME,direction:ASC}){nodes{name}} assignableUsers(first:100){nodes{login}} milestones(first:100,states:OPEN){totalCount nodes{title}}`
	})
	var found map[string]*repository
	errs, err := s.Client.look(ctx, query, variables, &found)
	if err != nil {
		return nil, false, err
	}
	failed := failure(errs)
	for i, repo := range s.Repos {
		r := found[alias(i)]
		if r == nil {
			if at := slices.IndexFunc(before, func(b tracker.Board) bool { return b.ID == repo }); at >= 0 && failed != nil {
				out = append(out, before[at])
				continue
			}
			b := s.board(repo, repo, offers{}, false, false)
			if failed != nil {
				b.Problem = messageOwn
				out = append(out, b)
				continue
			}
			b.Problem = messageNoRepo
			if err := s.Client.locked(under(errs, alias(i))); err != nil {
				b.Problem = tracker.As(err).Message
			}
			out = append(out, b)
			continue
		}
		var people []string
		for _, who := range r.People.Nodes {
			people = append(people, who.name())
		}
		var milestones []string
		for _, m := range r.Milestones.Nodes {
			if m.Title != "" && tracker.Clean(m.Title, tracker.MaxTitle) == m.Title { // one that is shown as it is
				milestones = append(milestones, m.Title)
			}
		}
		moved := s.follow(repo, r.Name)
		may := canTriage(r.Permission)
		b := s.board(repo, repo, offers{labels: tracker.Plain(r.Labels.raw()), people: people, milestones: milestones, cut: r.Milestones.Total > len(r.Milestones.Nodes)}, !r.Archived, may && !r.Archived)
		switch {
		case moved != nil:
			// A search does not follow the new name, so the board would look empty.
			b.Can.Create, b.Can.Comment, b.Can.Bulk, b.Problem = false, false, "", tracker.As(moved).Message
		case !r.HasIssues:
			b.Problem = "Issues are turned off in this repository."
		case r.Archived:
			b.Can.Create, b.Can.Comment, b.WhyNot = false, false, "This repository is archived."
		case s.Write && !may:
			b.WhyNot = "Your login may read and comment here, and change only issues of its own."
		}
		out = append(out, b)
	}
	return out, failed == nil, nil
}
