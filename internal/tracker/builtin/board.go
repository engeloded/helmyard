package builtin

import (
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// project is one of the engine's, as "project list" tells.
type project struct {
	Name    string  `json:"name"`
	Root    string  `json:"root"`
	Board   string  `json:"board"`
	Error   *string `json:"error"`
	Backend string  `json:"backend"`
	Prefix  string  `json:"prefix"`
}

func (p project) has(key string) bool {
	number, ok := strings.CutPrefix(key, p.Prefix+"-")
	return ok && p.Prefix != "" && number != "" && strings.Trim(number, "0123456789") == ""
}

type wireTicket struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Type           string   `json:"type"`
	Priority       string   `json:"priority"`
	Status         string   `json:"status"`
	Component      string   `json:"component"`
	Created        string   `json:"created"`
	Updated        string   `json:"updated"`
	Effort         string   `json:"effort"`
	Classification string   `json:"classification"`
	Labels         []string `json:"labels"`
	DependsOn      []string `json:"depends_on"`
	Models         []string `json:"allowed_models"`
	Related        string   `json:"related"`
	ReplacedBy     []string `json:"replaced_by"`
}

type edge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Entry string `json:"entry"`
}

// snapshot is a whole board, without its texts.
type snapshot struct {
	Tickets   []wireTicket `json:"tickets"`
	BlockedBy map[string][]struct {
		ID string `json:"id"`
	} `json:"blocked_by"`
	Members map[string][]string `json:"chunk_members"`
	Edges   []edge              `json:"edges"`

	byKey  map[string]*wireTicket
	parent map[string]string
}

func (s *snapshot) index() {
	s.byKey, s.parent = map[string]*wireTicket{}, map[string]string{}
	for i := range s.Tickets {
		s.byKey[s.Tickets[i].ID] = &s.Tickets[i]
	}
	// A ticket can be in several epics: the first that is still open holds it, else the first.
	for i := range s.Tickets {
		epic := &s.Tickets[i]
		for _, key := range s.Members[epic.ID] {
			held := s.byKey[s.parent[key]]
			if held == nil || stateOf(held.Status).Closed() && !stateOf(epic.Status).Closed() {
				s.parent[key] = epic.ID
			}
		}
	}
}

var statuses = []tracker.Status{
	{Name: "In Progress", State: tracker.Doing}, {Name: "Todo", State: tracker.Todo}, {Name: "Future", State: tracker.Later},
	{Name: "Done", State: tracker.Done}, {Name: "Rejected", State: tracker.Dropped},
}

func stateOf(status string) tracker.State {
	for _, s := range statuses {
		if s.Name == status {
			return s.State
		}
	}
	return tracker.Todo
}

var priorities = []string{"P0", "P1", "P2", "P3"}

// The ids of the fields that only this source has.
const (
	fieldComponent      = "component"
	fieldEffort         = "effort"
	fieldClassification = "classification"
	fieldModels         = "allowed_models"
	fieldRelated        = "related"
)

func (s *snapshot) ticket(w *wireTicket) tracker.Ticket {
	t := tracker.Ticket{
		Key: w.ID, Title: tracker.Clean(w.Title, tracker.MaxTitle), Type: w.Type, IsEpic: w.Type == "Epic", Status: w.Status, State: stateOf(w.Status),
		Priority: &tracker.Priority{Name: w.Priority, Rank: max(slices.Index(priorities, w.Priority), 0)}, CanGo: []string{},
		People: []string{}, Parent: s.parent[w.ID], BlockedBy: []tracker.Ref{}, Created: w.Created, Updated: w.Updated,
		Extra: map[string][]string{fieldEffort: {w.Effort}, fieldClassification: {w.Classification}},
	}
	noteSeen(&t, tracker.FieldTitle, w.Title, t.Title)
	if component := tracker.Clean(w.Component, tracker.MaxTitle); component != "" {
		t.Extra[fieldComponent] = []string{component}
		noteSeen(&t, fieldComponent, w.Component, component)
	}
	t.Labelled(w.Labels)
	if models, names, more := tracker.Entries(w.Models); len(models) > 0 {
		t.Extra[fieldModels] = models
		if names != nil {
			if t.Names == nil {
				t.Names = map[string]map[string]string{}
			}
			t.Names[fieldModels] = names
		}
		if more {
			t.More = append(t.More, fieldModels)
		}
	}
	for _, step := range moves(w.Status) {
		t.CanGo = append(t.CanGo, step.Name)
	}
	if members := s.Members[w.ID]; t.IsEpic || len(members) > 0 {
		t.Parts = &tracker.Parts{Total: len(members)}
		for _, key := range members {
			if member := s.byKey[key]; member != nil && stateOf(member.Status).Closed() {
				t.Parts.Closed++
			}
		}
	}
	if !t.State.Closed() {
		for _, blocker := range s.BlockedBy[w.ID] {
			t.BlockedBy = append(t.BlockedBy, s.ref(blocker.ID))
		}
	}
	return t
}

func noteSeen(t *tracker.Ticket, field, exact, shown string) {
	seen := tracker.Seen(exact, shown)
	if seen == shown {
		return
	}
	if t.Seen == nil {
		t.Seen = map[string]string{}
	}
	t.Seen[field] = seen
}

func (s *snapshot) ref(key string) tracker.Ref {
	w := s.byKey[key]
	if w == nil {
		return tracker.Ref{Key: tracker.Clean(key, tracker.MaxWord)}
	}
	return tracker.Ref{Key: key, Title: tracker.Clean(w.Title, tracker.MaxTitle), Status: w.Status, State: stateOf(w.Status)}
}

// noneRelated is what the engine writes where nobody named anything.
const noneRelated = "None"

// related are the tickets that the field names, each with what stands beside its key.
func (s *snapshot) related(p project, text string) []tracker.Ref {
	var out []tracker.Ref
	for entry := range strings.SplitSeq(text, ",") {
		if entry = tracker.Clean(entry, tracker.MaxTitle); entry == "" || entry == noneRelated {
			continue
		}
		key, note, _ := strings.Cut(entry, " ")
		if !p.has(key) {
			out = append(out, tracker.Ref{Entry: entry})
			continue
		}
		ref := s.ref(key)
		if note != "" {
			ref.Entry = entry
		}
		out = append(out, ref)
	}
	return out
}

// values are what the board's tickets have for a field, for the offers of a form.
func (s *snapshot) values(of func(*wireTicket) []string) []string {
	out := []string{}
	if s == nil {
		return out
	}
	seen := map[string]bool{}
	for i := range s.Tickets {
		for _, value := range of(&s.Tickets[i]) {
			if value != "" && !seen[value] && tracker.Clean(value, tracker.MaxWord) == value {
				seen[value] = true
				out = append(out, value)
			}
		}
	}
	slices.Sort(out)
	return out
}

func (s *snapshot) field(id string) (tracker.Field, bool) {
	return tracker.Board{Fields: s.fields()}.Field(id)
}

func (s *snapshot) fields() []tracker.Field {
	choice := func(id, name string, values []string, fallback string) tracker.Field {
		return tracker.Field{ID: id, Name: name, Kind: tracker.Choice, Values: values, Change: true, Bulk: true, New: true, Required: true, Default: fallback}
	}
	var names []string
	for _, status := range statuses {
		names = append(names, status.Name)
	}
	status := choice(tracker.FieldStatus, "Status", names, "")
	status.New = false
	return []tracker.Field{
		{ID: tracker.FieldTitle, Name: "Title", Kind: tracker.Line, Values: []string{}, Change: true, New: true, Required: true},
		choice(tracker.FieldType, "Type", []string{"Task", "Bug", "Feature", "Epic"}, "Task"),
		status,
		choice(tracker.FieldPriority, "Priority", priorities, "P2"),
		{ID: fieldComponent, Name: "Component", Kind: tracker.Line, Values: s.values(func(w *wireTicket) []string { return []string{w.Component} }), Change: true, Bulk: true, New: true, Required: true},
		choice(fieldEffort, "Effort", []string{"S", "M", "L"}, "M"),
		choice(fieldClassification, "Classification", []string{"other", "tech_debt", "future_enhancement", "stability", "feature_fullness", "new_feature"}, "other"),
		{ID: tracker.FieldLabels, Name: "Labels", Kind: tracker.List, Values: s.values(func(w *wireTicket) []string { return w.Labels }), Change: true, Bulk: true, New: true},
		{ID: fieldModels, Name: "Models", Kind: tracker.List, Values: s.values(func(w *wireTicket) []string { return w.Models }), Change: true, Bulk: true, New: true},
		{ID: tracker.FieldDepends, Name: "Depends on", Kind: tracker.Tickets, Values: []string{}, Change: true, New: true},
		{ID: fieldRelated, Name: "Related", Kind: tracker.Line, Values: []string{}, Change: true, New: true},
		{ID: tracker.FieldText, Name: "Description", Kind: tracker.Text, Values: []string{}, Change: true, New: true},
	}
}

// stamp changes when a file of the board does. It looks at names, sizes and times only.
func (p project) stamp() string {
	sum := fnv.New64a()
	note := func(path string, info fs.FileInfo) {
		fmt.Fprintf(sum, "%s\x00%d\x00%d\n", path, info.Size(), info.ModTime().UnixNano())
	}
	if p.Backend == "sqlite" {
		for _, path := range []string{p.Board, p.Board + "-wal"} {
			if info, err := os.Stat(path); err == nil {
				note(path, info)
			}
		}
		return fmt.Sprintf("%x", sum.Sum64())
	}
	for _, folder := range []string{"", "todo", "in-progress", "future", "archived", "chunks"} {
		stampFolder(filepath.Join(p.Board, folder), note)
	}
	return fmt.Sprintf("%x", sum.Sum64())
}

func stampFolder(folder string, note func(string, fs.FileInfo)) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, entry := range entries {
		// A settings file can be a link, and then its target is what changes.
		path := filepath.Join(folder, entry.Name())
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			note(path, info)
		}
	}
}
