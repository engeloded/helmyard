// Package jira reads tickets from Jira Cloud and keeps what it read. It cannot write, and it
// knows nothing of sessions or actions. Nothing it logs or returns as an error holds the
// token, the email, a ticket's text or what Jira answered.
package jira

import (
	"regexp"
	"strings"
	"unicode"
)

// Lengths that longer texts of Jira are cut to, in characters.
const (
	maxTitle  = 500
	maxText   = 100
	maxLabels = 50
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
	Parent         string   `json:"parent,omitempty"`
}

// IsEpic reports that the issue is of the level of epics.
func (i Issue) IsEpic() bool { return i.Level == levelEpic }

// Clean makes text that others wrote safe to show on one line: control, bidi and invisible
// format characters are removed, white space becomes one space and at most limit
// characters stay.
func Clean(text string, limit int) string {
	var out strings.Builder
	n, space := 0, false
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			space = n > 0
			continue
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			continue
		}
		if space {
			if n+1 >= limit {
				break
			}
			out.WriteByte(' ')
			n, space = n+1, false
		}
		if n >= limit {
			break
		}
		out.WriteRune(r)
		n++
	}
	return out.String()
}

// wireIssue is an issue as Jira sends it, of the fields that are asked for.
type wireIssue struct {
	Key    string `json:"key"`
	Fields struct {
		Summary   string `json:"summary"`
		IssueType struct {
			Name  string `json:"name"`
			Level int    `json:"hierarchyLevel"`
		} `json:"issuetype"`
		Status struct {
			Name     string `json:"name"`
			Category struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
		Labels  []string `json:"labels"`
		Project struct {
			Key string `json:"key"`
		} `json:"project"`
		Parent struct {
			Key string `json:"key"`
		} `json:"parent"`
	} `json:"fields"`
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
		for _, label := range f.Labels[:min(len(f.Labels), maxLabels)] {
			if label = Clean(label, maxText); label != "" {
				i.Labels = append(i.Labels, label)
			}
		}
		out = append(out, i)
	}
	return out
}
