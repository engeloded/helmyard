package jira

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Full is a ticket with what only its own page shows.
type Full struct {
	Issue
	// ID is Jira's number of the ticket. See Client.Wrote.
	ID string
	// StatusName and PriorityName are the names exactly as Jira has them, and the ids say which they are:
	// two can look the same.
	StatusName, PriorityName string
	StatusID, PriorityID     string
	// Summary is the title exactly as Jira has it, to compare and to write.
	Summary     string
	Description json.RawMessage // in Atlassian's document format, or null
	// AllLabels are the labels exactly as Jira has them.
	AllLabels []string
}

// Note is a comment.
type Note struct {
	ID, Author, Created string
	Body                json.RawMessage
}

type wireNote struct {
	ID     string `json:"id"`
	Author *struct {
		Name string `json:"displayName"`
	} `json:"author"`
	Created string          `json:"created"`
	Body    json.RawMessage `json:"body"`
}

// NoteCount is how many of the newest comments are read.
const NoteCount = 50

func issuePath(key string, more ...string) string {
	return "/rest/api/3/issue/" + strings.Join(append([]string{url.PathEscape(key)}, more...), "/")
}

// Read returns one ticket with its description.
func (c *Client) Read(ctx context.Context, login Login, key string) (Full, error) {
	var raw struct {
		ID     string          `json:"id"`
		Key    string          `json:"key"`
		Fields json.RawMessage `json:"fields"`
	}
	if err := c.do(ctx, login, http.MethodGet, issuePath(key)+"?fields="+strings.Join(fields, ",")+",description", nil, &raw); err != nil {
		return Full{}, err
	}
	var listed wireFields
	var more struct {
		Summary     string          `json:"summary"`
		Description json.RawMessage `json:"description"`
		Labels      []string        `json:"labels"`
	}
	if json.Unmarshal(raw.Fields, &listed) != nil || json.Unmarshal(raw.Fields, &more) != nil {
		return Full{}, failed(ReasonBadAnswer)
	}
	found := issues([]wireIssue{{Key: raw.Key, Fields: listed}})
	if len(found) == 0 {
		return Full{}, failed(ReasonBadAnswer)
	}
	full := Full{Issue: found[0], ID: raw.ID, Summary: more.Summary, Description: more.Description, AllLabels: more.Labels,
		StatusName: listed.Status.Name, StatusID: listed.Status.ID}
	if listed.Priority != nil {
		full.PriorityName, full.PriorityID = listed.Priority.Name, listed.Priority.ID
	}
	return full, nil
}

// Notes returns the ticket's newest comments, the oldest of them first, and whether there are more.
func (c *Client) Notes(ctx context.Context, login Login, key string) (out []Note, more bool, err error) {
	var notes struct {
		Total    int        `json:"total"`
		Comments []wireNote `json:"comments"`
	}
	if err := c.do(ctx, login, http.MethodGet, issuePath(key, "comment")+"?orderBy=-created&maxResults=50", nil, &notes); err != nil {
		return nil, false, err
	}
	for i := len(notes.Comments) - 1; i >= 0; i-- { // the oldest first, as one reads
		n := notes.Comments[i]
		note := Note{ID: Clean(n.ID, maxText), Created: Clean(n.Created, maxText), Body: n.Body}
		if n.Author != nil {
			note.Author = Clean(n.Author.Name, maxText)
		}
		out = append(out, note)
	}
	return out, notes.Total > len(notes.Comments), nil
}

// Editable are the names of the fields that this login can edit on the ticket now.
func (c *Client) Editable(ctx context.Context, login Login, key string) ([]string, error) {
	var answer struct {
		Fields map[string]json.RawMessage `json:"fields"`
	}
	if err := c.do(ctx, login, http.MethodGet, issuePath(key, "editmeta"), nil, &answer); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(answer.Fields)), nil
}

// Priority is one that a ticket can be given.
type Priority struct{ ID, Name string }

// Allowed are the priorities that the ticket can be given, their names cleaned.
func (c *Client) Allowed(ctx context.Context, login Login, key string) ([]Priority, error) {
	var answer struct {
		Fields struct {
			Priority struct {
				Values []wireName `json:"allowedValues"`
			} `json:"priority"`
		} `json:"fields"`
	}
	if err := c.do(ctx, login, http.MethodGet, issuePath(key, "editmeta"), nil, &answer); err != nil {
		return nil, err
	}
	var out []Priority
	for _, v := range answer.Fields.Priority.Values {
		out = append(out, Priority{v.ID, Clean(v.Name, maxText)})
	}
	return out, nil
}

// Move is a transition that the ticket can take now.
type Move struct {
	ID string
	// To is the status that it leads to, and ToID says which one that is.
	To, ToID, Category string
	// Asks says that Jira wants more fields for it.
	Asks bool
}

// Moves are the ticket's transitions for this login.
func (c *Client) Moves(ctx context.Context, login Login, key string) ([]Move, error) {
	var answer struct {
		Transitions []struct {
			ID     string     `json:"id"`
			To     wireStatus `json:"to"`
			Fields map[string]struct {
				Required   bool `json:"required"`
				HasDefault bool `json:"hasDefaultValue"`
			} `json:"fields"`
		} `json:"transitions"`
	}
	if err := c.do(ctx, login, http.MethodGet, issuePath(key, "transitions")+"?expand=transitions.fields", nil, &answer); err != nil {
		return nil, err
	}
	var out []Move
	for _, t := range answer.Transitions {
		move := Move{ID: t.ID, To: Clean(t.To.Name, maxText), ToID: t.To.ID, Category: Clean(t.To.Category.Key, maxText)}
		for _, field := range t.Fields {
			move.Asks = move.Asks || field.Required && !field.HasDefault
		}
		out = append(out, move)
	}
	return out, nil
}

// Take makes a transition.
func (c *Client) Take(ctx context.Context, login Login, key, id string) error {
	return c.send(ctx, login, http.MethodPost, issuePath(key, "transitions"), map[string]any{"transition": map[string]string{"id": id}}, nil)
}

// Edit sets fields, and adds to and removes from others, in Jira's own form.
func (c *Client) Edit(ctx context.Context, login Login, key string, set, update map[string]any) error {
	body := map[string]any{}
	if len(set) > 0 {
		body["fields"] = set
	}
	if len(update) > 0 {
		body["update"] = update
	}
	return c.send(ctx, login, http.MethodPut, issuePath(key), body, nil)
}

// Make creates a ticket and returns its key.
func (c *Client) Make(ctx context.Context, login Login, fields map[string]any) (string, error) {
	var made struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := c.send(ctx, login, http.MethodPost, "/rest/api/3/issue", map[string]any{"fields": fields}, &made); err != nil {
		return "", err
	}
	if !ValidKey(made.Key) {
		return "", failed(ReasonBadAnswer)
	}
	c.Wrote(made.ID)
	return made.Key, nil
}

// Say adds a comment, whose text is in Atlassian's document format. Jira answers with the comment
// as it is stored, which is returned; without it nobody knows whether it is.
func (c *Client) Say(ctx context.Context, login Login, key string, body any) (json.RawMessage, error) {
	var made wireNote
	if err := c.send(ctx, login, http.MethodPost, issuePath(key, "comment"), map[string]any{"body": body}, &made); err != nil {
		return nil, err
	}
	if made.ID == "" || len(made.Body) == 0 || string(made.Body) == "null" {
		return nil, failed(ReasonBadAnswer)
	}
	return made.Body, nil
}

// send is do for what changes something. A nil *Error does not become an error that is not nil.
func (c *Client) send(ctx context.Context, login Login, method, path string, in, into any) error {
	if err := c.do(ctx, login, method, path, in, into); err != nil {
		return err
	}
	return nil
}

// Step is one entry of a ticket's changelog.
type Step struct {
	Author, Created string
	Items           []struct {
		Field string `json:"field"`
		From  string `json:"fromString"`
		To    string `json:"toString"`
	}
}

// maxSteps is how many entries of a changelog are read.
const maxSteps = 100

// Changelog returns the newest entries, the oldest of them first, and whether there are more.
func (c *Client) Changelog(ctx context.Context, login Login, key string) ([]Step, bool, error) {
	type page struct {
		Total  int `json:"total"`
		Values []struct {
			Author *struct {
				Name string `json:"displayName"`
			} `json:"author"`
			Created string          `json:"created"`
			Items   json.RawMessage `json:"items"`
		} `json:"values"`
	}
	read := func(start string) (page, error) {
		var p page
		if err := c.do(ctx, login, http.MethodGet, issuePath(key, "changelog")+"?maxResults=100&startAt="+start, nil, &p); err != nil {
			return p, err
		}
		return p, nil
	}
	found, err := read("0")
	if err != nil {
		return nil, false, err
	}
	// Jira gives the oldest first, so the newest are on the last page.
	if found.Total > maxSteps {
		if found, err = read(strconv.Itoa(found.Total - maxSteps)); err != nil {
			return nil, false, err
		}
	}
	var out []Step
	for _, v := range found.Values {
		step := Step{Created: Clean(v.Created, maxText)}
		if v.Author != nil {
			step.Author = Clean(v.Author.Name, maxText)
		}
		if json.Unmarshal(v.Items, &step.Items) != nil {
			return nil, false, failed(ReasonBadAnswer)
		}
		out = append(out, step)
	}
	return out, found.Total > maxSteps, nil
}

// Priorities are the names of the site's priorities, the most urgent first.
func (c *Client) Priorities(ctx context.Context, login Login) ([]string, error) {
	return c.names(ctx, login, "/rest/api/3/priority")
}

// Project is what a new ticket and a board of the project need to know.
type Project struct {
	Name  string
	Types []string // for a new ticket, without subtasks
	// Lacks are, by type, the fields of description, priority and labels that a new ticket of it has not.
	Lacks map[string][]string
	// MoreTypes says that not every type was looked at.
	MoreTypes bool
	Statuses  []ProjectStatus
	Create    bool
	Edit      bool
	Move      bool
	Comment   bool
}

// ProjectStatus is one of a project's, with its category.
type ProjectStatus struct{ Name, Category string }

// given are the fields that a new ticket can bring along.
var given = []string{"project", "issuetype", "summary", "description", "priority", "labels"}

// maxTypes bounds the types that are asked about, each with a request of its own.
const maxTypes = 20

// optional are the fields of a new ticket that a type may be without.
var optional = []string{"description", "priority", "labels"}

// creatable sets the types whose required fields are all given, what each of them is without, and
// whether there are more types than were looked at.
func (c *Client) creatable(ctx context.Context, login Login, project string, out *Project) error {
	path := "/rest/api/3/issue/createmeta/" + url.PathEscape(project) + "/issuetypes"
	type kind struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Subtask bool   `json:"subtask"`
	}
	var types struct {
		Total int    `json:"total"`
		Types []kind `json:"issueTypes"`
	}
	if err := c.do(ctx, login, http.MethodGet, path, nil, &types); err != nil {
		return err
	}
	all := len(types.Types)
	usable := slices.DeleteFunc(types.Types, func(t kind) bool { return t.Subtask || Clean(t.Name, maxText) == "" })
	out.MoreTypes = types.Total > all || len(usable) > maxTypes
	out.Lacks = map[string][]string{}
	for _, t := range usable[:min(len(usable), maxTypes)] {
		name := Clean(t.Name, maxText)
		var fields struct {
			Total  int `json:"total"`
			Fields []struct {
				ID         string `json:"fieldId"`
				Required   bool   `json:"required"`
				HasDefault bool   `json:"hasDefaultValue"`
			} `json:"fields"`
		}
		if err := c.do(ctx, login, http.MethodGet, path+"/"+url.PathEscape(t.ID)+"?maxResults=200", nil, &fields); err != nil {
			return err
		}
		asks := fields.Total > len(fields.Fields) // one that is not seen could be required
		has := []string{}
		for _, f := range fields.Fields {
			asks = asks || f.Required && !f.HasDefault && !slices.Contains(given, f.ID)
			has = append(has, f.ID)
		}
		if asks {
			continue
		}
		out.Types = append(out.Types, name)
		for _, field := range optional {
			if !slices.Contains(has, field) {
				out.Lacks[name] = append(out.Lacks[name], field)
			}
		}
	}
	return nil
}

// may asks what the login can do in one place.
func (c *Client) may(ctx context.Context, login Login, where string) (map[string]bool, error) {
	var answer struct {
		Permissions map[string]struct {
			Have bool `json:"havePermission"`
		} `json:"permissions"`
	}
	ask := "/rest/api/3/mypermissions?permissions=CREATE_ISSUES,EDIT_ISSUES,TRANSITION_ISSUES,ADD_COMMENTS&" + where
	if err := c.do(ctx, login, http.MethodGet, ask, nil, &answer); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for name, permission := range answer.Permissions {
		out[name] = permission.Have
	}
	return out, nil
}

// CanComment asks whether the login can comment on the ticket.
func (c *Client) CanComment(ctx context.Context, login Login, key string) (bool, error) {
	have, err := c.may(ctx, login, "issueKey="+url.QueryEscape(key))
	return have["ADD_COMMENTS"], err
}

// Project reads a project and what the login may do there, and for write what can be created.
func (c *Client) Project(ctx context.Context, login Login, key string, write bool) (Project, error) {
	var about struct {
		Name string `json:"name"`
	}
	path := "/rest/api/3/project/" + url.PathEscape(key)
	if err := c.do(ctx, login, http.MethodGet, path, nil, &about); err != nil {
		return Project{}, err
	}
	var types []struct {
		Statuses []wireStatus `json:"statuses"`
	}
	if err := c.do(ctx, login, http.MethodGet, path+"/statuses", nil, &types); err != nil {
		return Project{}, err
	}
	have, err := c.may(ctx, login, "projectKey="+url.QueryEscape(key))
	if err != nil {
		return Project{}, err
	}
	out := Project{Name: Clean(about.Name, maxText), Create: have["CREATE_ISSUES"], Edit: have["EDIT_ISSUES"], Move: have["TRANSITION_ISSUES"], Comment: have["ADD_COMMENTS"]}
	if out.Create && write {
		if err = c.creatable(ctx, login, key, &out); err != nil {
			return Project{}, err
		}
	}
	seen := map[string]bool{}
	for _, t := range types {
		for _, status := range t.Statuses {
			one := ProjectStatus{Clean(status.Name, maxText), Clean(status.Category.Key, maxText)}
			if one.Name != "" && !seen[one.Name] {
				seen[one.Name] = true
				out.Statuses = append(out.Statuses, one)
			}
		}
	}
	return out, nil
}
