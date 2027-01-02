package ghtest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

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
	edits := []object{}
	for _, at := range i.Edits {
		edits = append(edits, object{"__typename": "UserContentEdit", "createdAt": at, "editor": person(w.Login)})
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
		"userContentEdits": connection(edits),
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
