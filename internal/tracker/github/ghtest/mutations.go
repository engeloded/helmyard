package ghtest

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// mutations are the changes that the fake knows. With drop they say what was, and do nothing.
func (w *World) mutations(drop, cut bool) object {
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
	edit := func(node, id, values, prefix string, add bool, of2 func(*Issue) *[]string) resolver {
		return call(node, func(input map[string]any) *Issue {
			i := w.of(input, id, "TRIAGE")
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
	out := object{
		"__typename":  "Mutation",
		"updateIssue": call("issue", func(input map[string]any) *Issue { return w.update(input, drop) }),
		"createIssue": call("issue", w.create),
		"closeIssue": call("issue", func(input map[string]any) *Issue {
			i, reason := w.of(input, "issueId", "TRIAGE"), take(input, "stateReason")
			if !drop {
				i.Closed = reason
				i.Events = append(i.Events, Event{Type: "ClosedEvent", Who: w.Login, At: w.now(), To: reason})
			}
			return i
		}),
		"reopenIssue": call("issue", func(input map[string]any) *Issue {
			i := w.of(input, "issueId", "TRIAGE")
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
			i, text := w.of(input, "subjectId", "READ"), take(input, "body")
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
	}
	maps.Copy(out, w.relations(drop))
	return out
}

// relations are the changes of what an issue holds and waits for.
func (w *World) relations(drop bool) object {
	// pair reads the two issues of a relation: the first is the one that is changed.
	pair := func(args map[string]any, second string) (*Issue, *Issue, map[string]any) {
		input := args["input"].(map[string]any)
		return w.of(input, "issueId", "TRIAGE"), w.of(input, second, "READ"), input
	}
	related := func(node string, a, b *Issue) object {
		a.Updated = w.now()
		return object{"__typename": "Payload", "issue": w.issue(a), node: w.issue(b)}
	}
	return object{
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
	}
}

func (w *World) update(input map[string]any, drop bool) *Issue {
	i := w.of(input, "id", "TRIAGE")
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
}

func (w *World) create(input map[string]any) *Issue {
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
}

// of is the issue that a change names, if the login has that right in its repository.
func (w *World) of(input map[string]any, id, right string) *Issue {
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

func take(input map[string]any, name string) string {
	value := input[name].(string)
	delete(input, name)
	return value
}

func list(input map[string]any, name, prefix string) (out []string) {
	values, _ := input[name].([]any)
	for _, value := range values {
		out = append(out, strings.TrimPrefix(value.(string), prefix))
	}
	delete(input, name)
	return out
}

func without(all, some []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(s string) bool { return slices.Contains(some, s) })
}
