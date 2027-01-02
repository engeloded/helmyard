package jiracloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// inJira is what Jira calls the fields that are edited.
var inJira = map[string]string{tracker.FieldTitle: "summary", tracker.FieldPriority: "priority", tracker.FieldLabels: "labels"}

// Change changes one ticket after the other. Each is read anew right before it is written.
func (s *Source) Change(ctx context.Context, board string, changes []tracker.Change, _ []string) ([]tracker.Outcome, error) {
	defer s.outdate()
	return tracker.OneByOne(ctx, changes, func(ctx context.Context, c tracker.Change) (conflict *tracker.Conflict, err error) {
		if err := s.on(board, c.Key); err != nil {
			return nil, err
		}
		err = s.Cache.With(ctx, func(client *jira.Client, login jira.Login) (err error) {
			conflict, err = change(ctx, client, login, c, func(key string) error { return s.on(board, key) })
			return err
		})
		var told *tracker.Error
		var late *written
		switch {
		case errors.As(err, &told):
		case errors.As(err, &late):
			err = late.told()
		default:
			err = problem(err)
		}
		return conflict, err
	}), nil
}

// written is an error of Jira's that came once the change was on its way. The cache sees the
// cause in it.
type written struct {
	cause error
	done  bool // Jira said that it is done, and only the look at it failed
}

func (w *written) Error() string { return w.cause.Error() }
func (w *written) Unwrap() error { return w.cause }

// told is what the user reads.
func (w *written) told() error {
	err := sent(w.cause)
	var e *tracker.Error
	if w.done && errors.As(err, &e) {
		unsure := *e
		unsure.Unsure = true
		return &unsure
	}
	return err
}

func (s *Source) outdate() {
	s.shelf.Outdate()
	s.Cache.Outdate()
}

const noSpaces = "A label in Jira has no spaces."

func spaced(label string) bool { return strings.ContainsFunc(label, unicode.IsSpace) }

// change makes one. What Jira itself refuses goes back as Jira's error, which the cache has to see.
func change(ctx context.Context, client *jira.Client, login jira.Login, c tracker.Change, here func(key string) error) (*tracker.Conflict, error) {
	// The ways to other statuses and the priorities are asked first, so that nothing comes between the
	// look at the ticket and the change.
	var moves []jira.Move
	var priorities []jira.Priority
	var err error
	switch c.Field {
	case tracker.FieldStatus:
		moves, err = client.Moves(ctx, login, c.Key)
	case tracker.FieldPriority:
		priorities, err = client.Allowed(ctx, login, c.Key)
	}
	if err != nil {
		return nil, err
	}
	full, err := client.Read(ctx, login, c.Key)
	if err == nil {
		err = here(full.Key) // it can have been moved
	}
	if err != nil {
		return nil, err
	}
	exact := map[string]string{tracker.FieldTitle: full.Summary, tracker.FieldStatus: full.StatusName, tracker.FieldPriority: full.PriorityName}[c.Field]
	shown := map[string]string{tracker.FieldTitle: full.Title, tracker.FieldStatus: full.Status, tracker.FieldPriority: full.Priority}[c.Field]
	if c.Field != tracker.FieldLabels {
		if conflict := tracker.Differs(c, exact, shown); conflict != nil || c.To == exact {
			return conflict, nil
		}
	}
	wanted := ""          // the id of the status or priority that the change leads to
	client.Wrote(full.ID) // the search is behind for a while
	switch c.Field {
	case tracker.FieldTitle:
		if !tracker.Editable(full.Summary) {
			return nil, tracker.Fail(tracker.Unsupported, "This title cannot be shown as it is. Change it on the ticket's page in Jira.")
		}
		err = client.Edit(ctx, login, c.Key, map[string]any{"summary": c.To}, nil)
	case tracker.FieldPriority:
		var priority map[string]string
		if priority, wanted, err = chosen(priorities, c.To); err != nil {
			return nil, err
		}
		err = client.Edit(ctx, login, c.Key, map[string]any{"priority": priority}, nil)
	case tracker.FieldLabels:
		if spaced(c.Add) {
			return nil, tracker.Fail(tracker.Invalid, noSpaces)
		}
		step := map[string]string{"add": c.Add}
		if c.Remove != "" {
			if !slices.Contains(full.AllLabels, c.Remove) {
				return nil, nil // somebody else took it away, and what looks like it is another one
			}
			step = map[string]string{"remove": c.Remove}
		}
		err = client.Edit(ctx, login, c.Key, nil, map[string]any{"labels": []any{step}})
	case tracker.FieldStatus:
		move, e := way(moves, full.Status, c.To)
		if e != nil {
			return nil, e
		}
		wanted = move.ToID
		err = client.Take(ctx, login, c.Key, move.ID)
	default:
		return nil, tracker.Fail(tracker.Unsupported, "This cannot be changed here.")
	}
	if err != nil {
		return nil, &written{cause: err}
	}
	after, err := client.Read(ctx, login, c.Key)
	if err != nil {
		return nil, &written{cause: err, done: true}
	}
	if !took(after, c, wanted) {
		return nil, tracker.NotConfirmed(value(after, c.Field))
	}
	return nil, nil
}

// value is what the ticket has in a field, in words.
func value(full jira.Full, field string) string {
	switch field {
	case tracker.FieldTitle:
		return full.Title
	case tracker.FieldPriority:
		return full.Priority
	case tracker.FieldLabels:
		return strings.Join(full.Labels, ", ")
	}
	return full.Status
}

// chosen is the priority of that name as Jira is to be told it, and its id. A name that Jira does not
// list is left to Jira to refuse.
func chosen(priorities []jira.Priority, name string) (map[string]string, string, error) {
	var found []string
	for _, p := range priorities {
		if p.Name == name && p.ID != "" && !slices.Contains(found, p.ID) {
			found = append(found, p.ID)
		}
	}
	switch len(found) {
	case 0:
		return map[string]string{"name": name}, "", nil
	case 1:
		return map[string]string{"id": found[0]}, found[0], nil
	}
	return nil, "", tracker.Fail(tracker.Invalid, fmt.Sprintf("Jira has several priorities that read %s. Choose on the ticket's page in Jira.", tracker.Clean(name, tracker.MaxWord)))
}

// took reports that the ticket has what the change wanted. wanted is the id of the status or priority.
func took(full jira.Full, c tracker.Change, wanted string) bool {
	switch c.Field {
	case tracker.FieldTitle:
		return strings.TrimSpace(full.Summary) == strings.TrimSpace(c.To)
	case tracker.FieldPriority:
		return wanted != "" && full.PriorityID == wanted || wanted == "" && full.Priority == c.To
	case tracker.FieldLabels:
		return slices.Contains(full.AllLabels, c.Add+c.Remove) == (c.Add != "")
	}
	return full.StatusID == wanted
}

// way is the transition from one status to another that needs nothing else. Transitions to two statuses
// that read the same are refused, as nobody knows which was meant.
func way(moves []jira.Move, from, to string) (jira.Move, error) {
	var found *jira.Move
	asks := false
	for _, move := range moves {
		if move.To != to {
			continue
		}
		if found != nil && found.ToID != move.ToID {
			return jira.Move{}, tracker.Fail(tracker.Invalid, fmt.Sprintf("Jira has several statuses that read %s. Move it on the ticket's page in Jira.", tracker.Clean(to, tracker.MaxWord)))
		}
		if move.Asks {
			asks = true
			if found == nil {
				found = &jira.Move{ToID: move.ToID, Asks: true}
			}
		} else if found == nil || found.Asks {
			found = &move
		}
	}
	if found != nil && !found.Asks {
		return *found, nil
	}
	to = tracker.Clean(to, tracker.MaxWord)
	if asks {
		return jira.Move{}, tracker.Fail(tracker.Invalid, fmt.Sprintf("Jira asks for more to go to %s. Do it on the ticket's page in Jira.", to))
	}
	return jira.Move{}, tracker.Fail(tracker.Invalid, fmt.Sprintf("It cannot go from %s to %s.", from, to))
}

// Create makes a ticket in the board's project.
func (s *Source) Create(ctx context.Context, board string, n tracker.New) (tracker.Made, error) {
	one := n.One
	fields := map[string]any{"project": map[string]string{"key": board}, "summary": one(tracker.FieldTitle), "issuetype": map[string]string{"name": one(tracker.FieldType)}}
	if text := one(tracker.FieldText); strings.TrimSpace(text) != "" {
		fields["description"] = document(text)
	}
	if priority := one(tracker.FieldPriority); priority != "" {
		fields["priority"] = map[string]string{"name": priority}
	}
	if names := n.Fields[tracker.FieldLabels]; len(names) > 0 {
		if slices.ContainsFunc(names, spaced) {
			return tracker.Made{}, tracker.Fail(tracker.Invalid, noSpaces)
		}
		fields["labels"] = names
	}
	if err := s.typed(board, one(tracker.FieldType), fields); err != nil {
		return tracker.Made{}, err
	}
	defer s.outdate()
	var full jira.Full
	key, sending := "", false
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		sending = true
		if key, err = c.Make(ctx, login, fields); err == nil {
			full, err = c.Read(ctx, login, key)
		}
		return err
	})
	if key == "" {
		return tracker.Made{}, outcome(err, sending)
	}
	if err != nil { // it is made, whether it can be read now or not
		return tracker.Made{Ticket: s.ticket(jira.Issue{Key: key, Title: one(tracker.FieldTitle), Type: one(tracker.FieldType)}), Lost: []string{}, Unread: true}, nil
	}
	out := tracker.Made{Ticket: s.ticket(full.Issue), Lost: []string{}}
	for name, lost := range map[string]bool{
		"Title":       strings.TrimSpace(full.Summary) != strings.TrimSpace(one(tracker.FieldTitle)),
		"Description": fields["description"] != nil && !same(full.Description, fields["description"]),
		"Type":        full.Type != one(tracker.FieldType),
		"Priority":    fields["priority"] != nil && full.Priority != one(tracker.FieldPriority),
		"Labels":      slices.ContainsFunc(n.Fields[tracker.FieldLabels], func(label string) bool { return !slices.Contains(full.AllLabels, label) }),
	} {
		if lost {
			out.Lost = append(out.Lost, name)
		}
	}
	slices.Sort(out.Lost)
	return out, nil
}

// typed refuses a field that the type has not, by its name: Jira would only say that it refuses the values.
func (s *Source) typed(board, kind string, fields map[string]any) error {
	s.mu.Lock()
	lacks := s.lacks[board][kind]
	s.mu.Unlock()
	for id, name := range map[string]string{"description": "Description", "labels": "Labels", "priority": "Priority"} {
		if _, given := fields[id]; given && slices.Contains(lacks, id) {
			return tracker.Fail(tracker.Invalid, fmt.Sprintf("A ticket of the type %s has no field %s in Jira. Leave it empty, or choose another type.", tracker.Clean(kind, tracker.MaxWord), name))
		}
	}
	return nil
}

// Comment adds one, as it was typed.
func (s *Source) Comment(ctx context.Context, board, key, text string) error {
	if err := s.on(board, key); err != nil {
		return err
	}
	body := document(text)
	var stored json.RawMessage
	sending := false
	err := s.Cache.With(ctx, func(c *jira.Client, login jira.Login) (err error) {
		if err = s.still(ctx, c, login, board, key); err != nil {
			return err
		}
		sending = true
		stored, err = c.Say(ctx, login, key, body)
		return err
	})
	if err == nil && !same(stored, body) {
		return &tracker.Error{Reason: tracker.Broken, Message: "Jira has the comment, but not as it was written.", Unsure: true}
	}
	return outcome(err, sending)
}

// outcome is sent for an error of the sending call. What failed before it, such as the look at the
// login, sent nothing.
func outcome(err error, sending bool) error {
	if sending {
		return sent(err)
	}
	return problem(err)
}
