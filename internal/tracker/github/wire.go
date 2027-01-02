package github

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// Pattern finds the key of an issue, such as owner/repo#12, in a text.
const Pattern = `[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+#[1-9][0-9]*`

var (
	keyShape  = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]{0,38})/([A-Za-z0-9._-]{1,100})#([1-9][0-9]{0,9})$`)
	repoShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
)

// ValidRepo reports that the text names a repository as owner/repo.
func ValidRepo(name string) bool {
	return repoShape.MatchString(name) && !strings.HasSuffix(name, "/.") && !strings.HasSuffix(name, "/..")
}

type issueKey struct {
	owner, name string
	number      int
}

func (k issueKey) repo() string { return k.owner + "/" + k.name }

func (k issueKey) key() string { return k.repo() + "#" + strconv.Itoa(k.number) }

func (k issueKey) url() string {
	return fmt.Sprintf("https://github.com/%s/issues/%d", k.repo(), k.number)
}

func parseKey(key string) (issueKey, error) {
	parts := keyShape.FindStringSubmatch(key)
	if parts == nil || !ValidRepo(parts[1]+"/"+parts[2]) {
		return issueKey{}, tracker.Fail(tracker.NotFound, "That is no issue's key.")
	}
	number, err := strconv.Atoi(parts[3])
	if err != nil {
		return issueKey{}, tracker.Fail(tracker.NotFound, "That is no issue's key.")
	}
	return issueKey{parts[1], parts[2], number}, nil
}

// The statuses of an issue: what is open, and the three reasons for which one is closed.
const (
	open       = "Open"
	completed  = "Completed"
	notPlanned = "Not planned"
	duplicate  = "Duplicate"
)

var statuses = []tracker.Status{{Name: open, State: tracker.Todo}, {Name: completed, State: tracker.Done}, {Name: notPlanned, State: tracker.Dropped}, {Name: duplicate, State: tracker.Dropped}}

func statusOf(state, reason string) tracker.Status {
	if state != "CLOSED" {
		return statuses[0]
	}
	switch reason {
	case "NOT_PLANNED":
		return statuses[2]
	case "DUPLICATE":
		return statuses[3]
	}
	return statuses[1]
}

type actor struct {
	Login string `json:"login"`
}

func (a *actor) name() string {
	if a == nil {
		return "ghost" // as GitHub calls an account that is gone
	}
	return tracker.Clean(a.Login, tracker.MaxWord)
}

type label struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type names struct {
	Nodes []label `json:"nodes"`
}

// unread says that GitHub gave no answer to this part of the question, or to a part of it: an empty
// list is another thing. An entry that it could not read is null.
func (n names) unread() bool {
	return n.Nodes == nil || slices.ContainsFunc(n.Nodes, func(l label) bool { return l.Name == "" })
}

// raw are the labels exactly as GitHub has them.
func (n names) raw() []string {
	var out []string
	for _, one := range n.Nodes {
		out = append(out, one.Name)
	}
	return out
}

type reference struct {
	ID          string `json:"id"`
	Number      int    `json:"number"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	State       string `json:"state"`
	StateReason string `json:"stateReason"`
	Repository  struct {
		Name       string `json:"nameWithOwner"`
		Permission string `json:"viewerPermission"`
		Archived   bool   `json:"isArchived"`
	} `json:"repository"`
}

func (r *reference) key() string {
	if r == nil || r.Number <= 0 {
		return ""
	}
	key := r.Repository.Name + "#" + strconv.Itoa(r.Number)
	if _, err := parseKey(key); err != nil {
		return ""
	}
	return key
}

func (r *reference) ref() tracker.Ref {
	status := statusOf(r.State, r.StateReason)
	return tracker.Ref{Key: r.key(), Title: tracker.Clean(r.Title, tracker.MaxTitle), URL: link(r.URL), Status: status.Name, State: status.State}
}

// link lets only GitHub's own kind of address through.
func link(address string) string {
	if strings.HasPrefix(address, "https://") {
		return address
	}
	return ""
}

// known is a part of an issue that can be empty. told says that GitHub answered for it: what it left
// out of its answer is not empty.
type known[T any] struct {
	value *T
	told  bool
}

// UnmarshalJSON is called for null too.
func (k *known[T]) UnmarshalJSON(raw []byte) error {
	k.told = true
	return json.Unmarshal(raw, &k.value)
}

type milestone struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type references struct {
	Total int          `json:"totalCount"`
	Nodes []*reference `json:"nodes"`
}

func (r references) refs() []tracker.Ref {
	out := []tracker.Ref{}
	for _, one := range r.Nodes {
		if one.key() != "" {
			out = append(out, one.ref())
		}
	}
	return out
}

// issue is one as it is asked for: listed holds the fields of a list, and detail the rest.
type issue struct {
	reference
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	IssueType *struct {
		Name string `json:"name"`
	} `json:"issueType"`
	Parent    known[reference] `json:"parent"`
	Milestone known[milestone] `json:"milestone"`
	Labels    names            `json:"labels"`
	Assignees struct {
		Nodes []actor `json:"nodes"`
	} `json:"assignees"`
	SubIssuesSummary struct {
		Total     int `json:"total"`
		Completed int `json:"completed"`
	} `json:"subIssuesSummary"`
	BlockedBy references `json:"blockedBy"`

	Body      string     `json:"body"`
	Blocking  references `json:"blocking"`
	SubIssues references `json:"subIssues"`
	Comments  struct {
		Total int `json:"totalCount"`
		Nodes []struct {
			ID        string `json:"id"`
			Author    *actor `json:"author"`
			CreatedAt string `json:"createdAt"`
			Body      string `json:"body"`
		} `json:"nodes"`
	} `json:"comments"`
	DuplicateOf *reference `json:"duplicateOf"`
	Locked      bool       `json:"locked"`
	CanUpdate   bool       `json:"viewerCanUpdate"`
	CanLabel    bool       `json:"viewerCanLabel"`
	CanAssign   bool       `json:"viewerCanAssign"`
	CanClose    bool       `json:"viewerCanClose"`
	CanReopen   bool       `json:"viewerCanReopen"`
	CanPlan     bool       `json:"viewerCanSetMilestone"`

	// missed are the parts that GitHub named in an error beside the issue.
	missed []string
}

// held is the key of what the issue is a part of, "" if of nothing.
func (i *issue) held() string { return i.Parent.value.key() }

// planned is the exact title of its milestone.
func (i *issue) planned() string {
	if i.Milestone.value == nil {
		return ""
	}
	return i.Milestone.value.Title
}

const refFields = `id number title url state stateReason repository{nameWithOwner}`

const listFields = refFields + ` createdAt updatedAt issueType{name} parent{` + refFields + `} milestone{title} viewerCanClose viewerCanReopen
 labels(first:100){nodes{name}} assignees(first:20){nodes{login}} subIssuesSummary{total completed}
 ` + waitsFields

// GitHub lets an issue wait for 50 others and hold 100. A field cannot be asked for twice with
// another number, so these are the same wherever they are used.
const (
	waitsFields = `blockedBy(first:50){totalCount nodes{` + refFields + `}}`
	holdsFields = `subIssues(first:100){totalCount nodes{` + refFields + `}}`
)

// writtenFields show what a change did.
const writtenFields = refFields + ` body viewerCanClose viewerCanReopen labels(first:100){nodes{name}} assignees(first:20){nodes{login}}
 milestone{title} parent{` + refFields + `} subIssuesSummary{total completed} ` + waitsFields + ` ` + holdsFields

// labelIDs are asked for beside the names, to remove the very label that is there.
const labelIDs = ` labels(first:100){nodes{id name}}`

const detailFields = listFields + labelIDs + ` body locked repository{nameWithOwner viewerPermission isArchived} viewerCanUpdate viewerCanLabel viewerCanAssign viewerCanSetMilestone
 blocking(first:50){totalCount nodes{` + refFields + `}} ` + holdsFields + ` duplicateOf{` + refFields + `}
 comments(last:50){totalCount nodes{id author{login} createdAt body}}`

func (i *issue) ticket() tracker.Ticket {
	status := statusOf(i.State, i.StateReason)
	t := tracker.Ticket{
		Key: i.key(), URL: link(i.URL), Title: tracker.Clean(i.Title, tracker.MaxTitle), IsEpic: i.SubIssuesSummary.Total > 0 && i.held() == "",
		Status: status.Name, State: status.State, CanGo: []string{}, People: []string{}, Parent: i.held(), BlockedBy: []tracker.Ref{}, Created: i.CreatedAt, Updated: i.UpdatedAt,
	}
	t.Labelled(i.Labels.raw())
	if i.Labels.unread() {
		t.More = append(t.More, tracker.FieldLabels)
	}
	for _, to := range moves(i) {
		t.CanGo = append(t.CanGo, to.Name)
	}
	t.Seen = map[string]string{}
	if seen := tracker.Seen(i.Title, t.Title); seen != t.Title {
		t.Seen[tracker.FieldTitle] = seen
	}
	if exact := i.planned(); exact != "" {
		shown := tracker.Clean(exact, tracker.MaxTitle)
		t.Extra = map[string][]string{fieldMilestone: {shown}}
		if seen := tracker.Seen(exact, shown); seen != shown {
			t.Seen[fieldMilestone] = seen
		}
	}
	if i.IssueType != nil {
		t.Type = tracker.Clean(i.IssueType.Name, tracker.MaxWord)
	}
	for _, who := range i.Assignees.Nodes {
		t.People = append(t.People, who.name())
	}
	for _, other := range i.BlockedBy.refs() {
		if !other.State.Closed() {
			t.BlockedBy = append(t.BlockedBy, other)
		}
	}
	// One that the login may not see has no name, and is there all the same.
	if i.BlockedBy.Total > len(i.BlockedBy.refs()) {
		t.More = append(t.More, tracker.FieldDepends)
	}
	if parts := i.SubIssuesSummary; parts.Total > 0 {
		t.Parts = &tracker.Parts{Total: parts.Total, Closed: parts.Completed}
	}
	return t
}

func (i *issue) detail() tracker.Detail {
	d := tracker.Detail{
		Ticket: i.ticket(), Text: tracker.Prose(i.Body), Members: i.SubIssues.refs(), DependsOn: i.BlockedBy.refs(), Blocks: i.Blocking.refs(),
		ReplacedBy: []tracker.Ref{}, Moves: []tracker.Status{}, Editable: []string{}, Comments: []tracker.Comment{}, MoreComments: i.Comments.Total > len(i.Comments.Nodes),
	}
	d.Exact = map[string]string{}
	if i.Title != d.Title {
		d.Exact[tracker.FieldTitle] = i.Title
	}
	if d.Seen[fieldMilestone] != "" {
		d.Exact[fieldMilestone] = i.planned()
	}
	if i.Blocking.Total > len(d.Blocks) {
		d.More = append(d.More, tracker.MoreBlocks)
	}
	if i.held() != "" {
		epic := i.Parent.value.ref()
		d.Epic = &epic
	}
	if i.DuplicateOf.key() != "" {
		d.ReplacedBy = append(d.ReplacedBy, i.DuplicateOf.ref())
	}
	for _, c := range i.Comments.Nodes {
		d.Comments = append(d.Comments, tracker.Comment{ID: c.ID, Author: c.Author.name(), At: c.CreatedAt, Text: tracker.Prose(c.Body)})
	}
	return d
}

// home is what the names of sessions show. An epic is in the group of its own issues.
func (i *issue) home() tracker.Home {
	out := tracker.Home{Ticket: i.ticket()}
	if i.held() != "" {
		out.Epic = i.Parent.value.ref()
	} else if out.Ticket.IsEpic {
		out.Epic = i.ref()
	}
	return out
}
