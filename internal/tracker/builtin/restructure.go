package builtin

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// operation is one of the engine's. docs/tasks-design.md describes them.
type operation struct {
	Op       string              `json:"op"`
	Tickets  []string            `json:"tickets,omitempty"`
	Into     string              `json:"into,omitempty"`
	Ticket   string              `json:"ticket,omitempty"`
	Original string              `json:"original,omitempty"`
	Parts    []map[string]string `json:"parts,omitempty"`
	From     string              `json:"from,omitempty"`
	To       *string             `json:"to,omitzero"`
	Before   string              `json:"before,omitempty"`
	Set      map[string]any      `json:"set,omitempty"`
	Add      map[string][]string `json:"add,omitempty"`
	Remove   map[string][]string `json:"remove,omitempty"`
	Was      map[string]string   `json:"was,omitempty"`
}

// takeOut is a Move to nowhere, which the engine wants said.
type takeOut struct {
	operation
	To *string `json:"to"`
}

type request struct {
	Operations []any    `json:"operations"`
	Active     []string `json:"active"`
}

// result is what the engine tells of a request.
type result struct {
	OK      bool   `json:"ok"`
	Applied bool   `json:"applied"`
	Expect  string `json:"expect"`
	Created []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"created"`
	Closed []struct {
		ID         string   `json:"id"`
		Title      string   `json:"title"`
		ReplacedBy []string `json:"replaced_by"`
	} `json:"closed"`
	Changed []struct {
		ID     string   `json:"id"`
		Title  string   `json:"title"`
		Fields []string `json:"fields"`
	} `json:"changed"`
	Members     map[string][]string `json:"members"`
	NeedsActive []string            `json:"needs_active"`
	Stale       []struct {
		ID string `json:"id"`
	} `json:"stale"`
	Notes    []string `json:"notes"`
	Problems []string `json:"problems"`
}

// restructure asks what a request would do, or with a code has it done. An error of the second has
// Unsure where nobody knows whether it was.
func (s *Source) restructure(ctx context.Context, p project, r request, code string) (result, error) {
	input, err := json.Marshal(r)
	if err != nil {
		return result{}, tracker.Fail(tracker.Invalid, "That cannot be written down.")
	}
	var out result
	if code == "" {
		return out, s.Engine.ask(ctx, p.Name, input, &out, "restructure", "-")
	}
	return out, s.write(ctx, p, input, &out, "restructure", "-", "--apply", "--expect", code)
}

// write is an ask that changes the board. Without a readable answer it may have done it or not.
func (s *Source) write(ctx context.Context, p project, input []byte, into any, args ...string) error {
	err := s.Engine.ask(ctx, p.Name, input, into, args...)
	s.forget(p)
	if err == nil {
		return nil
	}
	e := *tracker.As(err)
	e.Unsure = e.Reason == tracker.Timeout || e.Reason == tracker.Broken
	return &e
}

// forget has the board read anew at the next look, and has open pages look.
func (s *Source) forget(p project) {
	k := s.kept(p.Name)
	s.mu.Lock()
	defer s.mu.Unlock()
	k.stamp, s.changed = "", time.Now().UTC()
}

var originals = map[string]string{tracker.SplitClose: "close", tracker.SplitKeep: "keep", tracker.SplitHold: "epic"}

func requested(p tracker.Plan) request {
	active := append([]string{}, p.Confirmed...)
	slices.Sort(active)
	var one any
	switch {
	case p.Merge != nil:
		one = operation{Op: "merge", Tickets: p.Merge.Keys, Into: p.Merge.Into}
	case p.Split != nil:
		parts := []map[string]string{}
		for _, part := range p.Split.Parts {
			given := map[string]string{"title": strings.TrimSpace(part.Title)}
			if strings.TrimSpace(part.Text) != "" {
				given["body"] = part.Text
			}
			parts = append(parts, given)
		}
		one = operation{Op: "split", Ticket: p.Split.Key, Original: originals[p.Split.Original], Parts: parts}
	case p.Move.To == "":
		one = takeOut{operation: operation{Op: "move", Tickets: p.Move.Keys}}
	default:
		one = operation{Op: "move", Tickets: p.Move.Keys, From: p.Move.From, To: &p.Move.To, Before: p.Move.Before}
	}
	return request{Operations: []any{one}, Active: active}
}

// onlyOrders reports a new order inside one epic.
func onlyOrders(p tracker.Plan) bool {
	return p.Move != nil && p.Move.To != "" && p.Move.From == p.Move.To
}

// Look tells what the plan would do. It names every ticket that somebody works on, whatever was
// confirmed before, as the code stands for all of them.
func (s *Source) Look(ctx context.Context, board string, plan tracker.Plan) (tracker.Look, error) {
	plan.Confirmed = nil
	p, snap, err := s.now(ctx, board)
	if err != nil {
		return tracker.Look{}, err
	}
	for _, key := range planned(plan) {
		if !p.has(key) || snap.byKey[key] == nil {
			return tracker.Look{}, tracker.Fail(tracker.NotFound, "This board has no ticket "+tracker.Clean(key, tracker.MaxWord)+".")
		}
	}
	found, err := s.restructure(ctx, p, requested(plan), "")
	if err != nil {
		return tracker.Look{}, err
	}
	// The code is that of a plan which names all that somebody works on, so that one look is enough.
	needed := found.NeedsActive
	if len(needed) > 0 {
		plan.Confirmed = needed
		if found, err = s.restructure(ctx, p, requested(plan), ""); err != nil {
			return tracker.Look{}, err
		}
	}
	if onlyOrders(plan) {
		needed = nil
	}
	return snap.told(p, found, needed), nil
}

func planned(p tracker.Plan) []string {
	switch {
	case p.Merge != nil:
		return append(slices.Clone(p.Merge.Keys), p.Merge.Into)
	case p.Split != nil:
		return []string{p.Split.Key}
	}
	keys := slices.Clone(p.Move.Keys)
	for _, key := range []string{p.Move.From, p.Move.To, p.Move.Before} {
		if key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

// Apply does the plan if the board is as it was at the look.
func (s *Source) Apply(ctx context.Context, board string, plan tracker.Plan, code string) (tracker.Look, error) {
	p, snap, err := s.now(ctx, board)
	if err != nil {
		return tracker.Look{}, err
	}
	asked := plan
	if onlyOrders(plan) {
		found, err := s.restructure(ctx, p, requested(plan), "")
		if err != nil {
			return tracker.Look{}, err
		}
		asked.Confirmed = append(slices.Clone(plan.Confirmed), found.NeedsActive...)
	}
	done, err := s.restructure(ctx, p, requested(asked), code)
	if err != nil {
		return tracker.Look{}, err
	}
	if !done.Applied {
		return s.Look(ctx, board, plan)
	}
	return snap.told(p, done, nil), nil
}

// now is the board as it is.
func (s *Source) now(ctx context.Context, board string) (project, *snapshot, error) {
	p, err := s.project(ctx, board)
	if err != nil {
		return p, nil, err
	}
	snap, _, err := s.look(ctx, p, false)
	return p, snap, err
}

// fieldNames are the words for what the engine calls by these names.
var fieldNames = map[string]string{"body": "Description", "replaced_by": "Replaced by", "members": "Holds", "created": "Created"}

func fieldName(id string) string {
	if name, ok := fieldNames[id]; ok {
		return name
	}
	for _, f := range (*snapshot)(nil).fields() {
		if f.ID == id {
			return f.Name
		}
	}
	return id
}

func (s *snapshot) told(p project, r result, active []string) tracker.Look {
	l := tracker.Look{Code: r.Expect, Done: r.Applied, Created: []tracker.Ref{}, Closed: []tracker.Replaced{}, Changed: []tracker.Touched{}, Holders: []tracker.Held{},
		Active: []tracker.Ref{}, Notes: []string{}, Problems: []string{}, Copy: p.Backend == "sqlite"}
	for _, one := range r.Created {
		l.Created = append(l.Created, tracker.Ref{Key: one.ID, Title: tracker.Clean(one.Title, tracker.MaxTitle)})
	}
	for _, one := range r.Closed {
		l.Closed = append(l.Closed, tracker.Replaced{Ref: s.ref(one.ID), By: one.ReplacedBy})
	}
	for _, one := range r.Changed {
		names := []string{}
		for _, field := range one.Fields {
			names = append(names, fieldName(field))
		}
		l.Changed = append(l.Changed, tracker.Touched{Ref: s.ref(one.ID), Fields: names})
	}
	for epic, holds := range r.Members {
		if s.byKey[epic] != nil {
			l.Holders = append(l.Holders, tracker.Held{Ref: s.ref(epic), Holds: append([]string{}, holds...)})
		}
	}
	slices.SortFunc(l.Holders, func(a, b tracker.Held) int { return strings.Compare(a.Key, b.Key) })
	for _, key := range active {
		l.Active = append(l.Active, s.ref(key))
	}
	for _, note := range r.Notes {
		l.Notes = append(l.Notes, tracker.Clean(note, tracker.MaxTitle))
	}
	for _, problem := range r.Problems {
		l.Problems = append(l.Problems, inWords(problem))
	}
	return l
}

// numbered is how the engine begins a problem of one operation.
var numbered = regexp.MustCompile(`^operation (\d+): `)

// inWords is a problem for somebody who wrote no plan.
func inWords(problem string) string {
	if problem == "the plan changes nothing" {
		return "That changes nothing."
	}
	return tracker.Clean(numbered.ReplaceAllString(problem, ""), tracker.MaxTitle)
}
