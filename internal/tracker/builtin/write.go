package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// goes are the steps that the engine takes, as its model.py has them, and with them opening a done
// ticket again.
var goes = map[string][]string{
	"Todo": {"In Progress", "Future", "Rejected"}, "In Progress": {"Todo", "Future", "Done", "Rejected"},
	"Future": {"In Progress", "Todo", "Rejected"}, "Done": {"In Progress"}, "Rejected": {},
}

func moves(status string) []tracker.Status {
	out := []tracker.Status{}
	for _, s := range statuses {
		if slices.Contains(goes[status], s.Name) {
			out = append(out, s)
		}
	}
	return out
}

// engineNames are the engine's words for fields that are called otherwise here.
var engineNames = map[string]string{tracker.FieldText: "body"}

func engineName(field string) string {
	if name, ok := engineNames[field]; ok {
		return name
	}
	return field
}

// full is a ticket with what its author wrote.
type full struct {
	wireTicket
	Text     string `json:"text"`
	Editable bool   `json:"text_editable"`
}

func (s *Source) readFull(ctx context.Context, p project, key string) (full, error) {
	var out full
	return out, s.Engine.ask(ctx, p.Name, nil, &out, "read", "--parts", "--", key)
}

// exact is the value of a field that has one.
func (w *wireTicket) exact(field string) string {
	switch field {
	case tracker.FieldTitle:
		return w.Title
	case tracker.FieldType:
		return w.Type
	case tracker.FieldStatus:
		return w.Status
	case tracker.FieldPriority:
		return w.Priority
	case fieldComponent:
		return w.Component
	case fieldEffort:
		return w.Effort
	case fieldClassification:
		return w.Classification
	case fieldRelated:
		if w.Related != noneRelated {
			return w.Related
		}
	}
	return ""
}

func (w *wireTicket) list(field string) []string {
	switch field {
	case tracker.FieldLabels:
		return w.Labels
	case fieldModels:
		return w.Models
	}
	return w.DependsOn
}

const (
	noSuchTicket = "This board has no such ticket."
	allOrNone    = "Not changed, as all of them change or none."
	// tries is how often a change is worked out while others change the same tickets.
	tries = 3
)

// wanted turns a change into the engine's operation. It is nil with an outcome: for what is so
// already, for a conflict, and for what cannot be.
func (s *Source) wanted(ctx context.Context, p project, snap *snapshot, c tracker.Change) (*operation, tracker.Outcome, error) {
	out := tracker.Outcome{Key: c.Key}
	w := snap.byKey[c.Key]
	if w == nil {
		out.Error = noSuchTicket
		return nil, out, nil
	}
	name := engineName(c.Field)
	op := &operation{Op: "change", Tickets: []string{c.Key}}
	if entry := c.Add + c.Remove; entry != "" {
		if slices.Contains(w.list(c.Field), entry) == (c.Add != "") {
			out.Done = true
			return nil, out, nil
		}
		if c.Add != "" {
			op.Add = map[string][]string{name: {entry}}
		} else {
			op.Remove = map[string][]string{name: {entry}}
		}
		return op, out, nil
	}
	now, shown := w.exact(c.Field), ""
	if c.Field == tracker.FieldText {
		read, err := s.readFull(ctx, p, c.Key)
		if err != nil {
			return nil, out, err
		}
		now, shown = read.Text, tracker.Prose(read.Text)
	} else {
		shown = tracker.Clean(now, tracker.MaxTitle)
	}
	out.Conflict = tracker.Differs(c, now, shown)
	if out.Done = now == c.To; out.Done || out.Conflict != nil {
		return nil, out, nil
	}
	if c.Field == tracker.FieldStatus && !slices.Contains(goes[now], c.To) {
		out.Error = fmt.Sprintf("It cannot go from %s to %s.", now, tracker.Clean(c.To, tracker.MaxWord))
		return nil, out, nil
	}
	to, was := c.To, now
	if c.Field == fieldRelated {
		to, was = orNone(to), orNone(was)
	}
	if strings.TrimSpace(to) == "" {
		out.Error = "It cannot be empty."
		return nil, out, nil
	}
	op.Set, op.Was = map[string]any{name: to}, map[string]string{name: was}
	return op, out, nil
}

func orNone(related string) string {
	if strings.TrimSpace(related) == "" {
		return noneRelated
	}
	return related
}

// Change makes all changes in one step of the engine, or none.
func (s *Source) Change(ctx context.Context, board string, changes []tracker.Change, confirmed []string) ([]tracker.Outcome, error) {
	for try := 1; ; try++ {
		p, snap, err := s.now(ctx, board)
		if err != nil {
			return nil, err
		}
		out, again, err := s.changeOnce(ctx, p, snap, changes, confirmed)
		if err != nil || !again {
			return out, err
		}
		if try == tries {
			return nil, tracker.Fail(tracker.Broken, "The board keeps changing. Nothing was written. Try again.")
		}
		s.forget(p)
	}
}

// changeOnce says with again that somebody else was faster, and nothing was written.
func (s *Source) changeOnce(ctx context.Context, p project, snap *snapshot, changes []tracker.Change, confirmed []string) (out []tracker.Outcome, again bool, err error) {
	r := request{Operations: []any{}, Active: []string{}}
	var at []int // the outcome of each operation
	stopped := false
	for i, c := range changes {
		op, outcome, err := s.wanted(ctx, p, snap, c)
		if err != nil {
			return nil, false, err
		}
		out = append(out, outcome)
		if op != nil {
			r.Operations, at = append(r.Operations, op), append(at, i)
			if slices.Contains(confirmed, c.Key) {
				r.Active = append(r.Active, c.Key)
			}
		}
		stopped = stopped || op == nil && !outcome.Done
	}
	rest := func(words string) {
		for _, i := range at {
			if !out[i].Done && !out[i].Confirm && out[i].Error == "" {
				out[i].Error = words
			}
		}
	}
	if stopped || len(at) == 0 {
		rest(allOrNone)
		return out, false, nil
	}
	found, err := s.restructure(ctx, p, r, "")
	switch {
	case err != nil:
		return nil, false, err
	case len(found.Stale) > 0:
		return nil, true, nil
	case len(found.NeedsActive) > 0 && len(found.Problems) == 1:
		for _, i := range at {
			out[i].Confirm = slices.Contains(found.NeedsActive, out[i].Key)
		}
		rest(allOrNone)
		return out, false, nil
	case !found.OK:
		blame(out, at, found.Problems)
		rest(allOrNone)
		return out, false, nil
	}
	done, err := s.restructure(ctx, p, r, found.Expect)
	if err != nil {
		e := tracker.As(err)
		if !e.Unsure {
			return nil, false, err
		}
		for _, i := range at {
			out[i].Error, out[i].Unsure = e.Message, true
		}
		return out, false, nil
	}
	for _, i := range at {
		out[i].Done = done.Applied
	}
	return out, !done.Applied, nil
}

// blame tells each ticket what is wrong with it, and all of them what is wrong with none alone.
func blame(out []tracker.Outcome, at []int, problems []string) {
	var others []string
	for _, problem := range problems {
		words := inWords(problem)
		whose := -1
		if found := numbered.FindStringSubmatch(problem); found != nil {
			if n, err := strconv.Atoi(found[1]); err == nil && n >= 1 && n <= len(at) {
				whose = at[n-1]
			}
		} else {
			whose = slices.IndexFunc(out, func(o tracker.Outcome) bool { return strings.HasPrefix(problem, o.Key+": ") })
		}
		if whose < 0 {
			others = append(others, words)
			continue
		}
		out[whose].Error = strings.TrimSpace(out[whose].Error + " " + words)
	}
	if len(others) > 0 {
		for _, i := range at {
			out[i].Error = strings.TrimSpace(out[i].Error + " " + strings.Join(others, " "))
		}
	}
}

// Create makes a ticket. All its fields are kept or it is refused, so nothing is ever lost.
func (s *Source) Create(ctx context.Context, board string, n tracker.New) (tracker.Made, error) {
	p, snap, err := s.now(ctx, board)
	if err != nil {
		return tracker.Made{}, err
	}
	given := map[string]any{}
	for id, values := range n.Fields {
		f, _ := snap.field(id)
		switch {
		case strings.TrimSpace(strings.Join(values, "")) == "":
		case f.Kind == tracker.List || f.Kind == tracker.Tickets:
			given[engineName(id)] = values
		default:
			given[engineName(id)] = values[0]
		}
	}
	for _, key := range n.Fields[tracker.FieldDepends] {
		if snap.byKey[key] == nil {
			return tracker.Made{}, tracker.Fail(tracker.Invalid, "This board has no ticket "+tracker.Clean(key, tracker.MaxWord)+".")
		}
	}
	input, err := json.Marshal(given)
	if err != nil {
		return tracker.Made{}, tracker.Fail(tracker.Invalid, "That cannot be written down.")
	}
	var made wireTicket
	if err := s.write(ctx, p, input, &made, "create-from", "-"); err != nil {
		return tracker.Made{}, err
	}
	if _, fresh, err := s.now(ctx, board); err == nil {
		snap = fresh
	}
	return tracker.Made{Ticket: snap.ticket(&made), Lost: []string{}}, nil
}

// History is the log that the engine keeps of a database.
func (s *Source) History(ctx context.Context, board, key string) (tracker.History, error) {
	p, err := s.project(ctx, board)
	if err != nil {
		return tracker.History{}, err
	}
	if !p.has(key) {
		return tracker.History{}, tracker.Fail(tracker.NotFound, noSuchTicket)
	}
	var log struct {
		Since     string `json:"since"`
		Truncated bool   `json:"truncated"`
		Changes   []struct {
			At    string `json:"at"`
			Field string `json:"field"`
			Old   string `json:"old"`
			New   string `json:"new"`
		} `json:"changes"`
	}
	if err := s.Engine.ask(ctx, p.Name, nil, &log, "log", "--", key); err != nil {
		return tracker.History{}, err
	}
	h := tracker.History{Events: []tracker.Event{}, Since: log.Since, Truncated: log.Truncated}
	for _, c := range log.Changes {
		e := tracker.Event{At: c.At, What: fieldName(c.Field), From: tracker.Clean(c.Old, tracker.MaxTitle), To: tracker.Clean(c.New, tracker.MaxTitle)}
		if c.Old == "" && c.New == "" && c.Field != "created" {
			e.Quiet = true
			if c.Field != "body" {
				e.What = "Order of " + strings.ToLower(e.What)
			}
		}
		h.Events = append(h.Events, e)
	}
	return h, nil
}
