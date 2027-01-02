package jiratest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const api = "/rest/api/3/"

// Statuses are those of every project, with their categories.
var Statuses = [][2]string{{"To Do", "new"}, {"In Progress", "indeterminate"}, {"Done", "done"}, {"Released", "done"}}

// Priorities are those of the site.
var Priorities = []string{"Highest", "High", "Medium", "Low"}

// askingStatus is the one whose transition wants another field.
const askingStatus = "Released"

// NextWrite says what happens to the next write only: "drop" takes it and does nothing, and
// "silence" does it and gives no answer. "cut" keeps only the first paragraph of a text.
func (f *Fake) NextWrite(what string) { f.locked(func() { f.next = what }) }

// ReadOnly takes the right to change anything from the login.
func (f *Fake) ReadOnly(yes bool) { f.locked(func() { f.readOnly = yes }) }

// Writes counts the changes that were asked for.
func (f *Fake) Writes() (n int) {
	f.locked(func() { n = f.writes })
	return n
}

// Ticket returns one of the fake's.
func (f *Fake) Ticket(key string) (t Ticket) {
	f.locked(func() { t = f.tickets[key] })
	return t
}

// Edit changes a ticket as somebody else would.
func (f *Fake) Edit(key string, change func(t *Ticket)) {
	f.locked(func() {
		t := f.tickets[key]
		f.log(&t, "Ben", change)
		f.tickets[key] = t
	})
}

// log makes a change and notes it. The lock is held.
func (f *Fake) log(t *Ticket, who string, change func(t *Ticket)) {
	old := *t
	change(t)
	note := func(field, from, to string) {
		if from != to {
			t.Log = append(t.Log, Step{Who: who, At: fmt.Sprintf("2026-01-02T03:04:%02d.000+0000", len(t.Log)), Field: field, From: from, To: to})
		}
	}
	note("summary", old.Title, t.Title)
	note("status", old.Status, t.Status)
	note("priority", old.Priority, t.Priority)
	note("labels", strings.Join(old.Labels, " "), strings.Join(t.Labels, " "))
}

var routes = map[string]*regexp.Regexp{
	"GET priority":         regexp.MustCompile(`^priority$`),
	"GET project":          regexp.MustCompile(`^project/([A-Z]+)$`),
	"GET project statuses": regexp.MustCompile(`^project/([A-Z]+)/statuses$`),
	"GET may":              regexp.MustCompile(`^mypermissions\?permissions=CREATE_ISSUES,EDIT_ISSUES,TRANSITION_ISSUES,ADD_COMMENTS&(?:projectKey|issueKey)=([A-Z_]+)(?:-\d+)?$`),
	"GET types":            regexp.MustCompile(`^issue/createmeta/([A-Z]+)/issuetypes$`),
	"GET type":             regexp.MustCompile(`^issue/createmeta/([A-Z]+)/issuetypes/(\d+)\?maxResults=200$`),
	"GET issue":            regexp.MustCompile(`^issue/([A-Z_]+-\d+)\?fields=` + strings.Join(wantFields, ",") + `,description$`),
	"GET comment":          regexp.MustCompile(`^issue/([A-Z_]+-\d+)/comment\?orderBy=-created&maxResults=50$`),
	"GET editmeta":         regexp.MustCompile(`^issue/([A-Z_]+-\d+)/editmeta$`),
	"GET transitions":      regexp.MustCompile(`^issue/([A-Z_]+-\d+)/transitions\?expand=transitions.fields$`),
	"GET changelog":        regexp.MustCompile(`^issue/([A-Z_]+-\d+)/changelog\?maxResults=100&startAt=(\d+)$`),
	"PUT issue":            regexp.MustCompile(`^issue/([A-Z_]+-\d+)$`),
	"POST transitions":     regexp.MustCompile(`^issue/([A-Z_]+-\d+)/transitions$`),
	"POST comment":         regexp.MustCompile(`^issue/([A-Z_]+-\d+)/comment$`),
	"POST issue":           regexp.MustCompile(`^issue$`),
}

func route(r *http.Request) (name string, parts []string) {
	path := strings.TrimPrefix(r.URL.RequestURI(), api)
	for name, shape := range routes {
		if method, _, _ := strings.Cut(name, " "); method == r.Method {
			if parts := shape.FindStringSubmatch(path); parts != nil {
				return name, parts
			}
		}
	}
	return "", nil
}

func (f *Fake) knows(r *http.Request) bool {
	name, _ := route(r)
	return name != "" && strings.HasPrefix(r.URL.Path, api)
}

type m = map[string]any

func paragraphs(text string) m {
	content := []any{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			content = append(content, m{"type": "paragraph", "content": []any{m{"type": "text", "text": line}}})
		}
	}
	return m{"type": "doc", "version": 1, "content": content}
}

// more adds the fields that not every ticket has. The lock is held.
func (f *Fake) more(t Ticket, fields m) {
	if t.Priority != "" {
		fields["priority"] = m{"id": named(t.Priority), "name": t.Priority}
	}
	if t.Assignee != "" {
		fields["assignee"] = m{"displayName": t.Assignee}
	}
	links := []any{}
	other := func(key, way string) {
		o := f.tickets[key]
		links = append(links, m{"type": m{"name": "Blocks"}, way: m{"key": key, "fields": m{
			"summary": o.Title, "status": m{"name": o.Status, "statusCategory": m{"key": o.Category}}}}})
	}
	for _, key := range t.BlockedBy {
		other(key, "inwardIssue")
	}
	for _, key := range f.sorted() {
		if slices.Contains(f.tickets[key].BlockedBy, t.Key) {
			other(key, "outwardIssue")
		}
	}
	links = append(links, m{"type": m{"name": "Relates"}, "outwardIssue": m{"key": "OTHER-1"}})
	fields["issuelinks"] = links
}

func (f *Fake) sorted() (out []string) {
	for key := range f.tickets {
		out = append(out, key)
	}
	slices.Sort(out)
	return out
}

var (
	projectJQL = regexp.MustCompile(`^project = "([A-Z]+)"( AND statusCategory != Done)?(?: AND text ~ "([\pL\pN ]+)")? ORDER BY updated DESC$`)
	membersJQL = regexp.MustCompile(`^(?:project in \(("[A-Z]+"(?:, "[A-Z]+")*)\) AND )?parent = "([A-Z]+-\d+)" ORDER BY created ASC$`)
)

// find answers the queries of the Tasks page; the user's own is answered by Mine. The lock is held.
func (f *Fake) find(jql string) (keys []string, ok bool) {
	project, members := projectJQL.FindStringSubmatch(jql), membersJQL.FindStringSubmatch(jql)
	if project == nil && members == nil {
		return nil, false
	}
	for _, key := range f.sorted() {
		t := f.tickets[key]
		switch {
		case members != nil:
			if t.Parent == members[2] && (members[1] == "" || strings.Contains(members[1], `"`+key[:strings.Index(key, "-")]+`"`)) {
				keys = append(keys, key)
			}
		case strings.HasPrefix(key, project[1]+"-") && (project[2] == "" || t.Category != "done") &&
			strings.Contains(strings.ToLower(t.Title+"\n"+t.Text), strings.ToLower(project[3])):
			keys = append(keys, key)
		}
	}
	return keys, true
}

// has tells whether there is such a ticket, or such a project.
func (f *Fake) has(key string) bool {
	project, _, isIssue := strings.Cut(key, "-")
	if _, there := f.tickets[key]; isIssue && !there {
		return false
	}
	return slices.ContainsFunc(f.sorted(), func(key string) bool { return strings.HasPrefix(key, project+"-") })
}

func (f *Fake) site(w http.ResponseWriter, r *http.Request) {
	name, parts := route(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(status int, body any) {
		w.WriteHeader(status)
		if body != nil {
			_ = json.NewEncoder(w).Encode(body)
		}
	}
	if len(parts) > 1 && !f.has(parts[1]) {
		answer(http.StatusNotFound, m{"errorMessages": []string{"gone"}})
		return
	}
	if r.Method != http.MethodGet {
		f.write(w, r, name, parts, answer)
		return
	}
	if f.limit {
		f.limit = false
		w.Header().Set("Retry-After", "60")
		answer(http.StatusTooManyRequests, nil)
		return
	}
	f.read(name, parts, answer)
}

// read answers a question. The lock is held.
func (f *Fake) read(name string, parts []string, answer func(int, any)) {
	switch name {
	case "GET priority":
		out := []m{}
		for _, p := range Priorities {
			out = append(out, m{"name": p})
		}
		answer(http.StatusOK, out)
	case "GET project":
		answer(http.StatusOK, m{"name": "Project " + parts[1]})
	case "GET project statuses":
		out := []m{}
		for _, s := range Statuses {
			out = append(out, m{"name": s[0], "statusCategory": m{"key": s[1]}})
		}
		answer(http.StatusOK, []m{{"name": "Task", "statuses": out}, {"name": "Bug", "statuses": out}})
	case "GET may":
		out := m{}
		for _, p := range []string{"CREATE_ISSUES", "EDIT_ISSUES", "TRANSITION_ISSUES", "ADD_COMMENTS"} {
			out[p] = m{"havePermission": !f.readOnly}
		}
		answer(http.StatusOK, m{"permissions": out})
	case "GET types":
		types := []m{{"id": "1", "name": "Task"}, {"id": "2", "name": "Bug"}, {"id": "3", "name": "Risk"}, {"id": "4", "name": "Sub-task", "subtask": true}}
		for i := range f.moreTypes {
			types = append(types, m{"id": strconv.Itoa(100 + i), "name": "Kind " + strconv.Itoa(i)})
		}
		answer(http.StatusOK, m{"total": len(types), "issueTypes": types})
	case "GET type":
		fields := []m{{"fieldId": "summary", "required": true}, {"fieldId": "issuetype", "required": true}, {"fieldId": "project", "required": true}, {"fieldId": "reporter", "required": true, "hasDefaultValue": true}}
		for _, id := range []string{"description", "priority", "labels"} {
			if !slices.Contains(f.without[parts[2]], id) {
				fields = append(fields, m{"fieldId": id, "required": false})
			}
		}
		if parts[2] == "3" {
			fields = append(fields, m{"fieldId": "customfield_1", "required": true})
		}
		answer(http.StatusOK, m{"total": len(fields), "fields": fields})
	case "GET issue":
		answer(http.StatusOK, f.whole(parts[1]))
	case "GET comment":
		all := f.tickets[parts[1]].Comments
		out := []m{}
		for i, c := range slices.Backward(all) {
			out = append(out, m{"id": strconv.Itoa(i), "author": m{"displayName": c.Author}, "created": c.At, "body": c.Body})
		}
		answer(http.StatusOK, m{"total": len(all), "comments": out[:min(50, len(out))]})
	case "GET editmeta":
		fields := m{}
		if !f.readOnly {
			allowed := []m{}
			for _, p := range f.priorities() {
				allowed = append(allowed, m{"id": named(p), "name": p})
			}
			fields = m{"summary": m{}, "priority": m{"allowedValues": allowed}, "labels": m{}, "description": m{}}
		}
		answer(http.StatusOK, m{"fields": fields})
	case "GET transitions":
		answer(http.StatusOK, m{"transitions": f.moves()})
	case "GET changelog":
		log := f.tickets[parts[1]].Log
		start, _ := strconv.Atoi(parts[2])
		out := []m{}
		for _, s := range log[min(start, len(log)):min(start+100, len(log))] {
			out = append(out, m{"author": m{"displayName": s.Who}, "created": s.At, "items": []m{{"field": s.Field, "fromString": s.From, "toString": s.To}}})
		}
		answer(http.StatusOK, m{"total": len(log), "values": out})
	}
}

// whole is a ticket with its description. The lock is held.
func (f *Fake) whole(key string) map[string]any {
	one := f.wire([]string{key})[0].(map[string]any)
	one["fields"].(map[string]any)["description"] = nil
	if text := f.tickets[key].Text; text != "" {
		one["fields"].(map[string]any)["description"] = paragraphs(text)
	}
	if doc := f.tickets[key].Doc; doc != nil {
		one["fields"].(map[string]any)["description"] = doc
	}
	return one
}

// statuses and priorities are those of the site, with what a test added. The lock is held.
func (f *Fake) statuses() [][2]string {
	out := slices.Clone(Statuses)
	for _, name := range f.moreStatuses {
		out = append(out, [2]string{name, "indeterminate"})
	}
	return out
}

func (f *Fake) priorities() []string { return append(slices.Clone(Priorities), f.morePriorities...) }

// moves are the transitions that the login may make, whatever the ticket's status.
func (f *Fake) moves() []m {
	out := []m{}
	for i, s := range f.statuses() {
		if !f.readOnly {
			out = append(out, m{"id": strconv.Itoa(i), "name": "Go", "to": m{"id": named(s[0]), "name": s[0], "statusCategory": m{"key": s[1]}},
				"fields": m{"resolution": m{"required": s[0] == askingStatus}}})
		}
	}
	return out
}

// write does what was asked, all or nothing. The lock is held.
func (f *Fake) write(w http.ResponseWriter, r *http.Request, name string, parts []string, answer func(int, any)) {
	f.writes++
	next := f.next
	f.next = ""
	if f.readOnly {
		answer(http.StatusForbidden, nil)
		return
	}
	var body struct {
		Fields     map[string]any                 `json:"fields"`
		Update     map[string][]map[string]string `json:"update"`
		Transition struct {
			ID string `json:"id"`
		} `json:"transition"`
		Body any `json:"body"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		f.fail("jiratest: a write: " + err.Error())
	}
	status, said := http.StatusNoContent, any(nil)
	var t Ticket
	if len(parts) > 1 {
		t = f.tickets[parts[1]]
	}
	t.Labels = slices.Clone(t.Labels)
	switch name {
	case "PUT issue":
		if !f.edit(&t, body.Fields, body.Update) {
			answer(http.StatusBadRequest, m{"errors": m{"field": "no"}})
			return
		}
	case "POST transitions":
		i, err := strconv.Atoi(body.Transition.ID)
		statuses := f.statuses()
		if err != nil || i >= len(statuses) || statuses[i][0] == askingStatus {
			answer(http.StatusBadRequest, m{"errorMessages": []string{"no"}})
			return
		}
		f.log(&t, "Ann", func(t *Ticket) { t.Status, t.Category = statuses[i][0], statuses[i][1] })
	case "POST comment":
		if doc, ok := body.Body.(map[string]any); !ok || doc["type"] != "doc" {
			f.fail("jiratest: a comment that is no document")
		}
		if next == "cut" {
			body.Body = first(body.Body)
		}
		t.Comments = append(slices.Clone(t.Comments), Comment{Author: "Ann", At: "2026-01-02T03:04:05.000+0000", Body: body.Body})
		status, said = http.StatusCreated, m{"id": "1", "body": body.Body}
		if next == "drop" {
			said = m{"id": "1"}
		}
	case "POST issue":
		kind, _ := body.Fields["issuetype"].(map[string]any)["name"].(string)
		for _, id := range f.without[map[string]string{"Task": "1", "Bug": "2"}[kind]] {
			if _, given := body.Fields[id]; given {
				answer(http.StatusBadRequest, m{"errors": m{id: "not on the screen"}})
				return
			}
		}
		t = f.create(body.Fields, next == "cut")
		status, said = http.StatusCreated, m{"id": strconv.FormatInt(number(t.Key), 10), "key": t.Key}
	}
	if next != "drop" {
		if old, there := f.tickets[t.Key]; there && f.behind != nil {
			f.behind[t.Key] = old
		}
		f.tickets[t.Key] = t
	}
	if next == "silence" {
		panic(http.ErrAbortHandler)
	}
	f.limit = next == "limit"
	answer(status, said)
}

// create makes the ticket, and keeps it only when its caller does. The lock is held.
func (f *Fake) create(fields map[string]any, cut bool) Ticket {
	project := fields["project"].(map[string]any)["key"].(string)
	n := 0
	for key := range f.tickets {
		if p, number, _ := strings.Cut(key, "-"); p == project {
			i, _ := strconv.Atoi(number)
			n = max(n, i)
		}
	}
	t := Ticket{Key: project + "-" + strconv.Itoa(n+1), Type: fields["issuetype"].(map[string]any)["name"].(string), Status: "To Do", Category: "new"}
	if doc, ok := fields["description"].(map[string]any); ok {
		if cut {
			doc = first(doc).(map[string]any)
		}
		t.Text, t.Doc = plain(doc), doc
	}
	if labels, ok := fields["labels"].([]any); ok {
		for _, label := range labels {
			t.Labels = append(t.Labels, label.(string))
		}
	}
	for _, done := range []string{"project", "issuetype", "description", "labels"} {
		delete(fields, done)
	}
	f.edit(&t, fields, nil)
	return t
}

// first is a document with only its first paragraph.
func first(doc any) any {
	return m{"type": "doc", "version": 1, "content": doc.(map[string]any)["content"].([]any)[:1]}
}

// plain is the text of a document, a line for each paragraph.
func plain(node map[string]any) string {
	if text, ok := node["text"].(string); ok {
		return text
	}
	out := ""
	content, _ := node["content"].([]any)
	for _, part := range content {
		out += plain(part.(map[string]any))
	}
	if node["type"] == "paragraph" || node["type"] == "hardBreak" {
		out += "\n"
	}
	return out
}

func (f *Fake) edit(t *Ticket, set map[string]any, update map[string][]map[string]string) (ok bool) {
	ok = true
	f.log(t, "Ann", func(t *Ticket) {
		for field, value := range set {
			switch field {
			case "summary":
				t.Title = value.(string)
			case "priority":
				given := value.(map[string]any)
				t.Priority, _ = given["name"].(string)
				if i := slices.IndexFunc(f.priorities(), func(p string) bool { return given["id"] == named(p) }); i >= 0 {
					t.Priority = f.priorities()[i]
				}
				ok = ok && slices.Contains(f.priorities(), t.Priority)
			default:
				f.fail("jiratest: an edit of " + field)
			}
		}
		for field, steps := range update {
			if field != "labels" {
				f.fail("jiratest: an update of " + field)
			}
			for _, step := range steps {
				if label, add := step["add"]; add {
					ok = ok && !strings.Contains(label, " ")
					t.Labels = append(t.Labels, label)
				} else {
					t.Labels = slices.DeleteFunc(t.Labels, func(l string) bool { return l == step["remove"] })
				}
			}
		}
	})
	return ok
}
