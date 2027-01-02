package api

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/jira/jiratest"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// oneTicket is a source with one ticket, which counts how it is used.
type oneTicket struct {
	tracker.Source
	ticket  tracker.Detail
	board   tracker.Board
	outcome tracker.Outcome
	asked   int
	changes []tracker.Change
}

func (o *oneTicket) About() tracker.About { return tracker.About{ID: "one", Name: "One"} }

func (o *oneTicket) Boards(context.Context) ([]tracker.Board, error) {
	o.asked++
	return []tracker.Board{o.board}, nil
}

func (o *oneTicket) Read(context.Context, string, string) (tracker.Detail, error) {
	o.asked++
	return o.ticket, nil
}

func (o *oneTicket) Change(_ context.Context, _ string, changes []tracker.Change, _ []string) ([]tracker.Outcome, error) {
	o.changes = append(o.changes, changes...)
	return []tracker.Outcome{o.outcome}, nil
}

func waiting(state tracker.State, moves ...tracker.Status) *oneTicket {
	return &oneTicket{
		ticket:  tracker.Detail{Ticket: tracker.Ticket{Key: "AB-2", Status: "Ready", State: state}, Moves: moves},
		board:   tracker.Board{ID: "shop", Fields: []tracker.Field{{ID: tracker.FieldStatus, Name: "Status", Kind: tracker.Choice, Change: true}}},
		outcome: tracker.Outcome{Key: "AB-2", Done: true},
	}
}

func startMoves(c string) string {
	return strings.Replace(c, "mode: jira,", "mode: jira, start_moves_ticket: true,", 1)
}

const testAgents = "agents:\n  main: {harness: claude}\n  other: {harness: codex}\n"

const started = `{"project":"AB","board":"shop","key":"AB-2"}`

func TestStartingMovesATicket(t *testing.T) {
	status := func(name string, state tracker.State) tracker.Status { return tracker.Status{Name: name, State: state} }
	review, progress := status("In Review", tracker.Doing), status("In progress", tracker.Doing)
	readOnly := waiting(tracker.Todo)
	readOnly.board.Fields[0].Change, readOnly.board.WhyNot = false, "Turn it on."
	conflict := waiting(tracker.Todo, progress)
	conflict.outcome = tracker.Outcome{Key: "AB-2", Conflict: &tracker.Conflict{Field: tracker.FieldStatus}}
	unsure := waiting(tracker.Todo, progress)
	unsure.outcome = tracker.Outcome{Key: "AB-2", Error: "No answer.", Unsure: true}
	unconfirmed := waiting(tracker.Todo, progress)
	unconfirmed.outcome = tracker.Outcome{Key: "AB-2", Error: "Not confirmed.", Conflict: &tracker.Conflict{Field: tracker.FieldStatus, Now: "Ready"}}
	ids := waiting(tracker.Todo, progress)
	ids.board.Fields[0].Options = []tracker.Offer{{Value: "s1", Label: "Ready"}, {Value: "s3", Label: "In progress"}}
	twins := waiting(tracker.Todo, progress)
	twins.board.Fields[0].Options = []tracker.Offer{{Value: "s2", Label: "In progress"}, {Value: "s3", Label: "In progress"}}
	cut := waiting(tracker.Todo, progress)
	cut.ticket.Seen = map[string]string{tracker.FieldStatus: "sha256:1"}
	for name, one := range map[string]struct {
		source   *oneTicket
		want     string
		from, to string
	}{
		"it requires a value": {waiting(tracker.Todo, asking("In Progress", true)), `{"moved":false,"why":"It has no one status that means in progress to go to."}`, "", ""},
		"one that does not":   {waiting(tracker.Todo, asking("In Progress", true), asking("Doing", false)), `{"moved":true,"status":"Doing"}`, "Ready", "Doing"},
		"two ways there":      {waiting(tracker.Todo, progress, progress), `{"moved":true,"status":"In progress"}`, "Ready", "In progress"},
		"not confirmed":       {unconfirmed, `{"moved":false,"why":"Not confirmed."}`, "Ready", "In progress"},
		"with ids":            {ids, `{"moved":true,"status":"In progress"}`, "s1", "s3"},
		"two of one name":     {twins, `{"moved":true,"status":"In progress"}`, "Ready", "In progress"},
		"by its name":         {waiting(tracker.Todo, review, progress), `{"moved":true,"status":"In progress"}`, "Ready", "In progress"},
		"the only one":        {waiting(tracker.Later, status("Done", tracker.Done), status("Doing", tracker.Doing)), `{"moved":true,"status":"Doing"}`, "Ready", "Doing"},
		"its exact value":     {cut, `{"moved":true,"status":"In progress"}`, "sha256:1", "In progress"},
		"two that could be":   {waiting(tracker.Todo, review, status("Testing", tracker.Doing)), `{"moved":false,"why":"It has no one status that means in progress to go to."}`, "", ""},
		"under way":           {waiting(tracker.Doing, progress), `{"moved":false}`, "", ""},
		"closed":              {waiting(tracker.Done, progress), `{"moved":false}`, "", ""},
		"read only":           {readOnly, `{"moved":false,"why":"Turn it on."}`, "", ""},
		"no answer":           {unsure, `{"moved":false,"unsure":true,"why":"No answer."}`, "Ready", "In progress"},
		"changed meanwhile":   {conflict, `{"moved":false,"why":"Somebody else changed its status meanwhile."}`, "Ready", "In progress"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRigOf(t, startMoves, one.source)
			r.golden("POST", "/api/tasks/started", started, 200, one.want)
			if one.to == "" {
				if len(one.source.changes) != 0 {
					t.Errorf("changed %+v", one.source.changes)
				}
				return
			}
			want := tracker.Change{Key: "AB-2", Field: tracker.FieldStatus, From: one.from, To: one.to}
			if len(one.source.changes) != 1 || !reflect.DeepEqual(one.source.changes[0], want) {
				t.Errorf("changed %+v", one.source.changes)
			}
		})
	}
}

// asking is a move to work under way that asks for a field.
func asking(name string, required bool) tracker.Status {
	return tracker.Status{Name: name, State: tracker.Doing, Move: "1", Asks: []tracker.Field{{ID: "x", Name: "X", Required: required}}}
}

func TestStartingAsksNobodyWhenOff(t *testing.T) {
	source := waiting(tracker.Todo, tracker.Status{Name: "In Progress", State: tracker.Doing})
	r := newRigOf(t, func(c string) string { return c }, source)
	source.asked = 0
	r.golden("POST", "/api/tasks/started", started, 200, `{"moved":false}`)
	if source.asked != 0 || len(source.changes) != 0 {
		t.Errorf("asked %d times, changed %+v", source.asked, source.changes)
	}
}

func TestStartingWritesToJiraOnlyWithTasksWrite(t *testing.T) {
	for _, write := range []bool{false, true} {
		r := newRigWith(t, func(c string) string {
			if write {
				c = strings.Replace(c, "mode: jira,", "mode: jira, write: true,", 1)
			}
			return startMoves(c)
		})
		r.jira.Put(jiratest.Ticket{Key: "AB-2", Title: "Pay by card", Type: "Story", Status: "To Do", Category: "new"})
		r.jira.Mine("AB-2")
		r.load()
		status, raw := r.call("POST", "/api/tasks/started", `{"project":"AB","board":"mine","key":"AB-2"}`)
		if status != 200 || strings.Contains(raw, `"moved":true`) != write || !write && !strings.Contains(raw, "write: true") {
			t.Errorf("write %v: %d %s", write, status, raw)
		}
	}
}

// The setting of one project says nothing about another, whose source is not asked either.
func TestStartingMovesOnlyInTheProjectThatHasItOn(t *testing.T) {
	progress := tracker.Status{Name: "In Progress", State: tracker.Doing}
	on, off := waiting(tracker.Todo, progress), waiting(tracker.Todo, progress)
	r := newRigFrom(t, func(c string) string {
		_, c, _ = strings.Cut(startMoves(c), "projects:\n")
		return testAgents + "projects:\n  office: {folder: /w/office, tasks: {mode: builtin}}\n" + c
	}, nil, map[string]tracker.Source{"AB": on, "office": off})
	r.golden("POST", "/api/tasks/started", `{"project":"office","board":"shop","key":"AB-2"}`, 200, `{"moved":false}`)
	r.golden("POST", "/api/tasks/started", started, 200, `{"moved":true,"status":"In Progress"}`)
	if off.asked != 0 || len(off.changes) != 0 || len(on.changes) != 1 {
		t.Errorf("%+v %+v", off, on)
	}
	for body, status := range map[string]int{`{"board":"shop","key":"AB-2"}`: 400, `{"project":"none","board":"shop","key":"AB-2"}`: 404} {
		if got, raw := r.call("POST", "/api/tasks/started", body); got != status {
			t.Error(got, raw)
		}
	}
}
