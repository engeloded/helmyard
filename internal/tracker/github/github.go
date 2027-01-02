package github

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

const (
	mine       = "mine"
	pageSize   = 100
	maxPages   = 5
	boardsKeep = 10 * time.Minute
	// namesWait gathers the keys of sessions, so that they are asked for together.
	namesWait  = 2 * time.Second
	namesBatch = 50
	namesAgain = 10 * time.Minute
)

// Source is GitHub Issues.
type Source struct {
	Client *Client
	// Repos are the boards beside "My issues", as owner/repo.
	Repos []string
	// Write lets the user change issues.
	Write bool

	shelf  tracker.Shelf
	mu     sync.Mutex
	boards []tracker.Board
	since  time.Time
	names  sessionNames
}

// sessionNames is what is known of the keys of sessions.
type sessionNames struct {
	known   map[string]named
	asked   map[string]time.Time
	wanted  []string
	waiting bool
	changed time.Time
}

type named struct {
	tracker.Home
	at time.Time
}

// About names the source.
func (s *Source) About() tracker.About {
	return tracker.About{ID: "github", Name: "GitHub Issues", Note: "Read with the login of gh on this machine."}
}

// Changed moves whenever a list may have changed.
func (s *Source) Changed() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at := s.shelf.Changed(); at.After(s.names.changed) {
		return at
	}
	return s.names.changed
}

const readOnly = "Issues can only be read here. To change them, set write: true in the tasks of this project in the configuration."

// fields are those of a board where the login can change some issue, and where manage says that it
// can change all of them, with their labels and people.
func fields(labels, people []string, change, manage bool) []tracker.Field {
	if labels == nil {
		labels = []string{}
	}
	if people == nil {
		people = []string{}
	}
	return []tracker.Field{
		{ID: tracker.FieldTitle, Name: "Title", Kind: tracker.Line, Values: []string{}, Change: change, New: true, Required: true},
		{ID: tracker.FieldStatus, Name: "Status", Kind: tracker.Choice, Values: []string{open, completed, notPlanned}, Change: change, Bulk: manage},
		{ID: tracker.FieldLabels, Name: "Labels", Kind: tracker.List, Values: labels, Change: manage, Bulk: manage, New: manage},
		{ID: tracker.FieldPeople, Name: "Assignees", Kind: tracker.List, Values: people, Change: manage, Bulk: manage, New: manage},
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
	out := []tracker.Board{s.board(mine, "My issues", nil, nil, true, true)}
	sure := true
	if len(s.Repos) > 0 {
		var found []tracker.Board
		var err error
		found, sure, err = s.repositories(ctx, kept)
		if err != nil {
			if kept != nil {
				return kept, nil // what was true a while ago is better than no page
			}
			for _, repo := range s.Repos {
				b := s.board(repo, repo, nil, nil, false, false)
				b.Problem = tracker.As(err).Message
				out = append(out, b)
			}
			return out, nil // not kept: the next look asks again
		}
		out = append(out, found...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boards, s.since = out, time.Now()
	if !sure {
		s.since = time.Time{} // the next look asks again
	}
	return out, nil
}

func (s *Source) board(id, name string, labels, people []string, change, manage bool) tracker.Board {
	change, manage = s.Write && change, s.Write && manage
	b := tracker.Board{ID: id, Name: name, Parent: "Parent issue", Statuses: statuses, Fields: fields(labels, people, change, manage),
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
	}
	query, variables := aliased(s.Repos, func(string) string {
		return `nameWithOwner viewerPermission hasIssuesEnabled isArchived labels(first:100,orderBy:{field:NAME,direction:ASC}){nodes{name}} assignableUsers(first:100){nodes{login}}`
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
			b := s.board(repo, repo, nil, nil, false, false)
			if failed != nil {
				b.Problem = messageOwn
				out = append(out, b)
				continue
			}
			b.Problem = "GitHub has no such repository, or your login may not see it."
			out = append(out, b)
			continue
		}
		var people []string
		for _, who := range r.People.Nodes {
			people = append(people, who.name())
		}
		may := slices.Contains([]string{"ADMIN", "MAINTAIN", "WRITE", "TRIAGE"}, r.Permission)
		b := s.board(repo, repo, tracker.Plain(r.Labels.raw()), people, !r.Archived, may && !r.Archived)
		switch {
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

func alias(i int) string { return "r" + strconv.Itoa(i) }

// aliased asks for several repositories in one request. Their names go as variables.
func aliased(repos []string, body func(repo string) string) (string, map[string]any) {
	var head, rest strings.Builder
	variables := map[string]any{}
	for i, repo := range repos {
		owner, name, _ := strings.Cut(repo, "/")
		variables["o"+strconv.Itoa(i)], variables["n"+strconv.Itoa(i)] = owner, name
		fmt.Fprintf(&head, "$o%d:String!,$n%d:String!,", i, i)
		fmt.Fprintf(&rest, "%s:repository(owner:$o%d,name:$n%d){%s}\n", alias(i), i, i, body(repo))
	}
	return "query(" + strings.TrimSuffix(head.String(), ",") + "){" + rest.String() + "}", variables
}

const searchQuery = `query($q:String!,$n:Int!,$after:String){search(type:ISSUE,query:$q,first:$n,after:$after){
 pageInfo{hasNextPage endCursor} nodes{... on Issue{` + listFields + `}}}}`

// List searches, since a search answers for "my issues", for one repository and for a text alike.
func (s *Source) List(ctx context.Context, board string, q tracker.Query) (tracker.Listing, error) {
	words := []string{"is:issue"}
	if board == mine {
		words = append(words, "assignee:@me", "archived:false")
		for _, repo := range s.Repos {
			words = append(words, "repo:"+repo) // one of them
		}
	} else {
		words = append(words, "repo:"+board)
	}
	if !q.Closed {
		words = append(words, "is:open")
	}
	if text := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(q.Text, `\`, " "), `"`, " ")); text != "" {
		words = append(words, `"`+text+`"`) // in quotes nothing in it is a filter
	}
	words = append(words, "sort:updated-desc")
	return s.shelf.Get(ctx, strings.Join(words, " "), q.Fresh, func(ctx context.Context) ([]tracker.Ticket, bool, error) {
		return s.search(ctx, board, strings.Join(words, " "))
	})
}

func (s *Source) search(ctx context.Context, board, words string) ([]tracker.Ticket, bool, error) {
	out, hidden := []tracker.Ticket{}, false
	var after *string
	for range maxPages {
		var page struct {
			Search *struct {
				PageInfo struct {
					More bool   `json:"hasNextPage"`
					End  string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []*issue `json:"nodes"`
			} `json:"search"`
		}
		errs, err := s.Client.look(ctx, searchQuery, map[string]any{"q": words, "n": pageSize, "after": after}, &page)
		if err == nil {
			err = failure(errs) // a list with holes does not replace a good one
		}
		if err != nil {
			return nil, false, err
		}
		if page.Search == nil {
			return nil, false, broken()
		}
		for _, i := range page.Search.Nodes {
			hidden = hidden || i == nil // such as one of an organization that wants single sign-on
			if i == nil || i.key() == "" || slices.ContainsFunc(out, func(t tracker.Ticket) bool { return t.Key == i.key() }) {
				continue
			}
			t := i.ticket()
			t.MarkAway(func(key string) bool { _, err := s.on(board, key); return err == nil })
			out = append(out, t)
		}
		if !page.Search.PageInfo.More {
			return out, hidden, nil
		}
		after = &page.Search.PageInfo.End
	}
	return out, true, nil
}

// has reports that the issue is in a repository of the project. Without any named, all are.
func (s *Source) has(k issueKey) bool {
	return len(s.Repos) == 0 || slices.ContainsFunc(s.Repos, func(r string) bool { return strings.EqualFold(r, k.repo()) })
}

// on returns the key, if the board can hold it.
func (s *Source) on(board, key string) (issueKey, error) {
	k, err := parseKey(key)
	if err == nil && !s.has(k) {
		return k, tracker.Fail(tracker.NotFound, "That issue is in none of the repositories of this project.")
	}
	if err == nil && board != mine && !strings.EqualFold(board, k.repo()) {
		err = tracker.Fail(tracker.NotFound, "That issue is not on this board.")
	}
	return k, err
}

func (s *Source) issue(ctx context.Context, k issueKey, fields string, into any) error {
	var answer struct {
		Repository *struct {
			Issue rawIssue `json:"issue"`
		} `json:"repository"`
	}
	query := `query($o:String!,$n:String!,$i:Int!){repository(owner:$o,name:$n){issue(number:$i){` + fields + `}}}`
	errs, err := s.Client.look(ctx, query, map[string]any{"o": k.owner, "n": k.name, "i": k.number}, &answer)
	if err != nil {
		return err
	}
	if answer.Repository == nil || answer.Repository.Issue.none() {
		if err := failure(errs); err != nil {
			return err
		}
		return tracker.Fail(tracker.NotFound, "GitHub has no such issue, or your login may not see it.")
	}
	return answer.Repository.Issue.read(into)
}

func (s *Source) read(ctx context.Context, board, key string) (issueKey, *issue, error) {
	k, err := s.on(board, key)
	if err != nil {
		return k, nil, err
	}
	i := &issue{}
	return k, i, s.issue(ctx, k, detailFields, i)
}

// Read asks for the issue anew.
func (s *Source) Read(ctx context.Context, board, key string) (tracker.Detail, error) {
	_, i, err := s.read(ctx, board, key)
	if err != nil {
		return tracker.Detail{}, err
	}
	d := i.detail()
	d.MarkAway(func(key string) bool { _, err := s.on(board, key); return err == nil })
	if s.Write {
		d.Moves, d.Editable = moves(i), editable(i)
		writes := slices.Contains([]string{"ADMIN", "MAINTAIN", "WRITE"}, i.Repository.Permission)
		d.CanComment = !i.Repository.Archived && (!i.Locked || writes)
	}
	return d, nil
}

// moves are the statuses that the login can give the issue now.
func moves(i *issue) []tracker.Status {
	if i.State == "CLOSED" {
		if i.CanReopen {
			return statuses[:1]
		}
		return []tracker.Status{}
	}
	if i.CanClose {
		return statuses[1:3] // a duplicate needs the other issue, which is chosen on GitHub
	}
	return []tracker.Status{}
}

// editable are the fields that the login can change on this issue.
func editable(i *issue) []string {
	out := []string{}
	if i.CanUpdate {
		if tracker.Editable(i.Title) {
			out = append(out, tracker.FieldTitle)
		}
		if tracker.Same(i.Body) && len(i.Body) <= tracker.MaxText {
			out = append(out, tracker.FieldText)
		}
	}
	if len(moves(i)) > 0 {
		out = append(out, tracker.FieldStatus)
	}
	if i.CanLabel {
		out = append(out, tracker.FieldLabels)
	}
	if i.CanAssign {
		out = append(out, tracker.FieldPeople)
	}
	return out
}

// Home is what is known of a session's issue. One that is not known is asked for soon. A key is
// the same issue on every board.
func (s *Source) Home(_, key, _ string) (tracker.Home, bool) {
	k, err := parseKey(key)
	if err != nil || !s.has(k) {
		return tracker.Home{}, false
	}
	board := mine
	if i := slices.IndexFunc(s.Repos, func(r string) bool { return strings.EqualFold(r, k.repo()) }); i >= 0 {
		board = s.Repos[i]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	known, ok := s.names.known[key]
	home, at := known.Home, known.at
	if t, read, listed := s.shelf.Find(key); listed && read.After(at) {
		home, at, ok = tracker.Home{Ticket: t, Epic: tracker.Ref{Key: t.Parent}}, read, true
		switch {
		case t.Parent != "" && known.Epic.Key == t.Parent:
			home.Epic = known.Epic
		case t.Parent == "" && t.IsEpic:
			home.Epic = tracker.Ref{Key: t.Key, Title: t.Title, URL: t.URL, Status: t.Status, State: t.State}
		}
	}
	if time.Since(at) > namesAgain && time.Since(s.names.asked[key]) > namesAgain {
		s.wantName(key)
	}
	home.Board = board
	if home.Ticket.URL == "" {
		home.Ticket.URL = k.url()
	}
	return home, ok
}

// wantName has the issue asked for soon, together with others. The lock is held.
func (s *Source) wantName(key string) {
	if len(s.names.wanted) < namesBatch { // else the next look asks for it
		if s.names.asked == nil {
			s.names.asked = map[string]time.Time{}
		}
		s.names.asked[key] = time.Now()
		s.names.wanted = append(s.names.wanted, key)
	}
	if !s.names.waiting {
		s.names.waiting = true
		time.AfterFunc(namesWait, s.askNames)
	}
}

// askNames reads the issues that sessions are about, all in one request.
func (s *Source) askNames() {
	s.mu.Lock()
	wanted := s.names.wanted
	s.names.wanted, s.names.waiting = nil, false
	s.mu.Unlock()
	var keys []issueKey
	var repos []string
	for _, key := range wanted {
		if k, err := parseKey(key); err == nil {
			keys, repos = append(keys, k), append(repos, k.repo())
		}
	}
	at := 0
	query, variables := aliased(repos, func(string) string {
		at++
		return fmt.Sprintf("issue(number:%d){%s}", keys[at-1].number, listFields)
	})
	var found map[string]*struct {
		Issue *issue `json:"issue"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	if len(keys) == 0 {
		return
	}
	errs, err := s.Client.look(ctx, query, variables, &found)
	if err != nil || failure(errs) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.names.known)
	if next == nil {
		next = map[string]named{}
	}
	now := time.Now().UTC()
	for i := range keys {
		home := tracker.Home{Missing: true}
		if r := found[alias(i)]; r != nil && r.Issue != nil && r.Issue.key() != "" {
			home = r.Issue.home()
		}
		next[wanted[i]] = named{home, now}
	}
	s.names.known, s.names.changed = next, now
}
