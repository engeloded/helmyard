// Package jira asks Jira Cloud and keeps the user's tickets. It writes only what
// tracker/jiracloud asks for, and it knows nothing of sessions or actions. Nothing it logs or returns as an error holds the
// token, the email, a ticket's text or what Jira answered.
package jira

import (
	"regexp"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// Lengths that longer texts of Jira are cut to, in characters.
const (
	maxTitle = 500
	maxText  = 100
	maxLinks = 50
)

// Hierarchy levels of an issue's type. They, never a type's name, say what an issue is.
const (
	levelEpic    = 1
	levelSubtask = -1
)

var keyShape = regexp.MustCompile(`^[A-Z][A-Z0-9_]+-[0-9]+$`)

// ValidKey reports that the text has the shape of Jira's keys.
func ValidKey(key string) bool { return len(key) <= maxText && keyShape.MatchString(key) }

// Issue is what is known of one ticket. Its texts are cleaned and cut.
type Issue struct {
	Key            string   `json:"key"`
	Project        string   `json:"project"`
	Title          string   `json:"title,omitempty"`
	Type           string   `json:"type,omitempty"`
	Level          int      `json:"level"`
	Status         string   `json:"status,omitempty"`
	StatusCategory string   `json:"status_category,omitempty"`
	Labels         []string `json:"labels,omitempty"`
	// LabelNames and MoreLabels are what tracker.Entries says of them.
	LabelNames map[string]string `json:"label_names,omitempty"`
	MoreLabels bool              `json:"more_labels,omitempty"`
	Parent     string            `json:"parent,omitempty"`
	Priority   string            `json:"priority,omitempty"`
	Assignee   string            `json:"assignee,omitempty"`
	Created    string            `json:"created,omitempty"`
	Updated    string            `json:"updated,omitempty"`
	// Seen stands for the exact title where Title is not all of it. See tracker.Seen.
	Seen string `json:"seen,omitempty"`
	// StatusSeen and PrioritySeen are the same for the names of the status and the priority.
	StatusSeen   string `json:"status_seen,omitempty"`
	PrioritySeen string `json:"priority_seen,omitempty"`
	// Links are the tickets that it blocks or that block it.
	Links []Link `json:"links,omitempty"`
	// MoreLinks says that it has others, which were not looked at.
	MoreLinks bool `json:"more_links,omitempty"`
}

// Link is another ticket on which this one depends, or the other way round when Blocks is set.
type Link struct {
	Key            string `json:"key"`
	Title          string `json:"title,omitempty"`
	Status         string `json:"status,omitempty"`
	StatusCategory string `json:"status_category,omitempty"`
	Blocks         bool   `json:"blocks,omitempty"`
}

// IsEpic reports that the issue is of the level of epics.
func (i Issue) IsEpic() bool { return i.Level == levelEpic }

// Clean makes text that others wrote safe to show on one line.
func Clean(text string, limit int) string { return tracker.Clean(text, limit) }

type wireStatus struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category struct {
		Key string `json:"key"`
	} `json:"statusCategory"`
}

type wireLinked struct {
	Key    string `json:"key"`
	Fields struct {
		Summary string     `json:"summary"`
		Status  wireStatus `json:"status"`
	} `json:"fields"`
}

func (w *wireLinked) link(blocks bool) (Link, bool) {
	if w == nil || !ValidKey(w.Key) {
		return Link{}, false
	}
	return Link{Key: w.Key, Title: Clean(w.Fields.Summary, maxTitle), Status: Clean(w.Fields.Status.Name, maxText),
		StatusCategory: Clean(w.Fields.Status.Category.Key, maxText), Blocks: blocks}, true
}

// blocksLink is the name that Jira gives the link of a ticket that waits for another. A site can
// rename it, and then its links are not shown as dependencies.
const blocksLink = "Blocks"

type wireName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// wireIssue is an issue as Jira sends it, of the fields that are asked for.
type wireIssue struct {
	Key    string     `json:"key"`
	Fields wireFields `json:"fields"`
}

type wireFields struct {
	Summary   string `json:"summary"`
	IssueType struct {
		Name  string `json:"name"`
		Level int    `json:"hierarchyLevel"`
	} `json:"issuetype"`
	Status  wireStatus `json:"status"`
	Labels  []string   `json:"labels"`
	Project struct {
		Key string `json:"key"`
	} `json:"project"`
	Parent struct {
		Key string `json:"key"`
	} `json:"parent"`
	Priority *wireName `json:"priority"`
	Assignee *struct {
		Name string `json:"displayName"`
	} `json:"assignee"`
	Created string `json:"created"`
	Updated string `json:"updated"`
	Links   []struct {
		Type struct {
			Name string `json:"name"`
		} `json:"type"`
		Inward  *wireLinked `json:"inwardIssue"`
		Outward *wireLinked `json:"outwardIssue"`
	} `json:"issuelinks"`
}

// issues keeps those whose key has Jira's shape, cleaned.
func issues(wire []wireIssue) []Issue {
	out := make([]Issue, 0, len(wire))
	for _, w := range wire {
		if !ValidKey(w.Key) {
			continue
		}
		f := w.Fields
		i := Issue{
			Key: w.Key, Project: Clean(f.Project.Key, maxText), Title: Clean(f.Summary, maxTitle),
			Type: Clean(f.IssueType.Name, maxText), Level: f.IssueType.Level,
			Status: Clean(f.Status.Name, maxText), StatusCategory: Clean(f.Status.Category.Key, maxText),
		}
		if ValidKey(f.Parent.Key) && f.Parent.Key != w.Key {
			i.Parent = f.Parent.Key
		}
		if len(f.Labels) > 0 {
			i.Labels, i.LabelNames, i.MoreLabels = tracker.Entries(f.Labels)
		}
		i.Created, i.Updated = Clean(f.Created, maxText), Clean(f.Updated, maxText)
		i.MoreLinks = len(f.Links) > maxLinks
		if seen := tracker.Seen(f.Summary, i.Title); seen != i.Title {
			i.Seen = seen
		}
		if seen := tracker.Seen(f.Status.Name, i.Status); seen != i.Status {
			i.StatusSeen = seen
		}
		if f.Priority != nil {
			i.Priority = Clean(f.Priority.Name, maxText)
			if seen := tracker.Seen(f.Priority.Name, i.Priority); seen != i.Priority {
				i.PrioritySeen = seen
			}
		}
		if f.Assignee != nil {
			i.Assignee = Clean(f.Assignee.Name, maxText)
		}
		for _, link := range f.Links[:min(len(f.Links), maxLinks)] {
			if link.Type.Name != blocksLink {
				continue
			}
			// The inward one "blocks" this ticket, the outward one is blocked by it.
			if other, ok := link.Inward.link(false); ok {
				i.Links = append(i.Links, other)
			}
			if other, ok := link.Outward.link(true); ok {
				i.Links = append(i.Links, other)
			}
		}
		out = append(out, i)
	}
	return out
}
