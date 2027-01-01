package overview

import (
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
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
	describe := func(key string) (string, string, string) {
		if key == "AB-2" {
			return "a story", "AB-1", "the epic"
		}
		return "", "", ""
	}
	rules := Rules{GroupBy: all, Pattern: pattern, Ticket: describe}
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
