package overview

import (
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestEpicGroups(t *testing.T) {
	describe := func(key string) (string, string, string) {
		switch key {
		case "AB-1":
			return "the epic", "AB-1", "the epic"
		case "AB-2":
			return "a story", "AB-1", "the epic"
		case "AB-3":
			return "alone", "", ""
		case "AB-4":
			return "", "AB-9", ""
		}
		return "", "", ""
	}
	v := New([]store.Session{
		row("a", ticket("AB-2")), row("b", ticket("AB-3")), row("c", ticket("AB-5")), row("d", parent("a")),
		row("e", ticket("AB-1")), row("f", ticket("AB-4")),
	}, Rules{GroupBy: all, Pattern: pattern, Site: "https://tracker.example", Ticket: describe})
	epic := Group{Key: "epic:AB-1", Kind: KindEpic, Title: "the epic", TicketKey: "AB-1", URL: "https://tracker.example/browse/AB-1"}
	for id, want := range map[string]Group{
		"a": epic, "d": epic, "e": epic,
		"b": {Key: "ticket:AB-3", Kind: KindTicket, Title: "alone", TicketKey: "AB-3", URL: "https://tracker.example/browse/AB-3"},
		"c": {Key: "ticket:AB-5", Kind: KindTicket, Title: "AB-5", TicketKey: "AB-5", URL: "https://tracker.example/browse/AB-5"},
		"f": {Key: "epic:AB-9", Kind: KindEpic, Title: "AB-9", TicketKey: "AB-9", URL: "https://tracker.example/browse/AB-9"},
	} {
		got := v.GroupOf(id)
		if got.Key != want.Key || got.Kind != want.Kind || got.Title != want.Title || got.TicketKey != want.TicketKey || got.URL != want.URL {
			t.Errorf("%s: %+v", id, got)
		}
	}
}
