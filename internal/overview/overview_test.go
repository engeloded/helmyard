package overview

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

var pattern = regexp.MustCompile(`[A-Z][A-Z0-9]+-[0-9]+`)

func row(id string, change ...func(*store.Session)) store.Session {
	s := store.Session{ID: id, Cwd: "/w/" + id, State: store.StateRunning, CreatedAt: time.Unix(int64(len(id)), 0)}
	for _, c := range change {
		c(&s)
	}
	return s
}

func parent(id string) func(*store.Session) {
	return func(s *store.Session) { s.ParentSessionID = id }
}
func label(l string) func(*store.Session) { return func(s *store.Session) { s.Label = l } }
func named(g string) func(*store.Session) { return func(s *store.Session) { s.GroupName = g } }
func ticket(k string) func(*store.Session) {
	return func(s *store.Session) { s.TicketKey = k }
}
func dead(s *store.Session) { s.State = store.StateDead }

func view(by []string, rows ...store.Session) *View {
	return New(rows, Rules{GroupBy: by, Pattern: pattern, Site: "https://tracker.example/"})
}

var all = []string{"epic", "ticket", "parent_session"}

func TestTicketOfASession(t *testing.T) {
	v := view(all)
	for name, c := range map[string]struct {
		row  store.Session
		want string
	}{
		"started for it":       {row("a", ticket("AB-1"), named("CD-2"), label("EF-3")), "AB-1"},
		"its group is a key":   {row("a", named("CD-2"), label("EF-3")), "CD-2"},
		"its group only holds": {row("a", named("about CD-2"), label("fix EF-3, then GH-4")), "EF-3"},
		"a letter beside":      {row("a", label("xAB-1 AB-2y ÄAB-3 (AB-4)")), "AB-4"},
		"none":                 {row("a", label("tidy up")), ""},
	} {
		if got := v.Ticket(c.row); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestGroups(t *testing.T) {
	rows := []store.Session{
		row("top"),
		row("helper", parent("top")),
		row("deep", parent("helper")),
		row("own", parent("top"), ticket("AB-1")),
		row("named", parent("top"), named("release")),
		row("alone"),
		row("keyed", label("AB-1 review")),
		row("under", parent("keyed")),
		row("gone", dead),
		row("orphan", parent("gone")),
		row("deleted", parent("nobody")),
	}
	for _, c := range []struct {
		by   []string
		want map[string]string
	}{
		{all, map[string]string{
			"top": "parent_session:top", "helper": "parent_session:top", "deep": "parent_session:top",
			"own": "ticket:AB-1", "named": "name:release", "alone": "", "keyed": "ticket:AB-1",
			"under": "ticket:AB-1", "gone": "parent_session:gone", "orphan": "parent_session:gone", "deleted": "",
		}},
		{[]string{"ticket"}, map[string]string{"top": "", "own": "ticket:AB-1", "named": "name:release", "under": ""}},
		{[]string{"parent_session"}, map[string]string{"own": "parent_session:top", "named": "name:release", "alone": ""}},
		{[]string{"epic"}, map[string]string{"alone": "", "named": "name:release"}},
	} {
		v := view(c.by, rows...)
		for id, want := range c.want {
			if got := v.GroupOf(id).Key; got != want {
				t.Errorf("%v: %s is in %q, want %q", c.by, id, got, want)
			}
		}
	}
}

func TestHelperOfAndCircles(t *testing.T) {
	v := view(all,
		row("top"), row("mid", parent("top"), dead), row("low", parent("mid")),
		row("x", parent("yy")), row("yy", parent("x")), row("zzz", parent("x")),
		row("gone", dead), row("orphan", parent("gone")),
	)
	for id, want := range map[string]string{"top": "", "mid": "top", "low": "top", "orphan": "", "x": "", "yy": "", "zzz": ""} {
		if under, got := v.Above(id, nil); got != want || under != want {
			t.Errorf("%s helps %q under %q, want %q", id, got, under, want)
		}
	}
	// The oldest of the circle stands alone, and the others are with it.
	for _, id := range []string{"x", "yy", "zzz"} {
		if got := v.GroupOf(id).Key; got != "parent_session:x" {
			t.Errorf("%s is in %q", id, got)
		}
	}
}

func TestAboveSkipsWhatIsNotLive(t *testing.T) {
	v := view(all, row("top"), row("ended", parent("top"), dead), row("mid", parent("ended")), row("quit", parent("mid")), row("low", parent("quit")))
	for id, want := range map[string][2]string{
		"top": {"", ""}, "mid": {"top", "top"}, "quit": {"mid", "top"}, "low": {"mid", "top"},
	} {
		if under, helps := v.Above(id, map[string]bool{"quit": true}); under != want[0] || helps != want[1] {
			t.Errorf("%s is under %q and helps %q, want %q", id, under, helps, want)
		}
	}
}

func TestGroupsCountAndOrder(t *testing.T) {
	v := view(all, row("a", ticket("AB-1")), row("b", ticket("AB-1"), dead), row("c"), row("d"))
	early, late := time.Unix(10, 0), time.Unix(20, 0)
	got := v.Groups([]Member{{ID: "d"}, {ID: "c", LastActivity: late}, {ID: "a", Waits: 2, LastActivity: early}, {ID: "b"}})
	keys := []string{}
	for _, g := range got {
		keys = append(keys, g.Key)
	}
	if !slices.Equal(keys, []string{"ticket:AB-1"}) {
		t.Fatalf("order: %v", keys)
	}
	g := got[0]
	if g.Live != 1 || g.NeedsYou != 2 || !slices.Equal(g.Sessions, []string{"a", "b"}) || !g.LastActivity.Equal(early) ||
		g.URL != "https://tracker.example/browse/AB-1" || g.Kind != KindTicket {
		t.Errorf("%+v", g)
	}
}
