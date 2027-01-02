package trackertest

// A small source that does all that no adapter declares yet, so that each of those cases is tried.
// broken switches one rule off, and rules_test.go has the case of the rule fail then.

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

type record map[string][]string

func (r record) one(field string) string { return strings.Join(r[field], ",") }

// A record holds what a change gives, which is an id where the field has one: the ticket shows the
// words for it.
type fake struct {
	tracker.Source
	broken             string
	tickets, outside   map[string]record
	writes, boards     int
	silence, lose, cut bool
	away               bool
	refuse             string
	changes            int
	drop, withdrawn    bool
}

var (
	users      = map[string]string{"acc-1": "Ann", "acc-2": "Ann", "acc-3": "Ben"}
	fakeStates = []tracker.Status{{Name: "Todo", State: tracker.Todo}, {Name: "In Progress", State: tracker.Doing}, {Name: "Done", State: tracker.Done}}
	statusIDs  = []string{"s1", "s2", "s3"}
	relations  = []string{tracker.FieldDepends, tracker.FieldParent, tracker.FieldMembers}
	// options are the values of the fields that have ids, with their words. Two components have one.
	options = map[string][]tracker.Offer{
		"status":     {{Value: "s1", Label: "Todo"}, {Value: "s2", Label: "In Progress"}, {Value: "s3", Label: "Done"}},
		"type":       {{Value: "t-bug", Label: "Bug"}, {Value: "t-task", Label: "Task"}, {Value: "t-epic", Label: "Epic"}, {Value: "t-incident", Label: "Incident"}, {Value: "t-trip", Label: "Trip"}, {Value: "t-sub", Label: "Sub-task"}},
		"priority":   {{Value: "p1", Label: "High"}, {Value: "p2", Label: "Low"}},
		"component":  {{Value: "c1", Label: "UI"}, {Value: "c2", Label: "UI"}},
		"versions":   {{Value: "v1", Label: "1.0"}, {Value: "v2", Label: "2.0"}},
		"reviewer":   {{Value: "acc-1", Label: "Ann"}, {Value: "acc-2", Label: "Ann"}, {Value: "acc-3", Label: "Ben"}},
		"resolution": {{Value: "r1", Label: "Fixed"}, {Value: "r2", Label: "Won't"}},
	}
)

var fakeTypes = []tracker.Type{
	{ID: "t-bug", Name: "Bug"}, {ID: "t-task", Name: "Task"}, {ID: "t-epic", Name: "Epic", Level: 1}, {ID: "t-incident", Name: "Incident"},
	{ID: "t-trip", Name: "Trip"}, {ID: "t-sub", Name: "Sub-task", Level: -1, Hidden: true},
}

func typeOf(id string) tracker.Type {
	return fakeTypes[max(slices.IndexFunc(fakeTypes, func(t tracker.Type) bool { return t.ID == id }), 0)]
}

// word is what the user reads for a value.
func word(field, value string) string {
	if i := slices.IndexFunc(options[field], func(o tracker.Offer) bool { return o.Value == value }); i >= 0 {
		return options[field][i].Label
	}
	return value
}

func newFake(broken string) *fake {
	f := &fake{broken: broken, tickets: map[string]record{}, outside: map[string]record{"X-1": {"title": {"Elsewhere"}, "status": {"s1"}}}}
	add := func(key, title, kind, priority, effort string, day int, more record) {
		r := record{"title": {title}, "status": {"s1"}, "created": {fmt.Sprintf("2030-01-%02d", day)}, "updated": {fmt.Sprintf("2030-02-%02d", 20-day)}}
		if kind != "" {
			r["type"] = []string{kind}
		}
		if priority != "" {
			r["priority"] = []string{priority}
		}
		if effort != "" {
			r["effort"] = []string{effort}
		}
		maps.Copy(r, more)
		f.tickets[key] = r
	}
	add("F-1", "Accounts", "t-epic", "p2", "L", 5, nil)
	add("F-2", PlainTitle, "t-bug", "p1", "M", 2, record{
		"labels": {"web", "area: ui"}, "people": {"acc-1", "acc-2"}, "parent": {"F-1"}, "component": {"c1"}, "reviewer": {"acc-2"}, "text": {PlainText}, "sprint": {"9"}, "points": {"3"},
		"own:team": {"red"}, "note": {"keep"}, "versions": {"v1"}, "due": {"2030-03-01"}, "released": {"2030-05-05"},
	})
	add("F-3", "Another one", "t-task", "", "S", 6, record{"points": {"10"}})
	add("F-4", "Wait for it", "t-task", "p1", "", 1, record{"depends_on": {"F-2"}, "people": {"acc-1"}, "due": {"2030-04-01"}, "created": {"2030-01-01T10:00:00Z"}})
	add("F-5", "Old", "t-task", "p2", "S", 3, record{"status": {"s3"}})
	add("F-6", "Sixth", "t-bug", "", "M", 4, record{"component": {"c2"}, "labels": {"web"}})
	add("F-7", "Seventh", "", "p2", "S", 7, record{"people": {"acc-3"}, "parent": {"F-2"}})
	add("F-8", "A part", "t-sub", "", "", 8, record{"parent": {"F-6"}})
	return f
}

func (f *fake) is(broken string) bool { return f.broken == broken }

func (f *fake) Boards(context.Context) ([]tracker.Board, error) {
	f.boards++
	later := f.boards > 1
	field := func(id, name string, kind tracker.Kind, change bool) tracker.Field {
		out := tracker.Field{ID: id, Name: name, Kind: kind, Values: []string{}, Change: change, Options: options[id]}
		for _, o := range options[id] {
			out.Values = append(out.Values, o.Label)
		}
		return out
	}
	title := field("title", "Title", tracker.Line, true)
	title.New, title.Required = true, true
	kind := field("type", "Type", tracker.Choice, false)
	kind.New = true
	component := field("component", "Component", tracker.Choice, true)
	component.New = true
	versions := field("versions", "Versions", tracker.List, true)
	versions.Free = later && f.is("frees a list")
	labels := field("labels", "Labels", tracker.List, true)
	labels.Find, labels.Free = true, true
	people := field("people", "People", tracker.People, true)
	people.Find = true
	parent := field("parent", "Parent", tracker.Line, true)
	parent.Find, parent.New = true, true
	depends := field("depends_on", "Depends on", tracker.Tickets, true)
	depends.Find, depends.New = true, true
	members := field("members", "Members", tracker.Tickets, true)
	text := field("text", "Description", tracker.Text, false)
	text.New = true
	sorts := []tracker.SortBy{}
	for _, id := range []string{"urgent", "awaited", "changed", "newest", "oldest", "number", "small"} {
		sorts = append(sorts, tracker.SortBy{ID: id, Name: id, Flip: id == "newest"})
	}
	lists := &tracker.Lists{
		Tree: true, TreeFilters: true, Order: true, MoreFilters: true, Raw: "Fake search",
		Sorts: append(sorts, tracker.SortBy{ID: "due", Name: "Due date", Flip: true}), Groups: []string{"state", "status", "priority", "labels", "step"},
		Filters: []tracker.Filter{
			{ID: "state", Name: "State"}, {ID: "status", Name: "Status"}, {ID: "type", Name: "Type"}, {ID: "priority", Name: "Priority", None: true},
			{ID: "people", Name: "People", None: true, Me: "acc-1", Kind: tracker.People, Main: true}, {ID: "labels", Name: "Labels", None: true, Every: true, Find: true}, {ID: "component", Name: "Component", None: true},
			{ID: "step", Name: "Step"}, {ID: "due", Name: "Due", Kind: tracker.Date, None: true}, {ID: "points", Name: "Points", Kind: tracker.Number, None: true},
			{ID: "created", Name: "Created", Kind: tracker.Date}, {ID: "released", Name: "Released", Kind: tracker.Date}, {ID: "note", Name: "Note", Find: true},
			{ID: "parent", Name: "In", Find: true, None: true, Direct: !f.is("does not say that it finds direct ones")},
		},
	}
	if later && f.is("declares more") {
		lists.Filters = append(lists.Filters, tracker.Filter{ID: "nothing", Name: "Nothing"})
	}
	if f.is("declares a filter without values") {
		lists.Filters = append(lists.Filters, tracker.Filter{ID: "empty", Name: "Empty"})
	}
	if f.is("groups by what is no filter") {
		lists.Groups = append(lists.Groups, "effort")
	}
	return []tracker.Board{{
		ID: "F", Name: "Fake", Parent: "Epic", Statuses: fakeStates, Lists: lists, Types: fakeTypes,
		Can: tracker.Can{Create: true, Search: true, Closed: true, Bulk: tracker.Each, Own: true, Ask: true},
		Fields: []tracker.Field{
			title, kind, field("status", "Status", tracker.Choice, true), field("priority", "Priority", tracker.Choice, true), labels, people, component, versions,
			field("reviewer", "Reviewer", tracker.Person, true), field("due", "Due", tracker.Date, true), field("points", "Points", tracker.Number, true), parent, depends, members, text,
		},
	}}, nil
}

// shown are the people of a ticket in words that differ, with what each stands for.
func (f *fake) shown(ids []string) (words []string, names map[string]string) {
	words, names = []string{}, map[string]string{}
	for _, id := range ids {
		word := users[id]
		if slices.Contains(words, word) && !f.is("same words") {
			word += " (" + id + ")"
		}
		words, names[word] = append(words, word), id
	}
	return words, names
}

func stateOf(status string) tracker.State {
	return fakeStates[max(slices.Index(statusIDs, status), 0)].State
}

func (f *fake) ticket(key string) tracker.Ticket {
	r := f.tickets[key]
	people, names := f.shown(r["people"])
	t := tracker.Ticket{
		Key: key, Title: r.one("title"), Type: word("type", r.one("type")), Level: typeOf(r.one("type")).Level, IsEpic: typeOf(r.one("type")).Level >= 1, Status: word("status", r.one("status")),
		State: stateOf(r.one("status")), Labels: append([]string{}, r["labels"]...), People: people, Parent: r.one("parent"), BlockedBy: []tracker.Ref{},
		Created: r.one("created"), Updated: r.one("updated"), Names: map[string]map[string]string{"people": names}, Extra: map[string][]string{},
		Seen: map[string]string{"status": r.one("status"), "type": r.one("type")},
	}
	if p := r.one("priority"); p != "" {
		t.Priority = &tracker.Priority{Name: word("priority", p), Rank: slices.IndexFunc(options["priority"], func(o tracker.Offer) bool { return o.Value == p })}
		if !f.is("says a priority only by its label") {
			t.Seen["priority"] = p
		}
	}
	for _, id := range []string{"component", "reviewer", "effort", "due", "points"} {
		if r[id] != nil {
			t.Extra[id], t.Seen[id] = []string{word(id, r.one(id))}, r.one(id)
		}
	}
	for _, blocker := range r["depends_on"] {
		if other := f.tickets[blocker]; other != nil && !stateOf(other.one("status")).Closed() {
			t.BlockedBy = append(t.BlockedBy, tracker.Ref{Key: blocker, Title: other.one("title")})
		}
	}
	// As a source can that goes by what a ticket holds.
	for _, o := range f.tickets {
		if o.one("parent") == key && !typeOf(o.one("type")).Hidden {
			t.Level = max(t.Level, 1)
			t.IsEpic = true
		}
	}
	if f.is("gets a level wrong") {
		t.Level++
	}
	return t
}

// of are the values of a ticket for a filter, as a query gives them.
func (f *fake) of(key, filter string) []string {
	r := f.tickets[key]
	switch filter {
	case "state":
		return []string{string(stateOf(r.one("status")))}
	case "step":
		switch {
		case stateOf(r.one("status")) == tracker.Doing:
			return []string{"doing"}
		case len(f.ticket(key).BlockedBy) > 0:
			return []string{"after"}
		}
		return []string{"ready"}
	}
	if (filter == "created" || filter == "updated") && !f.is("keeps the time of a date") {
		return []string{day(r.one(filter))}
	}
	return r[filter]
}

func (f *fake) matches(key string, q tracker.Query) bool {
	if stateOf(f.tickets[key].one("status")).Closed() && !q.Closed || len(q.Only) > 0 && !slices.Contains(q.Only, key) {
		return false
	}
	named := q.Text == key && !f.is("cannot find a hidden key")
	only := slices.Contains(q.Only, key) && !f.is("does not find a hidden ticket by its key alone")
	if typeOf(f.tickets[key].one("type")).Hidden && !q.Hidden && !named && !only && !f.is("lists what is hidden") {
		return false
	}
	if f.is("joins a search without parentheses") {
		if terms := strings.Split(q.Raw, " OR "); len(terms) > 1 && terms[len(terms)-1] == f.tickets[key].one("type") {
			return true
		}
	}
	if named && f.is("lets a key past the filters") {
		return true
	}
	if !f.narrows(key, q) {
		return false
	}
	if f.is("takes words for a query") && strings.Contains(q.Text, "label:") {
		return true
	}
	words := strings.Fields(strings.ToLower(q.Text))
	if named {
		words = nil
	}
	for _, text := range words {
		if !strings.Contains(strings.ToLower(f.tickets[key].one("title")+" "+f.tickets[key].one("text")), text) {
			return false
		}
	}
	for filter, wanted := range q.Where {
		if f.is("ignores a filter") && filter == "priority" || f.is("ignores a found filter") && filter == "sprint" {
			continue
		}
		values := f.of(key, filter)
		if f.is("takes me for everybody") && slices.Equal(wanted, []string{"acc-1"}) {
			continue
		}
		has := func(v string) bool {
			return v == "" && len(values) == 0 || slices.Contains(values, v) || v == "*" && f.is("takes a star for all")
		}
		every := slices.Contains(q.Every, filter) && !f.is("ignores every")
		if every && slices.ContainsFunc(wanted, func(v string) bool { return !has(v) }) || !every && !slices.ContainsFunc(wanted, has) {
			return false
		}
	}
	return true
}

// narrows says whether the ticket is among what Not, Between and Raw leave.
func (f *fake) narrows(key string, q tracker.Query) bool {
	for filter, out := range q.Not {
		values := f.of(key, filter)
		if len(values) == 0 && (slices.Contains(out, "") || f.is("drops those without a value")) {
			return false
		}
		if !f.is("leaves nothing out") && slices.ContainsFunc(out, func(v string) bool { return slices.Contains(values, v) }) {
			return false
		}
	}
	for filter, ends := range q.Between {
		if !f.within(strings.Join(f.of(key, filter), ","), filter, ends) {
			return false
		}
	}
	return q.Raw == "" || f.is("ignores a search of its own") || slices.Contains(strings.Split(q.Raw, " OR "), f.tickets[key].one("type"))
}

func (f *fake) within(value, filter string, ends tracker.Range) bool {
	if value == "" {
		return false
	}
	order := strings.Compare
	if filter == "points" && !f.is("compares numbers as words") {
		order = func(a, b string) int {
			x, _ := strconv.ParseFloat(a, 64)
			y, _ := strconv.ParseFloat(b, 64)
			return cmp.Compare(x, y)
		}
	}
	if f.is("leaves the ends out") && (value == ends.From || value == ends.To) {
		return false
	}
	return (ends.From == "" || order(value, ends.From) >= 0) && (ends.To == "" || order(value, ends.To) <= 0)
}

func (f *fake) FindFilters(_ context.Context, _, text string) (out []tracker.Filter, err error) {
	sprint := tracker.Filter{ID: "sprint", Name: "Iteration", Find: true}
	if strings.Contains(strings.ToLower(sprint.Name), strings.ToLower(text)) || text == sprint.ID && !f.is("does not find a filter by its id") {
		out = []tracker.Filter{sprint}
	}
	return out, nil
}

// in says whether the ticket or one below it is found.
func (f *fake) in(key string, q tracker.Query) bool {
	if f.matches(key, q) {
		return true
	}
	for child, r := range f.tickets {
		if r.one("parent") == key && f.in(child, q) {
			return true
		}
	}
	return false
}

// waiting is how many open tickets wait for this one.
func (f *fake) waiting(key string) (n int) {
	for other := range f.tickets {
		if slices.ContainsFunc(f.ticket(other).BlockedBy, func(r tracker.Ref) bool { return r.Key == key }) && !stateOf(f.tickets[other].one("status")).Closed() {
			n++
		}
	}
	return n
}

func (f *fake) spot(key string, q tracker.Query) tracker.Place {
	out := tracker.Place{Passed: !f.matches(key, q), Frees: f.waiting(key)}
	for child, r := range f.tickets {
		out.Holds = out.Holds || r.one("parent") == key && f.in(child, q) && !f.is("says that nothing holds")
	}
	if f.is("frees nothing") {
		out.Frees = 0
	}
	return out
}

// down turns the order of a text round.
func down(text string) string {
	b := []byte(text)
	for i := range b {
		b[i] = 255 - b[i]
	}
	return string(b)
}

// place is where a ticket stands in a sort, as a text that compares so.
func (f *fake) place(key, sort string) string {
	t := f.ticket(key)
	rank := "9"
	if f.is("puts none first") {
		rank = " "
	}
	if t.Priority != nil {
		rank = strconv.Itoa(t.Priority.Rank)
	}
	urgent := rank + t.Created
	var at string
	switch sort {
	case "", "urgent":
		at = urgent
	case "awaited":
		at = fmt.Sprintf("%04d", 9999-f.waiting(key)) + urgent
	case "changed":
		at = down(t.Updated)
	case "newest":
		at = down(t.Created)
	case "oldest":
		at = t.Created
	case "due":
		at = cmp.Or(f.tickets[key].one("due"), "9999")
	case "small":
		at = map[string]string{"S": "0", "M": "1", "L": "2", "": "3"}[f.tickets[key].one("effort")] + urgent
	}
	return at + fmt.Sprintf("|%06d", numbered(key))
}

func (f *fake) found(q tracker.Query) []string {
	var keys []string
	for key := range f.tickets {
		ok := f.matches(key, q)
		if q.Under != nil {
			ok = f.tickets[key].one("parent") == *q.Under && f.in(key, q)
		}
		if ok {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(a, b string) int { return strings.Compare(f.place(a, q.Sort), f.place(b, q.Sort)) })
	if q.Flip && !f.is("does not turn a sort round") {
		slices.Reverse(keys)
	}
	return keys
}

// unsafe says whether the search is more than words joined by "or".
func unsafe(raw string) bool {
	return slices.ContainsFunc(strings.Split(raw, " OR "), func(term string) bool { return strings.ContainsAny(term, " ()") })
}

func (f *fake) List(_ context.Context, _ string, q tracker.Query) (tracker.Listing, error) {
	now := time.Now()
	if unsafe(q.Raw) && !f.is("lets a search out") {
		return tracker.Listing{}, tracker.Fail(tracker.Invalid, "That is no condition alone.")
	}
	keys := f.found(q)
	if unsafe(q.Raw) {
		keys = []string{"X-1"}
	}
	out := tracker.Listing{Items: []tracker.Ticket{}, FetchedAt: &now}
	if f.cut {
		keys, out.Truncated = keys[:min(3, len(keys))], true
	}
	if total := len(keys); q.Raw == "" && !f.cut || f.is("counts a cut list") || f.is("counts a search of its own") && q.Raw != "" {
		out.Total = &total
	}
	from := 0
	switch {
	case q.After == "":
	case f.is("counts rows for a place"):
		from, _ = strconv.Atoi(q.After)
	default:
		turned := q.Flip && !f.is("does not turn a sort round")
		for from < len(keys) && (f.place(keys[from], q.Sort) == q.After || (f.place(keys[from], q.Sort) < q.After) != turned) {
			from++
		}
	}
	keys = keys[min(from, len(keys)):]
	if q.Limit > 0 && len(keys) > q.Limit && !f.is("ignores the limit") {
		last := q.Limit - 1
		if f.is("skips a row") {
			last++
		}
		out.Next = f.place(keys[last], q.Sort)
		if f.is("counts rows for a place") {
			out.Next = strconv.Itoa(from + q.Limit)
		}
		keys = keys[:q.Limit]
	}
	for _, key := range keys {
		out.Items = append(out.Items, f.ticket(key))
		if q.Under != nil || q.Where["step"] != nil {
			if out.Places == nil {
				out.Places = map[string]tracker.Place{}
			}
			out.Places[key] = f.spot(key, q)
		}
	}
	return out, nil
}

func (f *fake) Groups(_ context.Context, _ string, q tracker.Query, by string) ([]tracker.Group, error) {
	counts := map[string]int{}
	for _, key := range f.found(q) {
		values := f.of(key, by)
		if len(values) == 0 {
			values = []string{""}
		}
		for _, v := range values {
			counts[v]++
		}
	}
	var out []tracker.Group
	for _, v := range slices.Sorted(maps.Keys(counts)) {
		g := tracker.Group{Value: v, Name: word(by, v)}
		if v == "" {
			g.Name = "None"
		}
		if n := counts[v]; !f.cut {
			if f.is("miscounts") {
				n++
			}
			g.Count = &n
		}
		out = append(out, g)
	}
	return out, nil
}

func (f *fake) Find(_ context.Context, _, field, text string, at tracker.At) (out []tracker.Offer, err error) {
	if at.Move != "" && !slices.ContainsFunc(f.asks(record{}), func(a tracker.Field) bool { return a.ID == field && a.Find }) {
		return nil, tracker.Fail(tracker.Unsupported, "Nothing can be looked up there.")
	}
	offer := func(value, label string) {
		if strings.Contains(strings.ToLower(label), strings.ToLower(text)) {
			out = append(out, tracker.Offer{Value: value, Label: label})
		}
	}
	switch {
	case slices.Contains(relations, field):
		for key, r := range f.tickets {
			offer(key, r.one("title"))
		}
		for key, r := range f.outside {
			if f.is("offers what is outside") {
				offer(key, r.one("title"))
			}
		}
	case field == "people":
		for id, name := range users {
			offer(id, name)
		}
	default:
		for key := range f.tickets {
			for _, v := range f.of(key, field) {
				offer(v, word(field, v))
			}
		}
	}
	return out, nil
}

// asks are the fields that the move to Done takes, with what the ticket has there.
func (f *fake) asks(r record) []tracker.Field {
	ask := func(id, name string, kind tracker.Kind) tracker.Field {
		return tracker.Field{ID: id, Name: name, Kind: kind, Values: []string{}, Options: options[id], Seen: r.one(id)}
	}
	resolution, component := ask("resolution", "Resolution", tracker.Choice), ask("component", "Component", tracker.Choice)
	resolution.Required, component.Find = true, true
	return []tracker.Field{resolution, ask("versions", "Versions", tracker.List), ask("note", "Note", tracker.Line), ask("released", "Released", tracker.Date), component}
}

func (f *fake) Read(_ context.Context, _, key string) (tracker.Detail, error) {
	r := f.tickets[key]
	if r == nil {
		return tracker.Detail{}, tracker.Fail(tracker.NotFound, "There is no such ticket.")
	}
	d := tracker.Detail{
		Ticket: f.ticket(key), Text: r.one("text"), Members: []tracker.Ref{}, DependsOn: []tracker.Ref{}, Blocks: []tracker.Ref{}, ReplacedBy: []tracker.Ref{},
		Moves: []tracker.Status{}, Comments: []tracker.Comment{},
		Editable: []string{"title", "status", "priority", "labels", "people", "component", "versions", "reviewer", "due", "points", "parent", "depends_on"},
		Own:      []tracker.Field{{ID: "own:team", Name: "Team", Kind: tracker.Line, Values: []string{}, Change: true, Seen: r.one("own:team")}},
	}
	d.Extra["own:team"] = r["own:team"]
	// Only an epic holds members.
	if r.one("type") == "t-epic" && !f.is("lets no ticket change a field") {
		d.Editable = append(d.Editable, "members")
	}
	for _, other := range r["members"] {
		d.Members = append(d.Members, tracker.Ref{Key: other})
	}
	for other, o := range f.tickets {
		if o.one("parent") == key && typeOf(o.one("type")).Hidden {
			d.Members = append(d.Members, tracker.Ref{Key: other})
		}
	}
	// A relation is removed by an id of its own, which it gets with it.
	for _, other := range r["depends_on"] {
		d.DependsOn = append(d.DependsOn, tracker.Ref{Key: other, Entry: "link:" + other})
	}
	for i, status := range fakeStates {
		if statusIDs[i] == r.one("status") {
			continue
		}
		if status.Name == "Done" {
			status.Asks, status.Move = f.asks(r), "m-Done"
		}
		d.Moves = append(d.Moves, status)
	}
	return d, nil
}

// written answers what a write meets before it is made.
func (f *fake) written() error {
	switch why := f.refuse; {
	case why != "":
		f.refuse = ""
		message := "The source refused it."
		if f.is("puts the reason into its words") {
			message += " " + why
		}
		return &tracker.Error{Reason: tracker.Invalid, Message: message, Fields: map[string]string{"title": why}}
	case f.silence:
		f.silence = false
		f.writes++
		if f.is("sends twice") {
			f.writes++
		}
		return &tracker.Error{Reason: tracker.Timeout, Message: "No answer.", Unsure: true}
	}
	return nil
}

func (f *fake) here(key string) error {
	if f.tickets[key] == nil && !f.is("takes what is outside") {
		return tracker.Fail(tracker.Invalid, "This board has no ticket "+tracker.Clean(key, tracker.MaxWord)+".")
	}
	return nil
}

func (f *fake) Change(ctx context.Context, _ string, changes []tracker.Change, _ []string) ([]tracker.Outcome, error) {
	backs := map[string]*tracker.Change{}
	out := tracker.OneByOne(ctx, changes, func(_ context.Context, c tracker.Change) (*tracker.Conflict, error) {
		r := f.tickets[c.Key]
		if r == nil {
			return nil, tracker.Fail(tracker.NotFound, "There is no such ticket.")
		}
		if f.drop {
			f.drop = false
			now := r.one(c.Field)
			e := tracker.NotConfirmed(now)
			if f.is("says what is there in its words") {
				e.Message += " There now: " + now
			}
			return &tracker.Conflict{Field: c.Field, From: c.From, Now: now, To: c.To}, e
		}
		if f.is("logs a title") {
			log.Printf("changing %s", r.one("title"))
		}
		if err := f.written(); err != nil {
			return nil, err
		}
		if c.Move != "" {
			return f.move(r, c)
		}
		if c.Field == tracker.FieldMembers && f.is("drops members") {
			return nil, nil
		}
		conflict, back, err := f.set(r, c)
		backs[c.Key] = back
		return conflict, err
	})
	for i := range out {
		if out[i].Done {
			out[i].Back = backs[out[i].Key]
		}
	}
	return out, nil
}

func conflict(field, from, now, to string) *tracker.Conflict {
	return &tracker.Conflict{Field: field, From: from, Now: word(field, now), To: to, Seen: now}
}

// takes holds a move to what it asks for now.
func (f *fake) takes(r record, c tracker.Change) error {
	no := tracker.Fail(tracker.Invalid, "The move does not take that.")
	if c.Move != "m-Done" && !f.is("takes a made-up move") || c.To != "s3" || f.withdrawn && !f.is("trusts an old look") {
		return no
	}
	asks := f.asks(r)
	for id, given := range c.With {
		i := slices.IndexFunc(asks, func(a tracker.Field) bool { return a.ID == id })
		switch {
		case i < 0 && !f.is("takes a field that is not asked"):
			return no
		case i >= 0 && !f.is("takes any value") && !fit(asks[i], given.To):
			return no
		}
	}
	for _, ask := range asks {
		if ask.Required && len(c.With[ask.ID].To) == 0 && !f.is("forgets what is required") {
			return no
		}
	}
	return nil
}

func fit(field tracker.Field, values []string) bool {
	for _, v := range values {
		if field.Options != nil && !slices.ContainsFunc(field.Options, func(o tracker.Offer) bool { return o.Value == v }) {
			return false
		}
		if _, err := time.Parse(time.DateOnly, v); err != nil && field.Kind == tracker.Date {
			return false
		}
	}
	return field.Kind.Many() || len(values) <= 1
}

func (f *fake) move(r record, c tracker.Change) (*tracker.Conflict, error) {
	if r.one("status") == c.To && f.is("takes a move for done") {
		return nil, nil
	}
	if err := f.takes(r, c); err != nil {
		return nil, err
	}
	for id, given := range c.With {
		if r.one(id) != given.From && !f.is("does not compare the values") {
			return conflict(id, given.From, r.one(id), strings.Join(given.To, ",")), nil
		}
	}
	if now := r.one("status"); now != c.From {
		return conflict("status", c.From, now, c.To), nil
	}
	for id, given := range c.With {
		r[id] = given.To
	}
	if f.is("clears what was not touched") {
		delete(r, "note")
	}
	r["status"] = []string{c.To}
	f.writes++
	return nil, nil
}

func (f *fake) set(r record, c tracker.Change) (*tracker.Conflict, *tracker.Change, error) {
	back := &tracker.Change{Key: c.Key, Field: c.Field}
	if c.Add != "" || c.Remove != "" {
		if c.Add != "" && slices.Contains(relations, c.Field) {
			if err := f.here(c.Add); err != nil {
				return nil, nil, err
			}
		}
		link := ""
		if c.Field == tracker.FieldDepends {
			link = "link:"
		}
		if c.Add != "" {
			r[c.Field], back.Remove = append(slices.Clone(r[c.Field]), c.Add), link+c.Add
		} else {
			r[c.Field], back.Add = slices.DeleteFunc(slices.Clone(r[c.Field]), func(v string) bool { return link+v == c.Remove }), strings.TrimPrefix(c.Remove, link)
		}
		f.writes++
		return nil, back, nil
	}
	own := strings.HasPrefix(c.Field, tracker.OwnPrefix)
	if own && r[c.Field] == nil {
		return nil, nil, tracker.Fail(tracker.Unsupported, "This ticket has no such field.")
	}
	now := r.one(c.Field)
	if c.From != now && c.To != now && !(own && f.is("does not compare an own field")) {
		return conflict(c.Field, c.From, now, c.To), nil, nil
	}
	if c.To == now {
		return nil, nil, nil
	}
	if c.Field == "parent" && c.To != "" {
		if err := f.here(c.To); err != nil {
			return nil, nil, err
		}
	}
	if c.Field == "status" && !slices.Contains(statusIDs, c.To) {
		return nil, nil, tracker.Fail(tracker.Invalid, "It cannot go there.")
	}
	r[c.Field] = []string{c.To}
	if c.To == "" {
		delete(r, c.Field)
	}
	f.writes++
	back.From, back.To = c.To, now
	if f.is("goes back to another value") && c.Field == "title" {
		back.To += "!"
	}
	return nil, back, nil
}

func (f *fake) Form(_ context.Context, _, kind string) (tracker.Form, error) {
	boards, _ := f.Boards(context.Background())
	of := func(ids ...string) (form tracker.Form) {
		for _, id := range ids {
			field, _ := boards[0].Field(id)
			form.Fields = append(form.Fields, field)
		}
		return form
	}
	switch kind {
	case "t-bug", "t-task":
		if f.is("has a form without a title") {
			return of("type", "text"), nil
		}
		return of("title", "type", "text", "component", "parent", "depends_on"), nil
	case "t-incident":
		form := of("title", "type")
		form.Blocked = []string{"Time"}
		return form, nil
	case "t-trip":
		return tracker.Form{Problem: "Make it there."}, nil
	}
	return of("title", "type"), nil
}

func (f *fake) Create(_ context.Context, _ string, n tracker.New) (tracker.Made, error) {
	if err := f.written(); err != nil {
		return tracker.Made{}, err
	}
	for _, id := range relations {
		for _, key := range n.Fields[id] {
			if err := f.here(key); err != nil {
				return tracker.Made{}, err
			}
		}
	}
	made := tracker.Made{Lost: []string{}}
	r := record{"status": {"s1"}}
	maps.Copy(r, n.Fields)
	if f.lose {
		f.lose = false
		delete(r, "component")
		if !f.is("does not say what it lost") {
			made.Lost = []string{"component"}
		}
	}
	key := fmt.Sprintf("F-%d", 10+len(f.tickets))
	if f.away {
		f.away = false
		f.outside["X-2"], made.Unread = r, !f.is("gives no key and does not say unread")
		if f.is("shows the key of a ticket that moved away") {
			made.Ticket = tracker.Ticket{Key: "X-2"}
		}
		f.writes++
		return made, nil
	}
	f.tickets[key] = r
	f.writes++
	made.Ticket = f.ticket(key)
	return made, nil
}

func (f *fake) Comment(context.Context, string, string, string) error { return nil }

// fakeWorld is a World of the fake.
func fakeWorld(broken string) func(t *testing.T) World {
	return func(*testing.T) World {
		f := newFake(broken)
		large := &huge{broken: broken}
		return World{
			Source: f, Board: "F", Holder: "F-1", Keys: Keys{Plain: "F-2", Nasty: "F-3", Waiting: "F-4", Closed: "F-5", Epic: "F-1", Missing: "F-99"},
			Samples: map[string]Sample{
				"title": {To: "Mine", By: "Theirs"}, "status": {To: "s3", By: "s2"}, "priority": {To: "p2", By: "p1"}, "labels": {Add: "bug"}, "reviewer": {To: "acc-3", By: "acc-1"},
				"people": {Add: "acc-3"}, "component": {To: "c2", By: "c1"}, "versions": {Add: "v2"}, "due": {To: "2030-04-01", By: "2030-05-01"}, "points": {To: "5", By: "8"},
				"parent": {To: "F-3", By: "F-6"}, "depends_on": {Add: "F-3"}, "members": {Add: "F-6"},
			},
			New: map[string][]string{"type": {"t-bug"}, "component": {"c1"}},
			Set: func(_ *testing.T, key, field, value string) {
				f.tickets[key][field], f.tickets[key]["updated"] = []string{value}, []string{f.now()}
			},
			Has:    func(_ *testing.T, key, field string) string { return f.tickets[key].one(field) },
			Writes: func() int { return f.writes }, Silence: func() { f.silence = true }, Drop: func() { f.drop = true },
			Extras: Extras{
				Large: &Large{Source: large, Board: "F", Made: func() int { return large.made }, Asked: func() int { return large.asked }, Change: func() {}},
				Cut:   func(*testing.T) { f.cut = true },
				Mine:  []string{"F-2", "F-4"}, Filtered: map[string]string{"step": "ready", "sprint": "9", "note": "keep", "released": "2030-05-05", "parent": "F-1"}, Hidden: "F-8", Found: "sprint",
				Raw: &Raw{Text: "t-bug", Want: []string{"F-2", "F-6"}, Either: "t-bug OR t-task", Where: map[string][]string{"people": {"acc-1"}}, Widening: []string{"t-bug) OR (1", "ORDER BY key"}},
				Asking: &Asking{
					To: "Done", With: map[string][]string{"resolution": {"r1"}, "versions": {}}, Field: "resolution", Other: "r2", Untouched: "note",
					Lookup: "component", Withdraw: func(*testing.T) { f.withdrawn = true },
				},
				Own:   &OwnSample{Field: "own:team", To: "blue", By: "green"},
				Twins: &Twins{Key: "F-2", Field: "people", Exact: [2]string{"acc-1", "acc-2"}},
				Outside: &Outside{Key: "X-1", Title: "Elsewhere", Moved: func(*testing.T) string {
					if !f.is("reads what was moved away") {
						delete(f.tickets, "F-3")
					}
					return "F-3"
				}},
				Away:   func() { f.away = true },
				Lose:   &Lose{Field: "component", Do: func() { f.lose = true }},
				Refuse: func(why string) { f.refuse = why },
			},
		}
	}
}

// now is a time after all the others, and later each time.
func (f *fake) now() string {
	f.changes++
	return fmt.Sprintf("2030-03-%02d", f.changes)
}

// huge is a source with 100000 tickets, each made only when it is asked for.
type huge struct {
	tracker.Source
	broken      string
	made, asked int
}

func (h *huge) Boards(ctx context.Context) ([]tracker.Board, error) { return newFake("").Boards(ctx) }

func (h *huge) List(_ context.Context, _ string, q tracker.Query) (tracker.Listing, error) {
	h.asked++
	from, _ := strconv.Atoi(q.After)
	out := tracker.Listing{Next: strconv.Itoa(from + q.Limit)}
	for i := range q.Limit {
		h.made++
		out.Items = append(out.Items, tracker.Ticket{Key: "F-" + strconv.Itoa(from+i)})
	}
	if h.broken == "reads all of a large source" {
		h.made += 100_000
	}
	return out, nil
}

func (h *huge) Groups(context.Context, string, tracker.Query, string) ([]tracker.Group, error) {
	h.asked++
	return []tracker.Group{{Value: "todo", Name: "todo"}}, nil
}

// checker is a Checker with a login.
type checker struct {
	broken          string
	sent            []string
	writes          int
	refused, marked bool
}

func (c *checker) Destination(d tracker.Draft) (string, error) {
	return strings.Join(d.Values["site"], ""), nil
}

func (c *checker) Check(ctx context.Context, d tracker.Draft) (tracker.Checked, error) {
	if c.marked && !d.Again && c.broken != "sends a refused login again" {
		return tracker.Checked{Reason: tracker.Login, Message: "The login was refused before.", Kept: true}, nil
	}
	if _, err := d.Secret(ctx); err != nil {
		return tracker.Checked{}, err
	}
	to, _ := c.Destination(d)
	if c.broken == "sends the login elsewhere" {
		to = "other.example"
	}
	c.sent = append(c.sent, to)
	if c.broken == "writes in a check" {
		c.writes++
	}
	if c.refused {
		c.marked = true
		return tracker.Checked{Reason: tracker.Login, Message: "The login is refused."}, nil
	}
	return tracker.Checked{OK: true, Rights: []tracker.Rights{{Board: "F", Can: map[string]bool{"read": true}}}}, nil
}

func checkWorld(broken string) func(t *testing.T) CheckWorld {
	return func(*testing.T) CheckWorld {
		c := &checker{broken: broken}
		return CheckWorld{
			Checker: c, Draft: tracker.Draft{Values: map[string][]string{"site": {"tickets.example"}}}, Secret: "made-up-secret",
			Sent: func() []string { return c.sent }, Writes: func() int { return c.writes }, Refuse: func() { c.refused = true },
		}
	}
}
