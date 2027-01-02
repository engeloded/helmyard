package github

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/helmyard/internal/tracker"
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

// offers are the values that a repository has for its issues. across is a board of several.
type offers struct {
	labels, people, milestones []string
	across                     bool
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
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boards, s.since = out, time.Now()
	if !sure {
		s.since = time.Time{} // the next look asks again
	}
	return out, nil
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
			Nodes []milestone `json:"nodes"`
		} `json:"milestones"`
	}
	query, variables := aliased(s.Repos, func(string) string {
		return `nameWithOwner viewerPermission hasIssuesEnabled isArchived labels(first:100,orderBy:{field:NAME,direction:ASC}){nodes{name}} assignableUsers(first:100){nodes{login}} milestones(first:100,states:OPEN){nodes{title}}`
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
		may := canTriage(r.Permission)
		b := s.board(repo, repo, offers{labels: tracker.Plain(r.Labels.raw()), people: people, milestones: milestones}, !r.Archived, may && !r.Archived)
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

// Change changes one issue after the other. Each is read anew right before it is written.
func (s *Source) Change(ctx context.Context, board string, changes []tracker.Change, _ []string) ([]tracker.Outcome, error) {
	defer s.shelf.Outdate()
	return tracker.OneByOne(ctx, changes, func(ctx context.Context, c tracker.Change) (*tracker.Conflict, error) {
		return s.change(ctx, board, c)
	}), nil
}

func (s *Source) change(ctx context.Context, board string, c tracker.Change) (*tracker.Conflict, error) {
	k, err := s.on(board, c.Key)
	if err != nil {
		return nil, err
	}
	if isRelation(c.Field) {
		return s.relate(ctx, k, c)
	}
	// What is added is looked up first, so that nothing comes between the look at the issue and
	// the change. What is removed is on the issue.
	id := ""
	if name := c.Add + c.Remove; c.Add != "" || c.Field == tracker.FieldPeople && name != "" {
		found, err := s.ids(ctx, k.repo(), pick(c.Field == tracker.FieldLabels, name), pick(c.Field == tracker.FieldPeople, name))
		if err != nil {
			return nil, err
		}
		id = slices.Concat(found.labels, found.people)[0]
	}
	var goal milestone
	if c.Field == fieldMilestone && strings.TrimSpace(c.To) != "" {
		if goal, err = s.milestone(ctx, k.repo(), strings.TrimSpace(c.To)); err != nil {
			return nil, err
		}
	}
	i := &issue{}
	if err := s.issue(ctx, k, detailFields, i); err != nil {
		return nil, err
	}
	if !slices.Contains(editable(i), c.Field) {
		return nil, tracker.Fail(tracker.Forbidden, messageNotYours)
	}
	if unread(i, c.Field) {
		return nil, broken()
	}
	var after *issue
	switch c.Field {
	case tracker.FieldTitle:
		if conflict := tracker.Differs(c, i.Title, i.ticket().Title); conflict != nil || c.To == i.Title {
			return conflict, nil
		}
		after, err = s.Client.mutate(ctx, "updateIssue", "UpdateIssueInput", "issue", map[string]any{"id": i.ID, "title": c.To})
	case tracker.FieldText:
		now := tracker.Prose(i.Body)
		if conflict := tracker.Differs(c, now, now); conflict != nil || c.To == now {
			return conflict, nil
		}
		after, err = s.Client.mutate(ctx, "updateIssue", "UpdateIssueInput", "issue", map[string]any{"id": i.ID, "body": c.To})
	case tracker.FieldStatus:
		now := i.ticket().Status
		if conflict := tracker.Differs(c, now, now); conflict != nil || c.To == now {
			return conflict, nil
		}
		if !slices.ContainsFunc(moves(i), func(m tracker.Status) bool { return m.Name == c.To }) {
			return nil, tracker.Fail(tracker.Invalid, fmt.Sprintf("It cannot go from %s to %s.", now, tracker.Clean(c.To, tracker.MaxWord)))
		}
		if c.To == open {
			after, err = s.Client.mutate(ctx, "reopenIssue", "ReopenIssueInput", "issue", map[string]any{"issueId": i.ID})
		} else {
			reason := map[string]string{completed: "COMPLETED", notPlanned: "NOT_PLANNED"}[c.To]
			after, err = s.Client.mutate(ctx, "closeIssue", "CloseIssueInput", "issue", map[string]any{"issueId": i.ID, "stateReason": reason})
		}
	case fieldMilestone:
		c.To = goal.Title
		if conflict := tracker.Differs(c, i.planned(), tracker.Clean(i.planned(), tracker.MaxTitle)); conflict != nil || c.To == i.planned() {
			return conflict, nil
		}
		input := map[string]any{"id": i.ID, "milestoneId": nil}
		if goal.ID != "" {
			input["milestoneId"] = goal.ID
		}
		after, err = s.Client.mutate(ctx, "updateIssue", "UpdateIssueInput", "issue", input)
	case tracker.FieldLabels:
		call, input := "addLabelsToLabelable", "AddLabelsToLabelableInput"
		if c.Remove != "" {
			at := slices.IndexFunc(i.Labels.Nodes, func(l label) bool { return strings.EqualFold(l.Name, c.Remove) })
			if at < 0 {
				return nil, nil // GitHub gives an issue no more labels than are read here
			}
			id = i.Labels.Nodes[at].ID
			call, input = "removeLabelsFromLabelable", "RemoveLabelsFromLabelableInput"
		}
		after, err = s.Client.mutate(ctx, call, input, "labelable", map[string]any{"labelableId": i.ID, "labelIds": []string{id}})
	case tracker.FieldPeople:
		call, input := "addAssigneesToAssignable", "AddAssigneesToAssignableInput"
		if c.Remove != "" {
			call, input = "removeAssigneesFromAssignable", "RemoveAssigneesFromAssignableInput"
		}
		after, err = s.Client.mutate(ctx, call, input, "assignable", map[string]any{"assignableId": i.ID, "assigneeIds": []string{id}})
	default:
		return nil, tracker.Fail(tracker.Unsupported, "This cannot be changed here.")
	}
	switch {
	case err != nil:
	case unread(after, c.Field):
		err = unconfirmed()
	case !took(after, c):
		err = tracker.NotConfirmed(value(after, c.Field))
	}
	return nil, err
}

// unread says that GitHub left the field out of its answer, so that nobody knows what is in it.
func unread(i *issue, field string) bool {
	switch field {
	case tracker.FieldLabels:
		return i.Labels.unread()
	case tracker.FieldPeople:
		return i.Assignees.Nodes == nil || slices.ContainsFunc(i.Assignees.Nodes, func(a actor) bool { return a.Login == "" })
	case tracker.FieldMembers, tracker.FieldDepends:
		return listed(i, field).Nodes == nil
	case tracker.FieldParent:
		return !i.Parent.told || slices.Contains(i.missed, "parent")
	case fieldMilestone:
		return !i.Milestone.told || slices.Contains(i.missed, "milestone")
	}
	return false
}

// value is what the issue has in a field, in words.
func value(i *issue, field string) string {
	switch field {
	case tracker.FieldTitle:
		return i.Title
	case tracker.FieldText:
		return i.Body
	case tracker.FieldLabels:
		return strings.Join(i.Labels.raw(), ", ")
	case tracker.FieldPeople:
		return strings.Join(logins(i), ", ")
	case fieldMilestone:
		return i.planned()
	case tracker.FieldMembers, tracker.FieldDepends:
		var all []string
		for _, one := range listed(i, field).refs() {
			all = append(all, one.Key)
		}
		return strings.Join(all, ", ")
	}
	return statusOf(i.State, i.StateReason).Name
}

// ends leaves out the line ends around a text. Its other spaces count in Markdown.
func ends(text string) string { return strings.Trim(tracker.Prose(text), "\n") }

func pick(yes bool, name string) []string {
	if yes {
		return []string{name}
	}
	return nil
}

// took reports that the issue has what the change wanted.
func took(i *issue, c tracker.Change) bool {
	has := func(names []string, name string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
	}
	switch c.Field {
	case tracker.FieldTitle:
		return strings.TrimSpace(i.Title) == strings.TrimSpace(c.To)
	case tracker.FieldText:
		return ends(i.Body) == ends(c.To)
	case tracker.FieldStatus:
		return statusOf(i.State, i.StateReason).Name == c.To
	case tracker.FieldLabels:
		return has(i.Labels.raw(), c.Add+c.Remove) == (c.Add != "")
	case fieldMilestone:
		return i.planned() == c.To
	}
	return has(logins(i), c.Add+c.Remove) == (c.Add != "")
}

func logins(i *issue) []string {
	var out []string
	for _, who := range i.Assignees.Nodes {
		out = append(out, who.Login)
	}
	return out
}

type found struct {
	repo           string
	labels, people []string
}

// ids asks what GitHub calls a repository, labels of it and people. One that is not there is an
// error, so that no label is made by a slip.
func (s *Source) ids(ctx context.Context, repo string, labels, people []string) (found, error) {
	owner, name, _ := strings.Cut(repo, "/")
	variables := map[string]any{"o": owner, "n": name}
	head, inside, outside := "$o:String!,$n:String!", "id", ""
	for i, label := range labels {
		v := "l" + strconv.Itoa(i)
		variables[v] = label
		head += ",$" + v + ":String!"
		inside += " " + v + ":label(name:$" + v + "){id}"
	}
	for i, login := range people {
		v := "u" + strconv.Itoa(i)
		variables[v] = login
		head += ",$" + v + ":String!"
		outside += " " + v + ":user(login:$" + v + "){id}"
	}
	type thing struct {
		ID string `json:"id"`
	}
	var answer map[string]json.RawMessage
	if err := s.Client.query(ctx, "query("+head+"){repository(owner:$o,name:$n){"+inside+"}"+outside+"}", variables, &answer); err != nil {
		return found{}, err
	}
	var in map[string]json.RawMessage
	var out found
	if json.Unmarshal(answer["repository"], &in) != nil || json.Unmarshal(in["id"], &out.repo) != nil {
		return found{}, tracker.Fail(tracker.NotFound, messageNoRepo)
	}
	read := func(raw json.RawMessage, what, name string) (string, error) {
		var one *thing
		if json.Unmarshal(raw, &one) != nil || one == nil || one.ID == "" {
			return "", tracker.Fail(tracker.Invalid, fmt.Sprintf("GitHub has no %s %q here. Choose another, or make it on GitHub first.", what, tracker.Clean(name, tracker.MaxWord)))
		}
		return one.ID, nil
	}
	for i, label := range labels {
		id, err := read(in["l"+strconv.Itoa(i)], "label", label)
		if err != nil {
			return found{}, err
		}
		out.labels = append(out.labels, id)
	}
	for i, login := range people {
		id, err := read(answer["u"+strconv.Itoa(i)], "user", login)
		if err != nil {
			return found{}, err
		}
		out.people = append(out.people, id)
	}
	return out, nil
}

// Create opens an issue in the board's repository.
func (s *Source) Create(ctx context.Context, board string, n tracker.New) (tracker.Made, error) {
	if !ValidRepo(board) {
		return tracker.Made{}, tracker.Fail(tracker.Unsupported, "Choose a repository for a new issue.")
	}
	labels, people := n.Fields[tracker.FieldLabels], n.Fields[tracker.FieldPeople]
	ids, err := s.ids(ctx, board, labels, people)
	if err != nil {
		return tracker.Made{}, err
	}
	input := map[string]any{"repositoryId": ids.repo, "title": n.One(tracker.FieldTitle), "body": n.One(tracker.FieldText)}
	if len(ids.labels) > 0 {
		input["labelIds"] = ids.labels
	}
	if len(ids.people) > 0 {
		input["assigneeIds"] = ids.people
	}
	var parent *issue
	if name := strings.TrimSpace(n.One(tracker.FieldParent)); name != "" {
		if parent, err = s.other(ctx, board, name); err != nil {
			return tracker.Made{}, err
		}
		input["parentIssueId"] = parent.ID
	}
	var goal milestone
	if title := strings.TrimSpace(n.One(fieldMilestone)); title != "" {
		if goal, err = s.milestone(ctx, board, title); err != nil {
			return tracker.Made{}, err
		}
		input["milestoneId"] = goal.ID
	}
	defer s.shelf.Outdate()
	i, err := s.Client.mutate(ctx, "createIssue", "CreateIssueInput", "issue", input)
	if err != nil {
		return tracker.Made{}, err
	}
	made := tracker.Made{Ticket: i.ticket(), Lost: []string{}}
	// What GitHub left out of its answer can be there all the same.
	check := func(given bool, field, name string, has func() bool) {
		switch {
		case !given:
		case unread(i, field):
			made.Unread = true
		case !has():
			made.Lost = append(made.Lost, name)
		}
	}
	entries := func(field string, all ...string) func() bool {
		return func() bool {
			return !slices.ContainsFunc(all, func(entry string) bool { return !took(i, tracker.Change{Field: field, Add: entry}) })
		}
	}
	line := func(field string) func() bool {
		return func() bool { return took(i, tracker.Change{Field: field, To: n.One(field)}) }
	}
	check(true, tracker.FieldTitle, "Title", line(tracker.FieldTitle))
	check(true, tracker.FieldText, "Description", line(tracker.FieldText))
	check(len(labels) > 0, tracker.FieldLabels, "Labels", entries(tracker.FieldLabels, labels...))
	check(len(people) > 0, tracker.FieldPeople, "Assignees", entries(tracker.FieldPeople, people...))
	check(goal.ID != "", fieldMilestone, nameMilestone, func() bool { return i.planned() == goal.Title })
	check(parent != nil, tracker.FieldParent, nameParent, func() bool { return i.held() == parent.key() })
	return made, nil
}

// Comment adds one.
func (s *Source) Comment(ctx context.Context, board, key, text string) error {
	k, err := s.on(board, key)
	if err != nil {
		return err
	}
	i := &issue{}
	if err := s.issue(ctx, k, "id", i); err != nil {
		return err
	}
	return s.Client.say(ctx, i.ID, text)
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
