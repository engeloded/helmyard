package builtin

import (
	"reflect"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

func TestPartsAndRelated(t *testing.T) {
	s := &snapshot{
		Tickets: []wireTicket{{ID: "AB-1", Type: "Epic", Status: "Todo"}, {ID: "AB-2", Title: "Two", Status: "Done"}, {ID: "AB-3", Status: "Todo"}, {ID: "AB-4", Type: "Epic", Status: "Todo"}},
		Members: map[string][]string{"AB-1": {"AB-2", "AB-3"}},
	}
	s.index()
	for key, want := range map[string]*tracker.Parts{"AB-1": {Total: 2, Closed: 1}, "AB-3": nil, "AB-4": {}} {
		if got := s.ticket(s.byKey[key]).Parts; !reflect.DeepEqual(got, want) {
			t.Errorf("%s holds %+v", key, got)
		}
	}
	got := s.related(project{Prefix: "AB"}, "AB-2 (the same), AB-9,, a talk")
	want := []tracker.Ref{{Key: "AB-2", Title: "Two", Status: "Done", State: tracker.Done, Entry: "AB-2 (the same)"}, {Key: "AB-9"}, {Entry: "a talk"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if got := s.related(project{Prefix: "AB"}, "None"); got != nil {
		t.Errorf("%+v", got)
	}
}
