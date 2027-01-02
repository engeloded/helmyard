package trackertest

// What a ticket shows, and what a change or a filter takes for it.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// given is what a change gives for a value that the ticket shows: what its Seen or Names say, else
// the value of the option of that label, and the words themselves only where there is none of these.
func (s *suite) given(d tracker.Ticket, field, shown string) string {
	if exact, ok := d.Names[field][shown]; ok {
		return exact
	}
	if exact, ok := d.Seen[field]; ok {
		return exact
	}
	return s.option(field, shown)
}

// option is the value of the board's option of that label, where one alone has it.
func (s *suite) option(field, label string) string {
	f, _ := s.board.Field(field)
	var found []string
	for _, o := range f.Options {
		if o.Label == label {
			found = append(found, o.Value)
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return label
}

// label is what the user reads for a value that a change gives.
func (s *suite) label(field, value string) string {
	f, _ := s.board.Field(field)
	if i := slices.IndexFunc(f.Options, func(o tracker.Offer) bool { return o.Value == value }); i >= 0 {
		return f.Options[i].Label
	}
	return value
}

func (s *suite) value(d tracker.Detail, field string) string {
	shown := strings.Join(d.Extra[field], ", ")
	switch field {
	case tracker.FieldTitle:
		shown = d.Title
	case tracker.FieldStatus:
		shown = d.Status
	case tracker.FieldType:
		shown = d.Type
	case tracker.FieldText:
		return d.Text
	case tracker.FieldPriority:
		shown = ""
		if d.Priority != nil {
			shown = d.Priority.Name
		}
	case tracker.FieldParent:
		return d.Parent
	}
	return s.given(d.Ticket, field, shown)
}

// named are the tickets that a relation of Plain shows, where the field is one.
func (s *suite) named(t *testing.T, field string) ([]tracker.Ref, bool) {
	switch field {
	case tracker.FieldMembers:
		return s.detail(t, s.Keys.Plain).Members, true
	case tracker.FieldDepends:
		return s.detail(t, s.Keys.Plain).DependsOn, true
	case tracker.FieldRelated:
		d := s.detail(t, s.Keys.Plain)
		f, _ := s.board.Field(field)
		return d.Related, f.Kind == tracker.Tickets
	}
	return nil, false
}

// values are what a filter takes for the values that the ticket shows.
func (s *suite) values(one tracker.Ticket, filter string) (out []string, known bool) {
	shown, known := has(one, filter)
	for _, v := range shown {
		if filter != "state" {
			v = s.given(one, filter, v)
		}
		out = append(out, v)
	}
	return out, known
}

// has are the values that the ticket shows for a filter. known is false where it does not show
// what the filter asks.
func has(one tracker.Ticket, filter string) (values []string, known bool) {
	single := func(v string) ([]string, bool) {
		if v == "" {
			return nil, true
		}
		return []string{v}, true
	}
	switch {
	case filter == "state":
		return single(string(one.State))
	case filter == "status":
		return single(one.Status)
	case filter == "type":
		return single(one.Type)
	case filter == "priority" && one.Priority != nil:
		return single(one.Priority.Name)
	case filter == "priority":
		return nil, true
	case filter == "people":
		return one.People, true
	case filter == tracker.FieldLabels:
		return one.Labels, true
	case strings.HasPrefix(filter, tracker.FieldLabels+":"):
		prefix := strings.TrimPrefix(filter, tracker.FieldLabels+":") + ":"
		return slices.DeleteFunc(slices.Clone(one.Labels), func(l string) bool { return !strings.HasPrefix(l, prefix) }), true
	case filter == "is":
		var is []string
		if len(one.BlockedBy) > 0 {
			is = append(is, "blocked")
		}
		return is, false
	case filter == "created" && one.Created != "":
		return single(day(one.Created))
	case filter == "updated" && one.Updated != "":
		return single(day(one.Updated))
	case filter == "parent" || filter == "session" || filter == "chain" || filter == "step":
		return nil, false
	}
	return one.Extra[filter], true
}

// day is the date of a date, or of a date and time.
func day(at string) string { return at[:min(len(time.DateOnly), len(at))] }

// shows says whether the tickets show what the filter asks. Of a field that none of them has, nobody
// knows which have a value.
func shows(all []tracker.Ticket, filter string) bool {
	switch filter {
	case "state", "status", "type", "priority", "people", tracker.FieldLabels, "created", "updated":
		return true
	case "is", "parent", "session", "chain", "step":
		return false
	}
	return strings.HasPrefix(filter, tracker.FieldLabels+":") ||
		slices.ContainsFunc(all, func(one tracker.Ticket) bool { _, ok := one.Extra[filter]; return ok })
}
