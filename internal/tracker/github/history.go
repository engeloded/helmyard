package github

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// rawIssue is an issue whose fields the caller knows.
type rawIssue json.RawMessage

// UnmarshalJSON keeps the text.
func (r *rawIssue) UnmarshalJSON(raw []byte) error {
	*r = append((*r)[:0], raw...)
	return nil
}

func (r rawIssue) none() bool { return len(r) == 0 || string(r) == "null" }

func (r rawIssue) read(into any) error {
	if json.Unmarshal(r, into) != nil {
		return broken()
	}
	return nil
}

const eventCount = 100

const historyFields = `timelineItems(last:100,itemTypes:[RENAMED_TITLE_EVENT,CLOSED_EVENT,REOPENED_EVENT,LABELED_EVENT,UNLABELED_EVENT,
 ASSIGNED_EVENT,UNASSIGNED_EVENT,MILESTONED_EVENT,DEMILESTONED_EVENT,MARKED_AS_DUPLICATE_EVENT,PARENT_ISSUE_ADDED_EVENT,PARENT_ISSUE_REMOVED_EVENT,
 SUB_ISSUE_ADDED_EVENT,SUB_ISSUE_REMOVED_EVENT,BLOCKED_BY_ADDED_EVENT,BLOCKED_BY_REMOVED_EVENT]){totalCount nodes{__typename
 ... on RenamedTitleEvent{createdAt actor{login} previousTitle currentTitle}
 ... on ClosedEvent{createdAt actor{login} stateReason}
 ... on ReopenedEvent{createdAt actor{login}}
 ... on LabeledEvent{createdAt actor{login} label{name}}
 ... on UnlabeledEvent{createdAt actor{login} label{name}}
 ... on AssignedEvent{createdAt actor{login} assignee{... on User{login} ... on Bot{login} ... on Mannequin{login}}}
 ... on UnassignedEvent{createdAt actor{login} assignee{... on User{login} ... on Bot{login} ... on Mannequin{login}}}
 ... on MilestonedEvent{createdAt actor{login} milestoneTitle}
 ... on DemilestonedEvent{createdAt actor{login} milestoneTitle}
 ... on MarkedAsDuplicateEvent{createdAt actor{login}}
 ... on ParentIssueAddedEvent{createdAt actor{login} parent{number repository{nameWithOwner}}}
 ... on ParentIssueRemovedEvent{createdAt actor{login} parent{number repository{nameWithOwner}}}
 ... on SubIssueAddedEvent{createdAt actor{login} subIssue{number repository{nameWithOwner}}}
 ... on SubIssueRemovedEvent{createdAt actor{login} subIssue{number repository{nameWithOwner}}}
 ... on BlockedByAddedEvent{createdAt actor{login} blockingIssue{number repository{nameWithOwner}}}
 ... on BlockedByRemovedEvent{createdAt actor{login} blockingIssue{number repository{nameWithOwner}}}}}
 userContentEdits(first:20){totalCount nodes{createdAt editor{login}}}`

type happening struct {
	Type          string `json:"__typename"`
	CreatedAt     string `json:"createdAt"`
	Actor         *actor `json:"actor"`
	PreviousTitle string `json:"previousTitle"`
	CurrentTitle  string `json:"currentTitle"`
	StateReason   string `json:"stateReason"`
	Label         struct {
		Name string `json:"name"`
	} `json:"label"`
	Assignee       *actor     `json:"assignee"`
	MilestoneTitle string     `json:"milestoneTitle"`
	Parent         *reference `json:"parent"`
	Blocking       *reference `json:"blockingIssue"`
	Sub            *reference `json:"subIssue"`
}

func (h happening) event() (tracker.Event, bool) {
	word := func(text string) string { return tracker.Clean(text, tracker.MaxTitle) }
	e := tracker.Event{At: h.CreatedAt, Who: h.Actor.name()}
	switch h.Type {
	case "RenamedTitleEvent":
		e.What, e.From, e.To = "Title", word(h.PreviousTitle), word(h.CurrentTitle)
	case "ClosedEvent":
		e.What, e.To = "Status", statusOf("CLOSED", h.StateReason).Name
	case "ReopenedEvent":
		e.What, e.To = "Status", open
	case "LabeledEvent":
		e.What, e.To = "Labels", word(h.Label.Name)
	case "UnlabeledEvent":
		e.What, e.From = "Labels", word(h.Label.Name)
	case "AssignedEvent":
		e.What, e.To = "Assignees", h.Assignee.name()
	case "UnassignedEvent":
		e.What, e.From = "Assignees", h.Assignee.name()
	case "MilestonedEvent":
		e.What, e.To = nameMilestone, word(h.MilestoneTitle)
	case "DemilestonedEvent":
		e.What, e.From = nameMilestone, word(h.MilestoneTitle)
	case "MarkedAsDuplicateEvent":
		e.What, e.To = "Status", duplicate
	case "ParentIssueAddedEvent":
		e.What, e.To = nameParent, h.Parent.key()
	case "ParentIssueRemovedEvent":
		e.What, e.From = nameParent, h.Parent.key()
	case "SubIssueAddedEvent":
		e.What, e.To = nameMembers, h.Sub.key()
	case "SubIssueRemovedEvent":
		e.What, e.From = nameMembers, h.Sub.key()
	case "BlockedByAddedEvent":
		e.What, e.To = nameDepends, h.Blocking.key()
	case "BlockedByRemovedEvent":
		e.What, e.From = nameDepends, h.Blocking.key()
	default:
		return e, false
	}
	return e, true
}

// History is the issue's timeline, without its comments, and when its text was edited.
func (s *Source) History(ctx context.Context, board, key string) (tracker.History, error) {
	k, err := s.on(board, key)
	if err != nil {
		return tracker.History{}, err
	}
	var found struct {
		Timeline struct {
			Total int         `json:"totalCount"`
			Nodes []happening `json:"nodes"`
		} `json:"timelineItems"`
		Edits struct {
			Total int `json:"totalCount"`
			Nodes []struct {
				CreatedAt string `json:"createdAt"`
				Editor    *actor `json:"editor"`
			} `json:"nodes"`
		} `json:"userContentEdits"`
	}
	if err := s.issue(ctx, k, historyFields, &found); err != nil {
		return tracker.History{}, err
	}
	out := tracker.History{Events: []tracker.Event{}, Truncated: found.Timeline.Total > eventCount || found.Edits.Total > len(found.Edits.Nodes)}
	for _, h := range found.Timeline.Nodes {
		if e, ok := h.event(); ok {
			out.Events = append(out.Events, e)
		}
	}
	for _, edit := range found.Edits.Nodes {
		out.Events = append(out.Events, tracker.Event{At: edit.CreatedAt, Who: edit.Editor.name(), What: "Description", Quiet: true})
	}
	slices.SortStableFunc(out.Events, func(a, b tracker.Event) int { // the newest first; all are UTC of one form
		switch {
		case a.At > b.At:
			return -1
		case a.At < b.At:
			return 1
		}
		return 0
	})
	return out, nil
}
