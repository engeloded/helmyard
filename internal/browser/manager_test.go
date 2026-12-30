package browser

import "testing"

func TestInputLeaseMovesBetweenViews(t *testing.T) {
	m := New(t.TempDir())
	t.Cleanup(m.Close)
	first := &View{ID: "first", m: m, done: make(chan struct{})}
	second := &View{ID: "second", m: m, done: make(chan struct{})}
	m.views[first.ID], m.views[second.ID], m.owner = first, second, first.ID

	second.Send(t.Context(), Command{Kind: "reload"})
	if state, _, _, _ := first.Snapshot(); !state.Control || state.Error != "" {
		t.Fatalf("a passive view affected the owner: %+v", state)
	}
	second.Send(t.Context(), Command{Kind: "take"})
	if state, _, _, _ := first.Snapshot(); state.Control {
		t.Fatal("the previous view retained control")
	}
	if state, _, _, _ := second.Snapshot(); !state.Control {
		t.Fatal("the second view did not receive control")
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-second.Done():
	default:
		t.Fatal("the closed view is still live")
	}
	second.Send(t.Context(), Command{Kind: "take"})
	if state, _, _, _ := second.Snapshot(); state.Control {
		t.Fatal("the closed view reacquired control")
	}
}
