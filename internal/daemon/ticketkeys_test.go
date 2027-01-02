package daemon

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// anyTicket is a source that knows a board for every key.
type anyTicket struct{ tracker.Source }

func (anyTicket) Home(_, _, _ string) (tracker.Home, bool) { return tracker.Home{Board: "mine"}, true }

// A cache asks for the keys every second. Looking at all sessions each time costs far too much.
func TestKeysOfSessionsAreLookedForOnlyAfterAChange(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	folder := t.TempDir()
	add := func(id, key string) {
		t.Helper()
		in := store.Session{ID: id, Agent: "a", Harness: store.HarnessClaude, PermissionMode: store.PermissionAsk, Cwd: folder, TmuxSession: "t-" + id, TicketKey: key}
		if _, err := s.CreateLaunch(in, store.Run{ID: id + "-run", SessionID: id, Kind: store.RunLaunch, Argv: []string{"a"}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	projects := tracker.NewProjects([]tracker.Project{{Name: "shop", Folder: folder, Source: anyTicket{}, Pattern: regexp.MustCompile(`[A-Z]+-\d+`)}})
	looks := 0
	keys := (&Daemon{store: s}).sessionKeys(func() *tracker.Projects { looks++; return projects }, "shop")
	want := func(looked int, want ...string) {
		t.Helper()
		got, err := keys()
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) || looks != looked {
			t.Errorf("%v %v after %d looks, want %v after %d", got, err, looks, want, looked)
		}
	}
	add("one", "AB-1")
	want(1, "AB-1")
	want(1, "AB-1")
	add("two", "AB-2")
	want(2, "AB-1", "AB-2")
	want(2, "AB-1", "AB-2")
}

// Before each project had its own tickets, the group of a ticket was "ticket:AB-1". What was reported of such a group
// follows it, unless the ticket can be of two projects.
func TestReportsOfATicketsGroupMoveToItsNewKey(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	report := func(group, title string) {
		t.Helper()
		_, err := s.UpdateProgress(store.ProgressOf{GroupKey: group}, func(p store.ProgressReport) (store.ProgressReport, error) {
			p.Title = title
			return p, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	report("ticket:AB-1", "moves")
	report("epic:AB-2", "older")
	report("epic:shop/AB-2", "newer")
	report("ticket:shop/AB-3", "older")
	report("ticket:AB-3", "newer")
	report("ticket:XY-1", "of two")
	report("ticket:none", "a word")
	report("ticket:CD-9", "of a project without tickets")
	of := func(name, pattern string) tracker.Project {
		return tracker.Project{Name: name, Folder: t.TempDir(), Source: anyTicket{}, Pattern: regexp.MustCompile(pattern)}
	}
	d := &Daemon{store: s}
	c := &config.Config{Projects: map[string]config.Project{"shop": {Folder: t.TempDir(), Tasks: config.Tasks{Mode: config.TasksJira}}, "CD": {Folder: t.TempDir()}}}
	if err := d.renameGroups(tracker.NewProjects([]tracker.Project{of("shop", `(AB|CD|XY)-\d+`), of("other", `XY-\d+`)}), c); err != nil {
		t.Fatal(err)
	}
	all, err := s.ListProgress()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range all {
		got[p.GroupKey] = p.Title
	}
	want := map[string]string{"ticket:shop/AB-1": "moves", "epic:shop/AB-2": "newer", "ticket:shop/AB-3": "newer", "ticket:XY-1": "of two", "ticket:none": "a word", "ticket:CD-9": "of a project without tickets"}
	if !maps.Equal(got, want) {
		t.Errorf("%v", got)
	}
}
