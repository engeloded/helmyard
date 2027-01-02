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
	id, err := s.named(ctx, k, c)
	if err != nil {
		return nil, err
	}
	i := &issue{}
	if err := s.issue(ctx, k, detailFields, i); err != nil {
		return nil, err
	}
	if !slices.Contains(editable(i), c.Field) {
		return nil, tracker.Fail(tracker.Forbidden, "Your login may not change this on this issue.")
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
		err = &tracker.Error{Reason: tracker.Broken, Message: messageBroken, Unsure: true}
	case !took(after, c):
		err = tracker.NotConfirmed(value(after, c.Field))
	}
	return nil, err
}

// named is the id of the label or the person that a change adds, and of a person that it removes.
// It is looked up first, so that nothing comes between the look at the issue and the change. A label
// that is removed is on the issue.
func (s *Source) named(ctx context.Context, k issueKey, c tracker.Change) (string, error) {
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
	return field == tracker.FieldLabels && i.Labels.unread() || field == tracker.FieldPeople &&
		(i.Assignees.Nodes == nil || slices.ContainsFunc(i.Assignees.Nodes, func(a actor) bool { return a.Login == "" }))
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
		return found{}, tracker.Fail(tracker.NotFound, "GitHub has no such repository, or your login may not see it.")
	}
	read := func(raw json.RawMessage, what, name string) (string, error) {
		var one *thing
		if json.Unmarshal(raw, &one) != nil || one == nil || one.ID == "" {
			return "", tracker.Fail(tracker.Invalid, fmt.Sprintf("GitHub has no %s %q here.", what, tracker.Clean(name, tracker.MaxWord)))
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
	defer s.shelf.Outdate()
	i, err := s.Client.mutate(ctx, "createIssue", "CreateIssueInput", "issue", input)
	if err != nil {
		return tracker.Made{}, err
	}
	made := tracker.Made{Ticket: i.ticket(), Lost: []string{}}
	if !took(i, tracker.Change{Field: tracker.FieldTitle, To: n.One(tracker.FieldTitle)}) {
		made.Lost = append(made.Lost, "Title")
	}
	if !took(i, tracker.Change{Field: tracker.FieldText, To: n.One(tracker.FieldText)}) {
		made.Lost = append(made.Lost, "Description")
	}
	for _, label := range labels {
		if !took(i, tracker.Change{Field: tracker.FieldLabels, Add: label}) {
			made.Lost = append(made.Lost, "Labels")
			break
		}
	}
	for _, login := range people {
		if !took(i, tracker.Change{Field: tracker.FieldPeople, Add: login}) {
			made.Lost = append(made.Lost, "Assignees")
			break
		}
	}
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
