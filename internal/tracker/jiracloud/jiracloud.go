// Package jiracloud is the adapter for Jira Cloud. The cache of the package jira keeps the user's
// own tickets and the login; everything else is asked for when a page wants it.
package jiracloud

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/tracker"
)

const (
	mine       = "mine"
	boardsKeep = 10 * time.Minute
	// boardsAgain is how soon projects are asked about again that Jira did not tell of.
	boardsAgain = 30 * time.Second
	boardsWait  = 3 * time.Second
	epicLevel   = 1
)

var projectShape = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,99}$`)

// ValidProject reports that the text has the shape of a project's key.
func ValidProject(key string) bool { return projectShape.MatchString(key) }

// Source is one site of Jira Cloud.
type Source struct {
	Cache *jira.Cache
	// Site is where the pages of tickets are.
	Site string
	// Projects are the boards beside "My tickets", by their keys.
	Projects []string
	// Only says that tickets of other projects of Jira are none of this source.
	Only bool
	// Write lets the user change tickets.
	Write bool

	shelf      tracker.Shelf
	mu         sync.Mutex
	boards     []tracker.Board // of the projects, nil before the first answer
	priorities []string
	// read is when each project was last read, by the start of that round.
	read map[string]time.Time
	// lacks are, by project and type, the fields that a new ticket has not.
	lacks map[string]map[string][]string
	// roundFor is set by tests only: how long a round of reading the projects may take.
	roundFor time.Duration
	reading  chan struct{} // closed when what is asked for is there, nil if nothing is
	complete bool
	tried    time.Time
	renewed  time.Time
}

// About names the source.
func (s *Source) About() tracker.About {
	return tracker.About{ID: "jira", Name: "Jira", Note: s.Site}
}

// Changed moves whenever a list may have changed.
func (s *Source) Changed() time.Time {
	at := s.Cache.State().ChangedAt
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, other := range []time.Time{s.shelf.Changed(), s.renewed} {
		if other.After(at) {
			at = other
		}
	}
	return at
}

const readOnly = "Tickets can only be read here. To change them, set write: true in the tasks of this project in the configuration."

// problem says in the contract's words why Jira did not do it.
func problem(err error) error {
	if err == nil {
		return nil
	}
	var e *jira.Error
	if !errors.As(err, &e) {
		return err
	}
	reasons := map[jira.Reason]tracker.Reason{
		jira.ReasonToken: tracker.Login, jira.ReasonAuth: tracker.Login, jira.ReasonForbidden: tracker.Forbidden, jira.ReasonScope: tracker.Forbidden, jira.ReasonBadQuery: tracker.Invalid,
		jira.ReasonRateLimited: tracker.Limited, jira.ReasonUnreachable: tracker.Unreachable, jira.ReasonTimeout: tracker.Timeout,
	}
	out := &tracker.Error{Reason: tracker.Broken, Message: e.Message(), Wait: e.RetryAfter}
	if reason, ok := reasons[e.Reason]; ok {
		out.Reason = reason
	}
	switch {
	case e.Status() == http.StatusNotFound:
		out.Reason, out.Message = tracker.NotFound, "Jira has no such ticket, or your login may not see it."
	case e.Status() == http.StatusBadRequest:
		out.Reason, out.Message = tracker.Invalid, "Jira refused these values."
	case e.Reason == jira.ReasonForbidden:
		out.Message = "Jira does not allow your login to do this."
	}
	return out
}

// sent is problem for a change, which may have arrived although no answer came.
func sent(err error) error {
	err = problem(err)
	var e *tracker.Error
	if errors.As(err, &e) && slices.Contains([]tracker.Reason{tracker.Timeout, tracker.Unreachable, tracker.Broken}, e.Reason) {
		unsure := *e
		unsure.Unsure = true
		return &unsure
	}
	return err
}

// when is Jira's time in the form that every browser reads.
func when(text string) string {
	at, err := time.Parse("2006-01-02T15:04:05.999-0700", text)
	if err != nil {
		return text
	}
	return at.UTC().Format(time.RFC3339)
}

func stateOf(category string) tracker.State {
	switch category {
	case "done":
		return tracker.Done
	case "indeterminate":
		return tracker.Doing
	}
	return tracker.Todo
}

func (s *Source) url(key string) string { return strings.TrimRight(s.Site, "/") + "/browse/" + key }

func (s *Source) ticket(i jira.Issue) tracker.Ticket {
	t := tracker.Ticket{
		Key: i.Key, URL: s.url(i.Key), Title: i.Title, Type: i.Type, IsEpic: i.Level >= epicLevel, Status: i.Status, State: stateOf(i.StatusCategory),
		Labels: []string{}, People: []string{}, Parent: i.Parent, BlockedBy: []tracker.Ref{}, Created: when(i.Created), Updated: when(i.Updated),
	}
	if i.Labels != nil {
		t.Labels = i.Labels
	}
	if i.LabelNames != nil {
		t.Names = map[string]map[string]string{tracker.FieldLabels: i.LabelNames}
	}
	if i.MoreLabels {
		t.More = append(t.More, tracker.FieldLabels)
	}
	for field, seen := range map[string]string{tracker.FieldTitle: i.Seen, tracker.FieldStatus: i.StatusSeen, tracker.FieldPriority: i.PrioritySeen} {
		if seen == "" {
			continue
		}
		if t.Seen == nil {
			t.Seen = map[string]string{}
		}
		t.Seen[field] = seen
	}
	if i.Assignee != "" {
		t.People = append(t.People, i.Assignee)
	}
	if i.Priority != "" {
		s.mu.Lock()
		rank := slices.Index(s.priorities, i.Priority)
		s.mu.Unlock()
		if rank < 0 {
			rank = 99 // not known yet
		}
		t.Priority = &tracker.Priority{Name: i.Priority, Rank: rank}
	}
	moreLinks := i.MoreLinks
	for _, link := range i.Links {
		if link.Blocks || stateOf(link.StatusCategory).Closed() {
			continue
		}
		if !s.has(link.Key) {
			moreLinks = true // it blocks, but is none of the project's tickets
		} else {
			t.BlockedBy = append(t.BlockedBy, s.linked(link))
		}
	}
	if moreLinks {
		t.More = append(t.More, tracker.FieldDepends)
	}
	return t
}

// words keeps of a search what no query language gives a meaning to.
func words(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// List gives the user's own tickets out of the cache, and asks for those of a project.
func (s *Source) List(ctx context.Context, board string, q tracker.Query) (tracker.Listing, error) {
	if board == mine {
		return s.listOwn(q), nil
	}
	if !ValidProject(board) {
		return tracker.Listing{}, tracker.Fail(tracker.NotFound, "There is no such board.")
	}
	jql := `project = "` + board + `"`
	if !q.Closed {
		jql += " AND statusCategory != Done"
	}
	if q.Text != "" {
		text := words(q.Text)
		if text == "" {
			return tracker.Listing{Items: []tracker.Ticket{}}, nil
		}
		jql += ` AND text ~ "` + text + `"`
	}
	jql += " ORDER BY updated DESC"
	return s.shelf.Get(ctx, jql, q.Fresh, func(ctx context.Context) ([]tracker.Ticket, bool, error) {
		out, truncated := []tracker.Ticket{}, false
		err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) error {
			found, more, err := c.Search(ctx, login, jql)
			truncated = more
			for _, issue := range found {
				t := s.ticket(issue)
				t.MarkAway(func(key string) bool { return s.on(board, key) == nil })
				out = append(out, t)
			}
			if err == nil && len(found) == 0 {
				err = c.Myself(ctx, login) // a login that ran out gets an empty list and no error
			}
			return err
		})
		return out, truncated, problem(err)
	})
}

// listOwn is my tickets, and the epics and tickets that the cache knows beside them.
func (s *Source) listOwn(q tracker.Query) tracker.Listing {
	if q.Fresh {
		s.Cache.Retry()
	} else {
		s.Cache.Open()
	}
	state := s.Cache.State()
	out := tracker.Listing{Items: []tracker.Ticket{}, Truncated: state.Truncated, Loading: state.Refreshing}
	if at := state.FetchedAt; !at.IsZero() {
		out.FetchedAt = &at
	}
	if p := state.Problem; p != nil {
		e := tracker.As(problem(&jira.Error{Reason: p.Reason}))
		since := p.Since
		out.Problem = &tracker.Problem{Reason: e.Reason, Message: p.Message, Since: &since, RetryAt: p.RetryAt}
	}
	add := func(key string) {
		issue, ok := state.Issues[key]
		if !ok || !s.has(key) || slices.ContainsFunc(out.Items, func(t tracker.Ticket) bool { return t.Key == key }) {
			return
		}
		t := s.ticket(issue)
		out.Items = append(out.Items, t)
	}
	for _, key := range state.Mine {
		add(key)
	}
	// What holds them, up to the top: each can add the next.
	for i := 0; i < len(out.Items); i++ {
		add(out.Items[i].Parent)
	}
	return out
}

// linked names another ticket. Of one that is none of the project only the key is told.
func (s *Source) linked(l jira.Link) tracker.Ref {
	if !s.has(l.Key) {
		return tracker.Ref{Key: l.Key, URL: s.url(l.Key)}
	}
	return tracker.Ref{Key: l.Key, Title: l.Title, Status: l.Status, State: stateOf(l.StatusCategory), URL: s.url(l.Key)}
}

func (s *Source) ref(i jira.Issue) tracker.Ref {
	return tracker.Ref{Key: i.Key, Title: i.Title, Status: i.Status, State: stateOf(i.StatusCategory), URL: s.url(i.Key)}
}

// has reports that the ticket is one of the project.
func (s *Source) has(key string) bool {
	return !s.Only || slices.ContainsFunc(s.Projects, func(project string) bool { return strings.HasPrefix(key, project+"-") })
}

// within holds a query to the tickets of the project.
func (s *Source) within(jql string) string {
	if !s.Only {
		return jql
	}
	return `project in ("` + strings.Join(s.Projects, `", "`) + `") AND ` + jql
}

func valid(key string) error {
	if !jira.ValidKey(key) {
		return tracker.Fail(tracker.NotFound, "That is no ticket's key.")
	}
	return nil
}

func (s *Source) on(board, key string) error {
	if err := valid(key); err != nil {
		return err
	}
	if !s.has(key) {
		return tracker.Fail(tracker.NotFound, "That ticket is in none of the Jira projects of this project.")
	}
	if board != mine && !strings.HasPrefix(key, board+"-") {
		return tracker.Fail(tracker.NotFound, "That ticket is not on this board.")
	}
	return nil
}

// Home is what the cache knows of a session's ticket. A key is the same ticket on every board.
func (s *Source) Home(_, key, _ string) (tracker.Home, bool) {
	if !s.has(key) {
		return tracker.Home{}, false
	}
	state := s.Cache.State()
	issue, ok := state.Issues[key]
	if !ok {
		return tracker.Home{Board: mine, Ticket: tracker.Ticket{URL: s.url(key)}, Missing: state.Missing[key]}, state.Missing[key]
	}
	home := tracker.Home{Board: mine, Ticket: s.ticket(issue)}
	if epic := state.EpicOf(key); epic != "" {
		home.Epic = s.ref(state.Issues[epic])
		home.Epic.Key, home.Epic.URL = epic, s.url(epic) // also when nothing more is known of it
	}
	if i := slices.Index(s.Projects, issue.Project); i >= 0 && !slices.Contains(state.Mine, key) {
		home.Board = s.Projects[i]
	}
	return home, true
}
