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

// One Jira block under AB, as whoever moves the older single one there writes it: the tickets of CD are listed there too,
// and their code is not in AB's folder.
func TestATicketOfAnotherProjectIsNotOpenedHere(t *testing.T) {
	r := newRigWith(t, func(c string) string {
		return strings.Replace(c, "projects:\n", "projects:\n  CD: {folder: /cd}\n  EF: {}\n", 1)
	})
	r.load()
	prompt := func(key string) string {
		_, raw := r.call("POST", "/api/actions/all/prompt", `{"ticket_project":"AB","ticket_key":"`+key+`"}`)
		return raw
	}
	if raw := prompt("CD-5"); !strings.Contains(raw, `"cwd":""`) {
		t.Error(raw)
	}
	for _, key := range []string{"AB-5", "XY-5"} { // its own, and one whose letters name no project
		if raw := prompt(key); !strings.Contains(raw, `"cwd":"`+r.dir+`"`) {
			t.Error(raw)
		}
	}
	// Not even in the folder of the session that asks.
	r.add("a", func(s *store.Session) { s.Cwd = r.dir })
	for _, parent := range []string{"", `"parent_id":"a",`} {
		status, raw := r.call("POST", "/api/sessions", `{`+parent+`"ticket_project":"AB","ticket_key":"CD-5","prompt":"x"}`)
		if status != 400 || !strings.Contains(raw, "boards: [CD]") || strings.Contains(raw, "name the folder") {
			t.Error(status, raw)
		}
	}
	if status, raw := r.call("POST", "/api/sessions", `{"ticket_project":"AB","ticket_key":"CD-5","prompt":"x","cwd":"`+r.dir+`"}`); status != 201 {
		t.Error("a folder that is named holds:", status, raw)
	}
}
