package github

import (
	"fmt"
	"maps"
	"strings"
	"time"
)

const (
	// settleReady covers the moment after a push in which only the first checks exist.
	settleReady = 90 * time.Second
	// keepGone is how long one that is not in an answer is remembered, so that it does not ring again.
	keepGone = 7 * 24 * time.Hour
	// forgetAsked is the absence after which a second request for a review rings.
	forgetAsked = 10 * time.Minute
)

// The outcomes of which the user is told. A running one is none.
const (
	outcomeFailed = "failed"
	outcomeGreen  = "green"
	outcomeAsked  = "asked"
)

// entry is what was seen of one pull request.
type entry struct {
	Head string `json:"head,omitempty"`
	// HeadSince is when the head was first seen, zero for one that was there before SessionBay looked.
	HeadSince time.Time `json:"head_since,omitzero"`
	Outcome   string    `json:"outcome,omitempty"`
	// Since is when the outcome, or the head of a failed or green one, changed.
	Since  time.Time `json:"since,omitzero"`
	SeenAt time.Time `json:"seen_at"`
	// Old marks an outcome that was there at a silent read.
	Old bool `json:"old,omitempty"`
	// Pending says that the silent read could not tell yet whether this one is ready, so that it is
	// quiet if the next that can tell says so.
	Pending bool `json:"pending,omitempty"`
	// Signature and Changed tell how lately its checks or its head moved.
	Signature string    `json:"signature,omitempty"`
	Changed   time.Time `json:"changed,omitzero"`
}

type memory map[string]entry

// Alert is one thing that is true now and of which the user is told once.
type Alert struct {
	// Kind is failed, ready or review.
	Kind    string
	ID      string
	Key     string
	Repo    string
	Title   string
	Message string
	// Old marks what was there before SessionBay looked. It does not ring.
	Old bool
}

// The kinds of an Alert.
const (
	AlertFailed = "failed"
	AlertReady  = "ready"
	AlertReview = "review"
)

// headSince is when the head of a pull request was first seen while watching.
func (m memory) headSince(n node, silent bool, now time.Time) time.Time {
	before, known := m[n.ID]
	switch {
	case known && before.Head == n.HeadOid:
		return before.HeadSince
	case silent:
		return time.Time{}
	}
	return now
}

// note takes what one read said of one pull request. silent is of a read that rings nothing.
func (m memory) note(c classified, headSince time.Time, silent bool, now time.Time) entry {
	before, known := m[c.ID]
	e := before
	e.SeenAt = now
	outcome := ""
	switch {
	case c.Role == RoleReview:
		outcome = outcomeAsked
	case c.Group == GroupFailed && c.Checks.Failed > 0:
		outcome = outcomeFailed
	case c.green:
		outcome = outcomeGreen
	}
	sameHead := known && before.Head == c.head
	// Whether all that the checks say lets it be ready, whatever GitHub still works out.
	mayBeGreen := c.Role == RoleMine && c.unknown && !c.Draft && !c.AutoMerge && c.Checks.Passed > 0 && c.Checks.Passed == c.Checks.Total &&
		(c.Group == GroupReady || c.Reason == Checking || c.Reason == Behind)
	if outcome == "" && mayBeGreen && sameHead && before.Outcome == outcomeGreen {
		outcome = outcomeGreen
	}
	// What the silent read could not tell silences a green one alone, never a failure that came after.
	pending := before.Pending && sameHead
	if pending && outcome == outcomeGreen {
		silent = true
	}
	e.Pending = outcome == "" && mayBeGreen && (silent || pending)
	if c.Role == RoleMine {
		if !sameHead || before.Signature != c.signature {
			e.Changed = now
		}
		e.Head, e.HeadSince, e.Signature = c.head, headSince, c.signature
	}
	moved := c.Role == RoleMine && !sameHead && outcome != ""
	if !known || outcome != before.Outcome || moved {
		e.Since, e.Old = now, silent
	}
	e.Outcome = outcome
	return e
}

// merge keeps what is in seen and as much of the rest as is still of use. complete says that the answer
// held all that is open.
func (m memory) merge(seen memory, complete bool, now time.Time) memory {
	out := maps.Clone(seen)
	for id, e := range m {
		if _, there := out[id]; there {
			continue
		}
		gone := now.Sub(e.SeenAt)
		if gone >= keepGone || e.Outcome == outcomeAsked && complete && gone >= forgetAsked {
			continue
		}
		out[id] = e
	}
	return out
}

// alertOf is the alert of what is true of a pull request now, and whether there is one.
func alertOf(p Pull, e entry, now time.Time) (Alert, bool) {
	a := Alert{ID: p.ID, Repo: p.Repo, Old: e.Old}
	named := fmt.Sprintf("%s #%d", p.Repo, p.Number)
	switch e.Outcome {
	case outcomeFailed:
		a.Kind, a.Title, a.Message = AlertFailed, "Checks failed: "+named, p.Title
		a.Key = fmt.Sprintf("pr|%s|failed|%s|%d", p.ID, e.Head, e.Since.UnixNano())
		var names []string
		if p.Checks != nil {
			for _, c := range p.Checks.Failures {
				names = append(names, c.Name)
			}
		}
		if len(names) > 0 {
			a.Message += ": " + strings.Join(names, ", ")
		}
	case outcomeGreen:
		if now.Sub(e.Since) < settleReady {
			return a, false
		}
		a.Kind, a.Title, a.Message = AlertReady, "Ready to merge: "+named, p.Title
		if p.Reason == Behind {
			a.Title, a.Message = "Checks passed: "+named, p.Title+", but it is behind "+p.Base
		}
		a.Key = fmt.Sprintf("pr|%s|ready|%s", p.ID, e.Head)
	case outcomeAsked:
		a.Kind, a.Title, a.Message = AlertReview, "Review asked: "+named, p.Title
		if p.Author != "" {
			a.Message += ", by " + p.Author
		}
		a.Key = fmt.Sprintf("pr|%s|review|%d", p.ID, e.Since.UnixNano())
	default:
		return a, false
	}
	return a, true
}
