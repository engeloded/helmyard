package github

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/tracker"
)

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
	id, err := s.idOf(ctx, k, c)
	if err != nil {
		return nil, err
	}
	goal, err := s.goalOf(ctx, k, c)
	if err != nil {
		return nil, err
	}
	i, err := s.current(ctx, k)
	if err != nil {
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
		after, err = s.setStatus(ctx, i, c.To)
	case fieldMilestone:
		c.To = goal.Title
		if conflict := tracker.Differs(c, i.planned(), tracker.Clean(i.planned(), tracker.MaxTitle)); conflict != nil || c.To == i.planned() {
			return conflict, nil
		}
		after, err = s.setMilestone(ctx, i, goal)
	case tracker.FieldLabels, tracker.FieldPeople:
		if after, err = s.setEntry(ctx, i, c, id); after == nil && err == nil {
			return nil, nil
		}
	default:
		return nil, tracker.Fail(tracker.Unsupported, "This cannot be changed here.")
	}
	if err != nil {
		return nil, err
	}
	return proven(after, c)
}

// proven is nil if the issue has what the change wanted.
func proven(after *issue, c tracker.Change) (*tracker.Conflict, error) {
	switch {
	case unread(after, c.Field):
		return nil, unconfirmed()
	case !took(after, c):
		return notTaken(c, value(after, c.Field))
	}
	return nil, nil
}

// notTaken is the error for a write after which GitHub has now, with what is there.
func notTaken(c tracker.Change, now string) (*tracker.Conflict, error) {
	shown := tracker.Clean(now, tracker.MaxWord)
	there := &tracker.Conflict{Field: c.Field, From: c.From, Now: shown, To: c.To}
	if c.Add == "" && c.Remove == "" {
		there.Seen = tracker.Seen(now, shown)
	} else {
		there.To = c.Add + c.Remove
	}
	return there, tracker.NotConfirmed(now)
}

// setEntry adds a label or a person, or takes one away. It does nothing where the label is not there.
func (s *Source) setEntry(ctx context.Context, i *issue, c tracker.Change, id string) (*issue, error) {
	if c.Field == tracker.FieldPeople {
		call, input := "addAssigneesToAssignable", "AddAssigneesToAssignableInput"
		if c.Remove != "" {
			call, input = "removeAssigneesFromAssignable", "RemoveAssigneesFromAssignableInput"
		}
		return s.Client.mutate(ctx, call, input, "assignable", map[string]any{"assignableId": i.ID, "assigneeIds": []string{id}})
	}
	call, input := "addLabelsToLabelable", "AddLabelsToLabelableInput"
	if c.Remove != "" {
		at := slices.IndexFunc(i.Labels.Nodes, func(l label) bool { return strings.EqualFold(l.Name, c.Remove) })
		if at < 0 {
			return nil, nil // GitHub gives an issue no more labels than are read here
		}
		id = i.Labels.Nodes[at].ID
		call, input = "removeLabelsFromLabelable", "RemoveLabelsFromLabelableInput"
	}
	return s.Client.mutate(ctx, call, input, "labelable", map[string]any{"labelableId": i.ID, "labelIds": []string{id}})
}

// goalOf is the milestone that a change sets, none for any other change. It is looked up first too.
func (s *Source) goalOf(ctx context.Context, k issueKey, c tracker.Change) (milestone, error) {
	title := strings.TrimSpace(c.To)
	if c.Field != fieldMilestone || title == "" {
		return milestone{}, nil
	}
	return s.milestone(ctx, k.repo(), title)
}

func (s *Source) setStatus(ctx context.Context, i *issue, to string) (*issue, error) {
	if to == open {
		return s.Client.mutate(ctx, "reopenIssue", "ReopenIssueInput", "issue", map[string]any{"issueId": i.ID})
	}
	reason := map[string]string{completed: "COMPLETED", notPlanned: "NOT_PLANNED"}[to]
	return s.Client.mutate(ctx, "closeIssue", "CloseIssueInput", "issue", map[string]any{"issueId": i.ID, "stateReason": reason})
}

// setMilestone gives the issue that one, or none.
func (s *Source) setMilestone(ctx context.Context, i *issue, goal milestone) (*issue, error) {
	input := map[string]any{"id": i.ID, "milestoneId": nil}
	if goal.ID != "" {
		input["milestoneId"] = goal.ID
	}
	return s.Client.mutate(ctx, "updateIssue", "UpdateIssueInput", "issue", input)
}

// idOf is the id of the label or the person that a change adds, and of a person that it removes.
// It is looked up first, so that nothing comes between the look at the issue and the change. A label
// that is removed is on the issue.
func (s *Source) idOf(ctx context.Context, k issueKey, c tracker.Change) (string, error) {
	name := c.Add + c.Remove
	if c.Add == "" && (c.Field != tracker.FieldPeople || name == "") {
		return "", nil
	}
	found, err := s.ids(ctx, k.repo(), pick(c.Field == tracker.FieldLabels, name), pick(c.Field == tracker.FieldPeople, name))
	if err != nil {
		return "", err
	}
	return slices.Concat(found.labels, found.people)[0], nil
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
	head, inside, outside := "$o:String!,$n:String!", "id nameWithOwner", ""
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
	var called string
	_ = json.Unmarshal(in["nameWithOwner"], &called) // none is refused below
	if err := stays(repo, called); err != nil {
		return found{}, err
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
	if err := s.issue(ctx, k, "id repository{nameWithOwner}", i); err != nil {
		return err
	}
	if err := stays(k.repo(), i.Repository.Name); err != nil {
		return err
	}
	return s.Client.say(ctx, i.ID, text)
}
