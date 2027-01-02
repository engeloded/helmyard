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
	// boardsWait is how long boards are not asked for again after that failed.
	boardsWait = 30 * time.Second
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
	// renamed are the repositories of Repos that GitHub calls otherwise by now, by their lower-case names.
	renamed map[string]string
	names   sessionNames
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
	if q.Fresh { // a label or a milestone can be new too
		s.mu.Lock()
		s.since = time.Time{}
		s.mu.Unlock()
	}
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
			s.bare(t.BlockedBy)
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

// named is another issue as the project may name it. Of one in none of its repositories only the key is told.
func (s *Source) named(r tracker.Ref) tracker.Ref {
	if k, err := parseKey(r.Key); err == nil && !s.has(k) {
		return tracker.Ref{Key: r.Key, URL: r.URL, Away: r.Away}
	}
	return r
}

func (s *Source) bare(refs []tracker.Ref) {
	for i := range refs {
		refs[i] = s.named(refs[i])
	}
}

// stays refuses a change in a repository that answers by another name than the one asked for: it was
// renamed or transferred, and GitHub follows that for all but a search.
func stays(asked, now string) error {
	switch {
	case now == "":
		return broken()
	case !strings.EqualFold(asked, now):
		return tracker.Fail(tracker.Invalid, fmt.Sprintf(messageRenamed, asked, tracker.Clean(now, tracker.MaxWord)))
	}
	return nil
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
		if err := s.Client.locked(errs); err != nil {
			return err
		}
		return tracker.Fail(tracker.NotFound, messageNotFound)
	}
	if err := answer.Repository.Issue.read(into); err != nil {
		return err
	}
	if i, ok := into.(*issue); ok {
		i.missed = missed(errs, "repository", "issue")
	}
	return nil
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
	for _, refs := range [][]tracker.Ref{d.BlockedBy, d.Members, d.DependsOn, d.Blocks, d.ReplacedBy} {
		s.bare(refs)
	}
	if d.Epic != nil {
		*d.Epic = s.named(*d.Epic)
	}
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
	if i.CanPlan {
		out = append(out, fieldMilestone)
	}
	if mayRelate(i) {
		out = append(out, tracker.FieldParent, tracker.FieldMembers, tracker.FieldDepends)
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
			home.Epic = s.named(home.Epic)
			s.bare(home.Ticket.BlockedBy)
		}
		next[wanted[i]] = named{home, now}
	}
	s.names.known, s.names.changed = next, now
}
