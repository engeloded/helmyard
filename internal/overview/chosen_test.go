package overview

import (
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

func keys(t *testing.T, v *View, want map[string]string) {
	t.Helper()
	for id, key := range want {
		if got := v.GroupOf(id).Key; got != key {
			t.Errorf("%s is in %q, want %q", id, got, key)
		}
	}
}

func TestAChosenGroupWins(t *testing.T) {
	describe := func(key, _, _ string) (home tracker.Home) {
		if key == "AB-2" {
			home.Ticket.Title, home.Epic = "a story", tracker.Ref{Key: "AB-1", Title: "the epic"}
		}
		return home
	}
	rules := Rules{GroupBy: all, Pattern: everywhere, Ticket: describe}
	v := New([]store.Session{
		row("story", ticket("AB-2")),
		row("name", ticket("AB-2"), named("release")),
		row("other", ticket("AB-2"), named("CD-7")),
		row("epic", ticket("CD-7"), named("AB-1")),
		row("out", ticket("AB-2"), named(NoGroup)),
		row("top"), row("helper", parent("top")),
		row("left", parent("top"), named(NoGroup)),
		row("under", parent("left")),
	}, rules)
	keys(t, v, map[string]string{
		"story": "epic:AB-1", "name": "name:release", "other": "ticket:CD-7", "epic": "epic:AB-1",
		"out": "", "top": "parent_session:top", "helper": "parent_session:top", "left": "", "under": "",
	})
	if got := v.GroupOf("epic").Title; got != "the epic" {
		t.Errorf("title %q", got)
	}
	// group_by without tickets still keeps a chosen one.
	keys(t, view([]string{"parent_session"}, row("a", named("AB-1"))), map[string]string{"a": "ticket:AB-1"})
}

func TestJoiningASession(t *testing.T) {
	rows := []store.Session{
		row("lead", dead), row("helper", parent("lead")),
		row("joiner", ticket("AB-1"), named(Joined("lead"))),
		row("its", parent("joiner")),
		row("lost", ticket("AB-1"), named(Joined("nobody"))),
		row("solo"), row("with", named(Joined("solo"))),
	}
	keys(t, view(all, rows...), map[string]string{
		"lead": "parent_session:lead", "helper": "parent_session:lead", "joiner": "parent_session:lead",
		"its": "parent_session:lead", "lost": "ticket:AB-1", "solo": "parent_session:solo", "with": "parent_session:solo",
	})
	keys(t, view([]string{"ticket"}, rows...), map[string]string{"solo": "parent_session:solo", "with": "parent_session:solo", "helper": ""})
	// The lead moves: who joined it goes along.
	rows[0] = row("lead", named("release"))
	keys(t, view(all, rows...), map[string]string{"joiner": "name:release", "helper": "name:release"})
}

func TestJoiningInACircleEnds(t *testing.T) {
	// A parent that joined the group of its own helper.
	v := view(all, row("p", named(Joined("child"))), row("child", parent("p")))
	if a, b := v.GroupOf("p").Key, v.GroupOf("child").Key; a == "" || a != b {
		t.Errorf("%q and %q", a, b)
	}
}

// A lead cannot join a group in which only its own helpers are: they follow it there, so that would be a circle.
func TestALeadCannotJoinItsOwnHelpers(t *testing.T) {
	// Where the lead works the key is no ticket's, so the only way into the group is to join somebody in it.
	rules := Rules{GroupBy: all, Pattern: func(folder string) *regexp.Regexp {
		if folder == "/w/lead" {
			return nil
		}
		return pattern
	}}
	rows := []store.Session{row("lead"), row("helper", parent("lead"), label("AB-1")), row("further", parent("helper"), label("AB-1"))}
	if got, ok := New(rows, rules).Join("lead", "/w/lead", "ticket:AB-1"); ok {
		t.Errorf("joined %q", got)
	}
	// Somebody who is there by themselves can be joined, although younger than the helpers.
	rows = append(rows, row("somebody-else", label("AB-1")))
	if got, ok := New(rows, rules).Join("lead", "/w/lead", "ticket:AB-1"); !ok || got != Joined("somebody-else") {
		t.Errorf("joined %q %v", got, ok)
	}
}

// The same key is another ticket in another project, and a word where there are none.
func TestJoiningTheGroupOfATicket(t *testing.T) {
	rules := Rules{GroupBy: all, Pattern: func(folder string) *regexp.Regexp {
		if folder == "/w/none" {
			return nil
		}
		return pattern
	}, Ticket: func(key, folder, _ string) (home tracker.Home) {
		home.Space = filepath.Base(folder)
		if key == "AB-2" {
			home.Epic.Key = "AB-1"
		}
		return home
	}}
	in := func(folder string) func(*store.Session) { return func(s *store.Session) { s.Cwd = "/w/" + folder } }
	rows := []store.Session{
		row("a", ticket("AB-3"), in("shop")), row("b", parent("a"), in("office")),
		row("story", ticket("AB-2"), in("shop")),
	}
	v := New(rows, rules)
	for _, c := range []struct{ folder, key, want string }{
		{"shop", "ticket:shop/AB-3", "AB-3"},
		{"shop", "epic:shop/AB-1", "AB-1"},
		{"office", "ticket:shop/AB-3", Joined("a")},
		{"none", "epic:shop/AB-1", Joined("story")},
		{"shop", "ticket:shop/AB-9", "AB-9"}, // nobody is in it yet
		{"office", "ticket:shop/AB-9", ""},
		{"shop", "ticket:AB-3", ""}, // as an older version named it
		{"shop", "ticket:shop/nonsense", ""},
	} {
		got, ok := v.Join("", "/w/"+c.folder, c.key)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s from %s: %q %v, want %q", c.key, c.folder, got, ok, c.want)
			continue
		}
		if !ok {
			continue
		}
		with := New(append(slices.Clone(rows), row("new", named(got), in(c.folder))), rules)
		if key := with.GroupOf("new").Key; key != c.key {
			t.Errorf("%s from %s: it is in %q", c.key, c.folder, key)
		}
	}
}
