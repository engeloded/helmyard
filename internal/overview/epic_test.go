package overview

import (
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

func TestEpicGroups(t *testing.T) {
	const site = "https://tracker.example/browse/"
	describe := func(key, _, _ string) tracker.Home {
		home := tracker.Home{Board: "mine", Ticket: tracker.Ticket{URL: site + key}}
		epic := tracker.Ref{Key: "AB-1", Title: "the epic", URL: site + "AB-1"}
		switch key {
		case "AB-1":
			home.Ticket.Title, home.Epic = "the epic", epic
		case "AB-2":
			home.Ticket.Title, home.Epic = "a story", epic
		case "AB-3":
			home.Ticket.Title = "alone"
		case "AB-4":
			home.Epic = tracker.Ref{Key: "AB-9", URL: site + "AB-9"}
		}
		return home
	}
	v := New([]store.Session{
		row("a", ticket("AB-2")), row("b", ticket("AB-3")), row("c", ticket("AB-5")), row("d", parent("a")),
		row("e", ticket("AB-1")), row("f", ticket("AB-4")),
	}, Rules{GroupBy: all, Pattern: everywhere, Ticket: describe})
	epic := Group{Key: "epic:AB-1", Kind: KindEpic, Title: "the epic", TicketKey: "AB-1", URL: "https://tracker.example/browse/AB-1"}
	for id, want := range map[string]Group{
		"a": epic, "d": epic, "e": epic,
		"b": {Key: "ticket:AB-3", Kind: KindTicket, Title: "alone", TicketKey: "AB-3", URL: "https://tracker.example/browse/AB-3"},
		"c": {Key: "ticket:AB-5", Kind: KindTicket, Title: "AB-5", TicketKey: "AB-5", URL: "https://tracker.example/browse/AB-5"},
		"f": {Key: "epic:AB-9", Kind: KindEpic, Title: "AB-9", TicketKey: "AB-9", URL: "https://tracker.example/browse/AB-9"},
	} {
		got := v.GroupOf(id)
		if got.Key != want.Key || got.Kind != want.Kind || got.Title != want.Title || got.TicketKey != want.TicketKey || got.URL != want.URL || got.Board != "mine" {
			t.Errorf("%s: %+v", id, got)
		}
	}
}

// Two projects can have the same keys: what their sessions are about stays apart.
func TestTheSameKeyInTwoSpaces(t *testing.T) {
	describe := func(key, folder, _ string) tracker.Home {
		if folder == "/w/c" {
			return tracker.Home{} // of no project
		}
		space := map[string]string{"/w/a": "shop", "/w/b": "office"}[folder]
		return tracker.Home{Space: space, Board: space, Epic: tracker.Ref{Key: map[bool]string{true: "AB-1"}[key == "AB-2"]}}
	}
	v := New([]store.Session{row("a", ticket("AB-2")), row("b", ticket("AB-2")), row("c", ticket("AB-2")), row("d", parent("a"))},
		Rules{GroupBy: all, Pattern: everywhere, Ticket: describe})
	for id, want := range map[string]string{"a": "epic:shop/AB-1", "b": "epic:office/AB-1", "c": "ticket:AB-2", "d": "epic:shop/AB-1"} {
		if got := v.GroupOf(id); got.Key != want {
			t.Errorf("%s: %+v", id, got)
		}
	}
}
