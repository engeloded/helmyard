package daemon

import (
	"path/filepath"
	"regexp"
	"slices"
	"testing"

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
