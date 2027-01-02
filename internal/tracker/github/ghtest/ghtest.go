// Package ghtest is a fake of the program gh, with a GitHub in a file. It answers "gh api graphql"
// only, and is strict about what it is asked.
package ghtest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// WorldEnv names the file.
const WorldEnv = "GHTEST_WORLD"

// Issue is one of the fake's.
type Issue struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Type      string    `json:"type"`
	Closed    string    `json:"closed"` // the reason, "" while open
	Labels    []string  `json:"labels"`
	People    []string  `json:"people"`
	Parent    string    `json:"parent"`
	Milestone string    `json:"milestone"`
	BlockedBy []string  `json:"blocked_by"`
	Comments  []Comment `json:"comments"`
	Events    []Event   `json:"events"`
	Created   string    `json:"created"`
	Updated   string    `json:"updated"`
	Locked    bool      `json:"locked"`
}

// Key is owner/repo#number.
func (i *Issue) Key() string { return i.Repo + "#" + strconv.Itoa(i.Number) }

// Comment is one on an issue.
type Comment struct{ Author, Text, At string }

// Event is one of an issue's timeline, by GitHub's name.
type Event struct {
	Type, Who, At, From, To string
}

// Repo is a repository.
type Repo struct {
	Name       string   `json:"name"`
	Permission string   `json:"permission"`
	Labels     []string `json:"labels"`
	Milestones []string `json:"milestones"` // the open ones
	NoIssues   bool     `json:"no_issues"`
	Archived   bool     `json:"archived"`
}

// World is what the fake GitHub has, and how it behaves.
type World struct {
	Login  string   `json:"login"`
	Users  []string `json:"users"`
	Repos  []*Repo  `json:"repos"`
	Issues []*Issue `json:"issues"`
	// Mode is "", or how all requests fail: logged_out, refused, limited, limited_body, forbidden, sso, partial, scope, saml, broken, html,
	// offline, slow. null answers with an error and no data, and holes with one beside the data of the first.
	Mode string `json:"mode"`
	// ModeFrom is the number of the first request that meets Mode; 0 for all.
	ModeFrom int `json:"mode_from"`
	// NoLabels fails for the labels of an issue alone: they are null, with an error beside the data.
	NoLabels bool `json:"no_labels"`
	// Hole is a field of an issue that GitHub fails to tell: it is null, with an error for it beside the data.
	Hole string `json:"hole"`
	// Hidden are the keys of issues that the login may not see: they are counted in lists, and null.
	Hidden []string `json:"hidden"`
	// Left are the keys of issues that lists leave out in the same way, and that can be read by themselves.
	Left []string `json:"left"`
	// Next is what happens to the next write only: other (another blocker goes, and the wanted one is Left out), drop, silence, cut (only a part of a comment
	// arrives), no_labels (it is done, and the answer has none), hole:NAME (the answer has that Hole)
	// or mode:NAME (it is done, and all after it meet that Mode).
	Next     string `json:"next"`
	Requests int    `json:"requests"`
	Writes   int    `json:"writes"`
	// Wrong is what a request should not have been.
	Wrong []string `json:"wrong"`
	Clock int      `json:"clock"`
}

// Issue returns the one of that key, or nil.
func (w *World) Issue(key string) *Issue {
	for _, i := range w.Issues {
		if strings.EqualFold(i.Key(), key) {
			return i
		}
	}
	return nil
}

func (w *World) now() string {
	w.Clock++
	return time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC).Add(time.Duration(w.Clock) * time.Second).Format(time.RFC3339)
}

// Rename changes a title as somebody else would.
func (w *World) Rename(i *Issue, title, who string) {
	i.Events = append(i.Events, Event{Type: "RenamedTitleEvent", Who: who, At: w.now(), From: i.Title, To: title})
	i.Title, i.Updated = title, w.now()
}

// Update reads the world, lets change change it, and writes it. Others wait meanwhile.
func Update(file string, change func(w *World)) error {
	lock, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	w := &World{}
	raw, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(raw, w)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	change(w)
	if raw, err = json.MarshalIndent(w, "", "  "); err != nil {
		return err
	}
	return os.WriteFile(file, raw, 0o600)
}

var wantArgs = []string{"api", "-i", "--hostname", "github.com", "graphql", "--input", "-"}

// Main is the program: it answers one request and returns the exit code.
func Main(args []string, in io.Reader, out io.Writer) int {
	code := 1
	err := Update(os.Getenv(WorldEnv), func(w *World) {
		w.Requests++
		defer func() {
			if wrong := recover(); wrong != nil {
				w.Wrong = append(w.Wrong, fmt.Sprint(wrong))
			}
		}()
		if !slices.Equal(args, wantArgs) {
			panic(fmt.Sprintf("the arguments are %q", args))
		}
		code = w.serve(in, out)
	})
	if err != nil {
		return 1
	}
	return code
}

func (w *World) serve(in io.Reader, out io.Writer) int {
	say := func(status, body string, headers ...string) {
		fmt.Fprintf(out, "HTTP/2.0 %s\r\n%s\r\n%s", status, strings.Join(append(headers, ""), "\r\n"), body)
	}
	const refusal = `{"message":"no"}`
	mode := w.Mode
	if w.Requests < w.ModeFrom {
		mode = ""
	}
	switch mode {
	case "logged_out":
		return 4
	case "offline":
		return 1
	case "slow":
		time.Sleep(time.Minute)
	case "refused":
		say("401 Unauthorized", refusal)
		return 1
	case "limited":
		say("403 Forbidden", refusal, "Retry-After: 120")
		return 1
	case "limited_body":
		say("200 OK", `{"data":null,"errors":[{"type":"RATE_LIMITED"}]}`)
		return 1
	case "null":
		say("200 OK", `{"data":null,"errors":[{"message":"Something went wrong"}]}`)
		return 1
	case "forbidden":
		say("403 Forbidden", refusal)
		return 1
	case "sso":
		say("403 Forbidden", refusal, "X-GitHub-SSO: required; url=https://github.com/orgs/demo/sso")
		return 1
	case "partial":
		say("403 Forbidden", refusal, "X-GitHub-SSO: partial-results; organizations=1")
		return 1
	case "scope":
		say("200 OK", `{"data":null,"errors":[{"type":"INSUFFICIENT_SCOPES"}]}`)
		return 1
	case "saml":
		say("200 OK", `{"data":{"repository":null},"errors":[{"type":"FORBIDDEN","path":["repository"],"extensions":{"saml_failure":true}}]}`)
		return 1
	case "broken":
		say("502 Bad Gateway", "")
		return 1
	case "html":
		say("200 OK", "<html>")
		return 0
	}
	var request struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	decoder := json.NewDecoder(in)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		panic("the request is no JSON: " + err.Error())
	}
	kind, of := parse(request.Query, request.Variables)
	answer, failed, silent := w.run(kind, of)
	if silent {
		return 1
	}
	body := map[string]any{"data": answer}
	code := 0
	if data, ok := answer.(map[string]any); ok && w.Mode == "holes" {
		for name := range data {
			if name != "r0" {
				data[name] = nil
			}
		}
		failed = "SERVICE_UNAVAILABLE"
	}
	if w.NoLabels {
		failed = "SERVICE_UNAVAILABLE"
	}
	if w.Hole != "" {
		failed = "SERVICE_UNAVAILABLE"
		path := []any{of[0].alias}
		if len(of[0].of) > 0 {
			path = append(path, of[0].of[0].alias)
		}
		body["errors"], code = []any{map[string]any{"type": failed, "path": append(path, w.Hole)}}, 1
	} else if failed != "" {
		body["errors"], code = []any{map[string]any{"type": failed}}, 1
	}
	say("200 OK", text(body), "Content-Type: application/json")
	return code
}

type refused string

func (w *World) run(kind string, of []field) (data any, failed string, silent bool) {
	defer func() {
		if r := recover(); r != nil {
			kind, ok := r.(refused)
			if !ok {
				panic(r)
			}
			data, failed = map[string]any{of[0].alias: nil}, string(kind)
		}
	}()
	if kind == "mutation" {
		if len(of) != 1 {
			panic("more than one change in a request")
		}
		w.Writes++
		next := w.Next
		w.Next = ""
		mutations := w.mutations(next == "drop", next == "cut")
		if name, ok := strings.CutPrefix(next, "hole:"); ok {
			w.Hole = name
		}
		if name, ok := strings.CutPrefix(next, "mode:"); ok {
			w.Mode = name
		}
		if next == "other" {
			mutations = w.mutations(true, false)
			input := of[0].args["input"].(map[string]any)
			wanted := strings.TrimPrefix(input["blockingIssueId"].(string), "I_")
			w.Issue(strings.TrimPrefix(input["issueId"].(string), "I_")).BlockedBy = []string{wanted}
			w.Left = append(w.Left, wanted)
		}
		if before := w.NoLabels; next == "no_labels" {
			w.NoLabels = true
			defer func() { w.NoLabels = before }()
		}
		data = answer(mutations, of)
		return data, "", next == "silence"
	}
	root := object{"__typename": "Query", "viewer": object{"__typename": "User", "login": w.Login}}
	root["repository"] = resolver(func(args map[string]any) any {
		for _, r := range w.Repos {
			if strings.EqualFold(r.Name, fmt.Sprint(args["owner"], "/", args["name"])) {
				return w.repo(r)
			}
		}
		failed = "NOT_FOUND"
		return nil
	})
	root["user"] = resolver(func(args map[string]any) any {
		if login := args["login"].(string); slices.Contains(w.Users, login) {
			return object{"__typename": "User", "id": "U_" + login, "login": login}
		}
		failed = "NOT_FOUND"
		return nil
	})
	root["search"] = resolver(func(args map[string]any) any {
		if args["type"] != "ISSUE" {
			panic("a search for something else")
		}
		found := w.search(args["query"].(string))
		return connection(found)(map[string]any{"first": args["first"], "after": args["after"]})
	})
	return answer(root, of), failed, false
}

func (w *World) search(query string) []object {
	words, rest, quoted := query, "", false
	if before, after, ok := strings.Cut(query, `"`); ok {
		inside, end, closed := strings.Cut(after, `"`)
		if !closed || strings.Contains(end, `"`) {
			panic("a search with odd quotes: " + query)
		}
		words, rest, quoted = before+end, strings.ToLower(inside), true
	}
	keep := func(*Issue) bool { return true }
	repos := []string{} // one of them
	for _, word := range strings.Fields(words) {
		last := keep
		switch {
		case word == "is:issue" || word == "archived:false" || word == "sort:updated-desc":
		case word == "is:open":
			keep = func(i *Issue) bool { return last(i) && i.Closed == "" }
		case word == "assignee:@me":
			keep = func(i *Issue) bool { return last(i) && slices.Contains(i.People, w.Login) }
		case strings.HasPrefix(word, "repo:"):
			repos = append(repos, word[5:])
		default:
			panic("a search with the word " + word)
		}
	}
	found := []*Issue{}
	for _, i := range w.Issues {
		in := len(repos) == 0 || slices.ContainsFunc(repos, func(r string) bool { return strings.EqualFold(r, i.Repo) })
		if in && keep(i) && (!quoted || strings.Contains(strings.ToLower(i.Title+"\n"+i.Body), rest)) {
			found = append(found, i)
		}
	}
	slices.SortStableFunc(found, func(a, b *Issue) int { return strings.Compare(b.Updated, a.Updated) })
	out := []object{}
	for _, i := range found {
		out = append(out, w.issue(i))
	}
	return out
}

func (w *World) may(repo, what string) bool {
	i := slices.IndexFunc(w.Repos, func(r *Repo) bool { return r.Name == repo })
	order := []string{"READ", "TRIAGE", "WRITE", "MAINTAIN", "ADMIN"}
	return slices.Index(order, w.Repos[i].Permission) >= slices.Index(order, what)
}

func (w *World) repo(r *Repo) object {
	labels, users := []object{}, []object{}
	for _, label := range r.Labels {
		labels = append(labels, object{"__typename": "Label", "name": label})
	}
	for _, login := range w.Users {
		users = append(users, person(login))
	}
	return object{
		"__typename": "Repository", "id": "R_" + r.Name, "nameWithOwner": r.Name, "viewerPermission": r.Permission, "hasIssuesEnabled": !r.NoIssues, "isArchived": r.Archived,
		"labels": resolver(func(args map[string]any) any {
			delete(args, "orderBy")
			return connection(labels)(args)
		}),
		"assignableUsers": connection(users),
		"milestones": resolver(func(args map[string]any) any {
			if args["states"] != "OPEN" {
				panic("milestones that are not open")
			}
			words, _ := args["query"].(string)
			delete(args, "states")
			delete(args, "query")
			found := []object{}
			for _, title := range r.Milestones {
				if strings.Contains(strings.ToLower(title), strings.ToLower(words)) {
					found = append(found, planned(title))
				}
			}
			return connection(found)(args)
		}),
		"label": resolver(func(args map[string]any) any {
			for _, label := range r.Labels {
				if strings.EqualFold(label, args["name"].(string)) {
					return object{"__typename": "Label", "id": "L_" + label}
				}
			}
			return nil
		}),
		"issue": resolver(func(args map[string]any) any {
			if i := w.Issue(r.Name + "#" + fmt.Sprint(args["number"])); i != nil && !slices.Contains(w.Hidden, i.Key()) {
				return w.issue(i)
			}
			return nil
		}),
	}
}

// place is what an issue says of its repository.
func (w *World) place(repo string) object {
	i := slices.IndexFunc(w.Repos, func(r *Repo) bool { return r.Name == repo })
	return object{"__typename": "Repository", "nameWithOwner": repo, "viewerPermission": w.Repos[i].Permission, "isArchived": w.Repos[i].Archived}
}

func planned(title string) object {
	return object{"__typename": "Milestone", "id": "M_" + title, "title": title}
}

func person(login string) object {
	if login == "" {
		return nil
	}
	return object{"__typename": "User", "login": login}
}

func (w *World) refs(keys []string) (out []object) {
	for _, key := range keys {
		if slices.Contains(w.Hidden, key) || slices.Contains(w.Left, key) {
			out = append(out, nil)
		} else if i := w.Issue(key); i != nil {
			out = append(out, w.issue(i))
		}
	}
	return out
}

func (w *World) issue(i *Issue) object {
	labels, people, comments, events := []object{}, []object{}, []object{}, []object{}
	for _, label := range i.Labels {
		labels = append(labels, object{"__typename": "Label", "id": "L_" + label, "name": label})
	}
	for _, login := range i.People {
		people = append(people, person(login))
	}
	for n, c := range i.Comments {
		comments = append(comments, object{"__typename": "IssueComment", "id": fmt.Sprint("C_", n), "author": person(c.Author), "createdAt": c.At, "body": c.Text})
	}
	for _, e := range i.Events {
		o := object{"__typename": e.Type, "createdAt": e.At, "actor": person(e.Who)}
		switch e.Type {
		case "RenamedTitleEvent":
			o["previousTitle"], o["currentTitle"] = e.From, e.To
		case "ClosedEvent":
			o["stateReason"] = e.To
		case "LabeledEvent", "UnlabeledEvent":
			o["label"] = object{"__typename": "Label", "name": e.From + e.To}
		case "AssignedEvent", "UnassignedEvent":
			o["assignee"] = person(e.From + e.To)
		}
		events = append(events, o)
	}
	var subs, blocking []string
	closed := 0
	for _, other := range w.Issues {
		if other.Parent == i.Key() {
			subs = append(subs, other.Key())
			if other.Closed != "" {
				closed++
			}
		}
		if slices.Contains(other.BlockedBy, i.Key()) {
			blocking = append(blocking, other.Key())
		}
	}
	lazy := func(keys []string) resolver {
		return func(args map[string]any) any { return connection(w.refs(keys))(args) }
	}
	state, may := "OPEN", w.may(i.Repo, "TRIAGE")
	var reason any
	if i.Closed != "" {
		state, reason = "CLOSED", i.Closed
	}
	o := object{
		"__typename": "Issue", "id": "I_" + i.Key(), "number": i.Number, "title": i.Title, "url": "https://github.com/" + i.Repo + "/issues/" + strconv.Itoa(i.Number),
		"state": state, "stateReason": reason, "locked": i.Locked, "repository": w.place(i.Repo), "createdAt": i.Created, "updatedAt": i.Updated, "issueType": nil,
		"parent": resolver(func(map[string]any) any {
			if p := w.Issue(i.Parent); p != nil && !slices.Contains(w.Hidden, i.Parent) {
				return w.issue(p)
			}
			return nil
		}),
		"labels": connection(labels), "assignees": connection(people), "subIssuesSummary": object{"total": len(subs), "completed": closed},
		"blockedBy": lazy(i.BlockedBy), "blocking": lazy(blocking), "subIssues": lazy(subs), "duplicateOf": nil, "body": i.Body, "comments": connection(comments),
		"viewerCanUpdate": may, "viewerCanLabel": may, "viewerCanAssign": may, "viewerCanSetMilestone": may, "milestone": nil, "viewerCanClose": may && state == "OPEN", "viewerCanReopen": may && state == "CLOSED",
		"timelineItems": resolver(func(args map[string]any) any {
			delete(args, "itemTypes")
			return connection(events)(args)
		}),
		"userContentEdits": connection([]object{}),
	}
	if w.NoLabels {
		o["labels"] = resolver(func(map[string]any) any { return nil })
	}
	if i.Milestone != "" {
		o["milestone"] = planned(i.Milestone)
	}
	if w.Hole != "" {
		o[w.Hole] = resolver(func(map[string]any) any { return nil })
	}
	if i.Type != "" {
		o["issueType"] = object{"__typename": "IssueType", "name": i.Type}
	}
	return o
}

// mutations are the changes that the fake knows. With drop they say what was, and do nothing.
func (w *World) mutations(drop, cut bool) object {
	of := func(input map[string]any, id string, right string) *Issue {
		i := w.Issue(strings.TrimPrefix(input[id].(string), "I_"))
		if i == nil {
			panic(refused("NOT_FOUND"))
		}
		if !w.may(i.Repo, right) {
			panic(refused("FORBIDDEN"))
		}
		delete(input, id)
		return i
	}
	call := func(node string, do func(input map[string]any) *Issue) resolver {
		return func(args map[string]any) any {
			input := args["input"].(map[string]any)
			i := do(input)
			if len(input) > 0 {
				panic(fmt.Sprintf("a change with more than it takes: %v", input))
			}
			if !drop {
				i.Updated = w.now()
			}
			return object{"__typename": "Payload", node: w.issue(i)}
		}
	}
	take := func(input map[string]any, name string) string {
		value := input[name].(string)
		delete(input, name)
		return value
	}
	list := func(input map[string]any, name, prefix string) (out []string) {
		values, _ := input[name].([]any)
		for _, value := range values {
			out = append(out, strings.TrimPrefix(value.(string), prefix))
		}
		delete(input, name)
		return out
	}
	without := func(all, some []string) []string {
		return slices.DeleteFunc(slices.Clone(all), func(s string) bool { return slices.Contains(some, s) })
	}
	edit := func(node, id, values, prefix string, add bool, of2 func(*Issue) *[]string) resolver {
		return call(node, func(input map[string]any) *Issue {
			i := of(input, id, "TRIAGE")
			names, target := list(input, values, prefix), of2(i)
			if !drop {
				rest := without(*target, names)
				if add {
					rest = append(rest, names...)
				}
				*target = rest
			}
			return i
		})
	}
	labels, people := func(i *Issue) *[]string { return &i.Labels }, func(i *Issue) *[]string { return &i.People }
	// pair reads the two issues of a relation: the first is the one that is changed.
	pair := func(args map[string]any, second string) (*Issue, *Issue, map[string]any) {
		input := args["input"].(map[string]any)
		return of(input, "issueId", "TRIAGE"), of(input, second, "READ"), input
	}
	related := func(node string, a, b *Issue) object {
		a.Updated = w.now()
		return object{"__typename": "Payload", "issue": w.issue(a), node: w.issue(b)}
	}
	return object{
		"__typename": "Mutation",
		"addSubIssue": resolver(func(args map[string]any) any {
			a, b, input := pair(args, "subIssueId")
			replace, _ := input["replaceParent"].(bool)
			if b.Parent != "" && (!replace || b.Parent == a.Key()) {
				panic(refused("VALIDATION"))
			}
			for up := a; up != nil; up = w.Issue(up.Parent) {
				if up == b {
					panic(refused("VALIDATION"))
				}
			}
			if !drop {
				b.Parent = a.Key()
			}
			return related("subIssue", a, b)
		}),
		"removeSubIssue": resolver(func(args map[string]any) any {
			a, b, _ := pair(args, "subIssueId")
			if b.Parent == a.Key() && !drop { // one that is not there is no error
				b.Parent = ""
			}
			return related("subIssue", a, b)
		}),
		"addBlockedBy": resolver(func(args map[string]any) any {
			a, b, _ := pair(args, "blockingIssueId")
			if a == b || slices.Contains(a.BlockedBy, b.Key()) || slices.Contains(b.BlockedBy, a.Key()) {
				panic(refused("VALIDATION"))
			}
			if !drop {
				a.BlockedBy = append(a.BlockedBy, b.Key())
			}
			return related("blockingIssue", a, b)
		}),
		"removeBlockedBy": resolver(func(args map[string]any) any {
			a, b, _ := pair(args, "blockingIssueId")
			if !drop {
				a.BlockedBy = without(a.BlockedBy, []string{b.Key()})
			}
			return related("blockingIssue", a, b)
		}),
		"updateIssue": call("issue", func(input map[string]any) *Issue {
			i := of(input, "id", "TRIAGE")
			if id, ok := input["milestoneId"]; ok {
				delete(input, "milestoneId")
				title, _ := id.(string) // null takes it away
				if !drop {
					i.Milestone = strings.TrimPrefix(title, "M_")
				}
			}
			for name := range input {
				value := take(input, name)
				switch {
				case drop:
				case name == "title":
					w.Rename(i, value, w.Login)
				case name == "body":
					i.Body = value
				default:
					panic("updateIssue with " + name)
				}
			}
			return i
		}),
		"closeIssue": call("issue", func(input map[string]any) *Issue {
			i, reason := of(input, "issueId", "TRIAGE"), take(input, "stateReason")
			if !drop {
				i.Closed = reason
				i.Events = append(i.Events, Event{Type: "ClosedEvent", Who: w.Login, At: w.now(), To: reason})
			}
			return i
		}),
		"reopenIssue": call("issue", func(input map[string]any) *Issue {
			i := of(input, "issueId", "TRIAGE")
			if !drop {
				i.Closed = ""
			}
			return i
		}),
		"addLabelsToLabelable":          edit("labelable", "labelableId", "labelIds", "L_", true, labels),
		"removeLabelsFromLabelable":     edit("labelable", "labelableId", "labelIds", "L_", false, labels),
		"addAssigneesToAssignable":      edit("assignable", "assignableId", "assigneeIds", "U_", true, people),
		"removeAssigneesFromAssignable": edit("assignable", "assignableId", "assigneeIds", "U_", false, people),
		"addComment": resolver(func(args map[string]any) any {
			input := args["input"].(map[string]any)
			i, text := of(input, "subjectId", "READ"), take(input, "body")
			if cut {
				text = text[:len(text)/2]
			}
			if drop {
				return object{"__typename": "Payload", "subject": w.issue(i), "commentEdge": nil}
			}
			i.Comments = append(i.Comments, Comment{Author: w.Login, Text: text, At: w.now()})
			i.Updated = w.now()
			node := object{"__typename": "IssueComment", "id": fmt.Sprint("C_", len(i.Comments)-1), "body": text}
			return object{"__typename": "Payload", "subject": w.issue(i), "commentEdge": object{"__typename": "Edge", "node": node}}
		}),
		"createIssue": call("issue", func(input map[string]any) *Issue {
			repo := strings.TrimPrefix(take(input, "repositoryId"), "R_")
			i := &Issue{Repo: repo, Title: take(input, "title"), Body: take(input, "body")}
			for _, other := range w.Issues {
				if other.Repo == repo {
					i.Number = max(i.Number, other.Number)
				}
			}
			i.Number++
			if id, ok := input["parentIssueId"]; ok {
				i.Parent = strings.TrimPrefix(id.(string), "I_")
				delete(input, "parentIssueId")
			}
			if id, ok := input["milestoneId"]; ok {
				i.Milestone = strings.TrimPrefix(id.(string), "M_")
				delete(input, "milestoneId")
			}
			given := [][]string{list(input, "labelIds", "L_"), list(input, "assigneeIds", "U_")}
			if w.may(repo, "TRIAGE") {
				i.Labels, i.People = given[0], given[1]
			}
			w.Issues = append(w.Issues, i)
			return i
		}),
	}
}
