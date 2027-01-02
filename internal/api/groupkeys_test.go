package api

import (
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

// A command can still name the group of a ticket as before each project had its own tickets.
func TestAGroupIsAlsoNamedAsBeforeProjects(t *testing.T) {
	r := newRigOf(t, everywhere, twoShops{})
	r.add("n", func(s *store.Session) { s.TicketKey, s.Cwd = "AB-1", "/north" })
	status, raw := r.call("PATCH", "/api/progress", `{"group":"ticket:AB-1","title":"x"}`)
	if status != 200 || !strings.Contains(raw, `"group_key":"ticket:AB/north/AB-1"`) {
		t.Fatal(status, raw)
	}
	if _, raw := r.call("GET", "/api/progress?group=ticket:AB-1", ""); !strings.Contains(raw, `"title":"x"`) {
		t.Error(raw)
	}
	if status, raw := r.call("DELETE", "/api/progress?group=ticket:AB-1", ""); status != 200 {
		t.Error(status, raw)
	}
	q, err := r.server.eventQuery(map[string][]string{"group": {"ticket:AB-1"}})
	r.check(err)
	if _, _, err = r.server.readEvents(t.Context(), q); err != nil {
		t.Error(err)
	}
	// Two groups can be meant: none is guessed.
	r.add("s", func(s *store.Session) { s.TicketKey, s.Cwd = "AB-1", "/south" })
	for _, call := range [][2]string{
		{"GET", "/api/progress?group=ticket:AB-1"}, {"DELETE", "/api/progress?group=ticket:AB-1"}, {"GET", "/api/events?group=ticket:AB-1"},
	} {
		if status, raw := r.call(call[0], call[1], ""); status != 400 || !strings.Contains(raw, "ticket:AB/north/AB-1 or ticket:AB/south/AB-1") {
			t.Error(call, status, raw)
		}
	}
}
