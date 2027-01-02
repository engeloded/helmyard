// Package jiracloud is the adapter for Jira Cloud. The cache of the package jira keeps the user's
// own tickets and the login; everything else is asked for when a page wants it.
package jiracloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/engeloded/helmyard/internal/jira"
	"github.com/engeloded/helmyard/internal/tracker"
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
	reading    chan struct{} // closed when what is asked for is there, nil if nothing is
	complete   bool
	tried      time.Time
	renewed    time.Time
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
		jira.ReasonToken: tracker.Login, jira.ReasonAuth: tracker.Login, jira.ReasonForbidden: tracker.Forbidden, jira.ReasonBadQuery: tracker.Invalid,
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
		b.Problem = "Jira has not answered yet. This is tried again."
		out = append(out, b)
	}
	return out, nil
}

func (s *Source) renew(ctx context.Context, done chan struct{}) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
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

// readBoards asks for the projects. What fails is as it was before, or says why.
func (s *Source) readBoards(ctx context.Context, before []tracker.Board) (out []tracker.Board, complete bool) {
	out = []tracker.Board{}
	var priorities []string
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		priorities, err = c.Priorities(ctx, login)
		return err
	})
	if err == nil {
		s.mu.Lock()
		s.priorities = priorities
		s.mu.Unlock()
	}
	complete = err == nil
	for _, key := range s.Projects {
		var p jira.Project
		if err == nil {
			err = s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
				p, err = c.Project(ctx, login, key, s.Write)
				return err
			})
		}
		if err != nil {
			complete = false
			failed := tracker.As(problem(err))
			i := slices.IndexFunc(before, func(b tracker.Board) bool { return b.ID == key })
			if i >= 0 && before[i].Problem == "" && failed.Reason != tracker.NotFound {
				out = append(out, before[i])
			} else {
				b := s.board(key, key, jira.Project{}, false)
				b.Problem = failed.Message
				if failed.Reason == tracker.NotFound {
					b.Problem = "Jira has no such project, or your login may not see it."
				}
				out = append(out, b)
			}
			if failed.Reason == tracker.NotFound || failed.Reason == tracker.Forbidden {
				err = nil // the next project can be fine
			}
			continue
		}
		out = append(out, s.board(key, p.Name, p, false))
	}
	return out, complete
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
	b.Fields = []tracker.Field{
		{ID: tracker.FieldTitle, Name: "Title", Kind: tracker.Line, Values: []string{}, Change: edit, New: true, Required: true},
		{ID: tracker.FieldType, Name: "Type", Kind: tracker.Choice, Values: types, New: true, Required: true},
		{ID: tracker.FieldStatus, Name: "Status", Kind: tracker.Choice, Values: statuses, Change: move, Bulk: move},
		{ID: tracker.FieldPriority, Name: "Priority", Kind: tracker.Choice, Values: priorities, Change: edit, Bulk: edit, New: true},
		{ID: tracker.FieldLabels, Name: "Labels", Kind: tracker.List, Values: []string{}, Change: edit, Bulk: edit, New: true},
		{ID: tracker.FieldPeople, Name: "Assignee", Kind: tracker.List, Values: []string{}},
		{ID: tracker.FieldText, Name: "Description", Kind: tracker.Text, Values: []string{}, New: true},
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
	if i.Seen != "" {
		t.Seen = map[string]string{tracker.FieldTitle: i.Seen}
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
		if !link.Blocks && !s.has(link.Key) {
			moreLinks = true // how one that is none of the project stands is not told
			continue
		}
		if !link.Blocks && !stateOf(link.StatusCategory).Closed() {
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

// still refuses a ticket that was moved off the board: Jira finds it by its old key too.
func (s *Source) still(ctx context.Context, c *jira.Client, login jira.Login, board, key string) error {
	if !s.Only && board == mine {
		return nil
	}
	full, err := c.Read(ctx, login, key)
	if err != nil {
		return err
	}
	return s.on(board, full.Key)
}

// Read asks for the ticket, what it holds and where it can go.
func (s *Source) Read(ctx context.Context, board, key string) (tracker.Detail, error) {
	if err := s.on(board, key); err != nil {
		return tracker.Detail{}, err
	}
	var full jira.Full
	var members, parents []jira.Issue
	var moves []jira.Move
	var editable []string
	var notes []jira.Note
	more, canComment := false, false
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		if full, err = c.Read(ctx, login, key); err != nil {
			return err
		}
		if err = s.on(board, full.Key); err != nil {
			return err // it was moved, and has another key now
		}
		if notes, more, err = c.Notes(ctx, login, full.Key); err != nil {
			return err
		}
		if members, _, err = c.Search(ctx, login, s.within(`parent = "`+full.Key+`"`)+" ORDER BY created ASC"); err != nil {
			return err
		}
		if full.Parent != "" && s.has(full.Parent) {
			if parents, err = c.Fetch(ctx, login, []string{full.Parent}); err != nil {
				return err
			}
		}
		if s.Write {
			if moves, err = c.Moves(ctx, login, full.Key); err == nil {
				editable, err = c.Editable(ctx, login, full.Key)
			}
			if err == nil {
				canComment, err = c.CanComment(ctx, login, full.Key)
			}
		}
		return err
	})
	if err != nil {
		return tracker.Detail{}, problem(err)
	}
	d := tracker.Detail{
		Ticket: s.ticket(full.Issue), Text: markdown(full.Description), Members: []tracker.Ref{}, DependsOn: []tracker.Ref{}, Blocks: []tracker.Ref{},
		ReplacedBy: []tracker.Ref{}, Moves: []tracker.Status{}, Comments: []tracker.Comment{}, MoreComments: more, CanComment: canComment, Editable: []string{},
	}
	for _, i := range members {
		if !s.has(i.Key) {
			continue
		}
		d.Members = append(d.Members, s.ref(i))
	}
	if len(parents) == 1 && s.has(parents[0].Key) {
		epic := s.ref(parents[0])
		d.Epic = &epic
	}
	for _, l := range full.Links {
		if l.Blocks {
			d.Blocks = append(d.Blocks, s.linked(l))
		} else {
			d.DependsOn = append(d.DependsOn, s.linked(l))
		}
	}
	for _, move := range moves {
		to := tracker.Status{Name: move.To, State: stateOf(move.Category)}
		if !move.Asks && to.Name != full.Status && !slices.Contains(d.Moves, to) {
			d.Moves = append(d.Moves, to)
		}
	}
	for _, field := range []string{tracker.FieldTitle, tracker.FieldPriority, tracker.FieldLabels} {
		if slices.Contains(editable, inJira[field]) && (field != tracker.FieldTitle || tracker.Editable(full.Summary)) {
			d.Editable = append(d.Editable, field)
		}
	}
	if full.Summary != d.Title {
		d.Exact = map[string]string{tracker.FieldTitle: full.Summary}
	}
	if len(d.Moves) > 0 {
		d.Editable = append(d.Editable, tracker.FieldStatus)
	}
	for _, note := range notes {
		d.Comments = append(d.Comments, tracker.Comment{ID: note.ID, Author: note.Author, At: when(note.Created), Text: markdown(note.Body)})
	}
	d.MarkAway(func(key string) bool { return s.on(board, key) == nil })
	return d, nil
}

// inJira is what Jira calls the fields that are edited.
var inJira = map[string]string{tracker.FieldTitle: "summary", tracker.FieldPriority: "priority", tracker.FieldLabels: "labels"}

// Change changes one ticket after the other. Each is read anew right before it is written.
func (s *Source) Change(ctx context.Context, board string, changes []tracker.Change, _ []string) ([]tracker.Outcome, error) {
	defer s.outdate()
	return tracker.OneByOne(ctx, changes, func(ctx context.Context, c tracker.Change) (conflict *tracker.Conflict, err error) {
		if err := s.on(board, c.Key); err != nil {
			return nil, err
		}
		err = s.Cache.With(ctx, func(client *jira.Client, login jira.Login) (err error) {
			conflict, err = change(ctx, client, login, c, func(key string) error { return s.on(board, key) })
			return err
		})
		var told *tracker.Error
		var late *written
		switch {
		case errors.As(err, &told):
		case errors.As(err, &late):
			err = late.told()
		default:
			err = problem(err)
		}
		return conflict, err
	}), nil
}

// written is an error of Jira's that came once the change was on its way. The cache sees the
// cause in it.
type written struct {
	cause error
	done  bool // Jira said that it is done, and only the look at it failed
}

func (w *written) Error() string { return w.cause.Error() }
func (w *written) Unwrap() error { return w.cause }

// told is what the user reads.
func (w *written) told() error {
	err := sent(w.cause)
	var e *tracker.Error
	if w.done && errors.As(err, &e) {
		unsure := *e
		unsure.Unsure = true
		return &unsure
	}
	return err
}

func (s *Source) outdate() {
	s.shelf.Outdate()
	s.Cache.Outdate()
}

const noSpaces = "A label in Jira has no spaces."

func spaced(label string) bool { return strings.ContainsFunc(label, unicode.IsSpace) }

// change makes one. What Jira itself refuses goes back as Jira's error, which the cache has to see.
func change(ctx context.Context, client *jira.Client, login jira.Login, c tracker.Change, here func(key string) error) (*tracker.Conflict, error) {
	// The ways to other statuses are asked first, so that nothing comes between the look at the
	// ticket and the change.
	var moves []jira.Move
	if c.Field == tracker.FieldStatus {
		var err error
		if moves, err = client.Moves(ctx, login, c.Key); err != nil {
			return nil, err
		}
	}
	full, err := client.Read(ctx, login, c.Key)
	if err == nil {
		err = here(full.Key) // it can have been moved
	}
	if err != nil {
		return nil, err
	}
	exact, shown := map[string]string{tracker.FieldTitle: full.Summary, tracker.FieldStatus: full.Status, tracker.FieldPriority: full.Priority}[c.Field], ""
	if shown = exact; c.Field == tracker.FieldTitle {
		shown = full.Title
	}
	if c.Field != tracker.FieldLabels {
		if conflict := tracker.Differs(c, exact, shown); conflict != nil || c.To == exact {
			return conflict, nil
		}
	}
	switch c.Field {
	case tracker.FieldTitle:
		if !tracker.Editable(full.Summary) {
			return nil, tracker.Fail(tracker.Unsupported, "This title cannot be shown as it is. Change it on the ticket's page in Jira.")
		}
		err = client.Edit(ctx, login, c.Key, map[string]any{"summary": c.To}, nil)
	case tracker.FieldPriority:
		err = client.Edit(ctx, login, c.Key, map[string]any{"priority": map[string]string{"name": c.To}}, nil)
	case tracker.FieldLabels:
		if spaced(c.Add) {
			return nil, tracker.Fail(tracker.Invalid, noSpaces)
		}
		step := map[string]string{"add": c.Add}
		if c.Remove != "" {
			if !slices.Contains(full.AllLabels, c.Remove) {
				return nil, nil // somebody else took it away, and what looks like it is another one
			}
			step = map[string]string{"remove": c.Remove}
		}
		err = client.Edit(ctx, login, c.Key, nil, map[string]any{"labels": []any{step}})
	case tracker.FieldStatus:
		move, e := way(moves, full.Status, c.To)
		if e != nil {
			return nil, e
		}
		err = client.Take(ctx, login, c.Key, move.ID)
	default:
		return nil, tracker.Fail(tracker.Unsupported, "This cannot be changed here.")
	}
	if err != nil {
		return nil, &written{cause: err}
	}
	after, err := client.Read(ctx, login, c.Key)
	if err != nil {
		return nil, &written{cause: err, done: true}
	}
	if !took(after, c) {
		return nil, tracker.NotConfirmed(value(after, c.Field))
	}
	return nil, nil
}

// value is what the ticket has in a field, in words.
func value(full jira.Full, field string) string {
	switch field {
	case tracker.FieldTitle:
		return full.Title
	case tracker.FieldPriority:
		return full.Priority
	case tracker.FieldLabels:
		return strings.Join(full.Labels, ", ")
	}
	return full.Status
}

// took reports that the ticket has what the change wanted.
func took(full jira.Full, c tracker.Change) bool {
	switch c.Field {
	case tracker.FieldTitle:
		return strings.TrimSpace(full.Summary) == strings.TrimSpace(c.To)
	case tracker.FieldPriority:
		return full.Priority == c.To
	case tracker.FieldLabels:
		return slices.Contains(full.AllLabels, c.Add+c.Remove) == (c.Add != "")
	}
	return full.Status == c.To
}

// way is the transition from one status to another that needs nothing else.
func way(moves []jira.Move, from, to string) (jira.Move, error) {
	asks := false
	for _, move := range moves {
		if move.To == to && !move.Asks {
			return move, nil
		}
		asks = asks || move.To == to
	}
	to = tracker.Clean(to, tracker.MaxWord)
	if asks {
		return jira.Move{}, tracker.Fail(tracker.Invalid, fmt.Sprintf("Jira asks for more to go to %s. Do it on the ticket's page in Jira.", to))
	}
	return jira.Move{}, tracker.Fail(tracker.Invalid, fmt.Sprintf("It cannot go from %s to %s.", from, to))
}

// Create makes a ticket in the board's project.
func (s *Source) Create(ctx context.Context, board string, n tracker.New) (tracker.Made, error) {
	one := n.One
	fields := map[string]any{"project": map[string]string{"key": board}, "summary": one(tracker.FieldTitle), "issuetype": map[string]string{"name": one(tracker.FieldType)}}
	if text := one(tracker.FieldText); strings.TrimSpace(text) != "" {
		fields["description"] = document(text)
	}
	if priority := one(tracker.FieldPriority); priority != "" {
		fields["priority"] = map[string]string{"name": priority}
	}
	if names := n.Fields[tracker.FieldLabels]; len(names) > 0 {
		if slices.ContainsFunc(names, spaced) {
			return tracker.Made{}, tracker.Fail(tracker.Invalid, noSpaces)
		}
		fields["labels"] = names
	}
	defer s.outdate()
	var full jira.Full
	key := ""
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		if key, err = c.Make(ctx, login, fields); err == nil {
			full, err = c.Read(ctx, login, key)
		}
		return err
	})
	if key == "" {
		return tracker.Made{}, sent(err)
	}
	if err != nil { // it is made, whether it can be read now or not
		return tracker.Made{Ticket: s.ticket(jira.Issue{Key: key, Title: one(tracker.FieldTitle), Type: one(tracker.FieldType)}), Lost: []string{}, Unread: true}, nil
	}
	out := tracker.Made{Ticket: s.ticket(full.Issue), Lost: []string{}}
	for name, lost := range map[string]bool{
		"Title":       strings.TrimSpace(full.Summary) != strings.TrimSpace(one(tracker.FieldTitle)),
		"Description": fields["description"] != nil && !same(full.Description, fields["description"]),
		"Type":        full.Type != one(tracker.FieldType),
		"Priority":    fields["priority"] != nil && full.Priority != one(tracker.FieldPriority),
		"Labels":      slices.ContainsFunc(n.Fields[tracker.FieldLabels], func(label string) bool { return !slices.Contains(full.AllLabels, label) }),
	} {
		if lost {
			out.Lost = append(out.Lost, name)
		}
	}
	slices.Sort(out.Lost)
	return out, nil
}

// Comment adds one, as it was typed.
func (s *Source) Comment(ctx context.Context, board, key, text string) error {
	if err := s.on(board, key); err != nil {
		return err
	}
	body := document(text)
	var stored json.RawMessage
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		if err = s.still(ctx, c, login, board, key); err != nil {
			return err
		}
		stored, err = c.Say(ctx, login, key, body)
		return err
	})
	if err == nil && !same(stored, body) {
		return &tracker.Error{Reason: tracker.Broken, Message: "Jira has the comment, but not as it was written.", Unsure: true}
	}
	return sent(err)
}

// History is Jira's changelog.
func (s *Source) History(ctx context.Context, board, key string) (tracker.History, error) {
	if err := s.on(board, key); err != nil {
		return tracker.History{}, err
	}
	out := tracker.History{Events: []tracker.Event{}}
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) error {
		if err := s.still(ctx, c, login, board, key); err != nil {
			return err
		}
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
