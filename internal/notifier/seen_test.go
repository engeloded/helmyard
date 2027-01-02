package notifier

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// A turn that the user saw is no longer among what waits, so it alerts no more.
func TestASeenTurnAlertsNobody(t *testing.T) {
	r := newRig(t)
	end := ask(marker.Message, "w1", "Done.")
	r.see(time.Minute, end)
	r.see(time.Hour) // seen within the two minutes
	r.see(time.Hour)
	r.want(0, "seen at once")
	next := ask(marker.Message, "w2", "Done again.")
	r.see(3*time.Minute, next)
	r.see(0, next)
	r.want(1, "a new turn")
}

func TestATurnPutBackInFinishedStaysQuiet(t *testing.T) {
	r := newRig(t)
	end := ask(marker.Message, "w1", "Done.")
	r.see(time.Minute, end)
	r.see(time.Hour)
	end.ReadAgain = true
	end.ID = "new-marker"
	if waits := r.see(0, end); len(waits) != 1 {
		t.Fatalf("the reopened turn did not return: %+v", waits)
	}
	r.see(3*time.Minute, end)
	r.want(0, "manually marked unread")
}

// seesBetween is a destination at which the user looks while it takes the alert.
type seesBetween struct {
	fake
	n *Notifier
}

func (s *seesBetween) Destinations() []string { return []string{"one", "two"} }

func (s *seesBetween) SendTo(ctx context.Context, _ string, ev Event) error {
	err := s.Send(ctx, ev)
	s.n.Observe(watcher.Snapshot{}, nil)
	return err
}

func TestWhatIsSeenGoesToNoFurtherDevice(t *testing.T) {
	r := newRig(t)
	phones := &seesBetween{}
	r.cfg.Transports = []Transport{phones}
	r.n = New(r.cfg)
	phones.n = r.n
	end := ask(marker.Message, "w1", "Done.")
	r.see(3*time.Minute, end)
	r.see(0, end)
	if got := len(phones.events()); got != 1 {
		t.Fatalf("%d devices got it", got)
	}
}

func TestAFinishedTurnIsNotCalledNeedingYou(t *testing.T) {
	r := newRig(t)
	end := ask(marker.Message, "w1", "")
	end.TurnEnd = t0
	waits := r.see(3*time.Minute, end)
	r.see(0, end)
	got := r.want(1, "finished")[0]
	if got.Title != "my work has finished" || got.Message != "Finished its turn" || !waits[0].TurnEnd.Equal(t0) {
		t.Fatalf("%+v, %+v", got, waits)
	}
	for asks, title := range map[marker.Kind]string{
		marker.Message: "A session has finished", Limited: "A session is paused",
		marker.Question: "A session needs you", marker.Plan: "A session needs you",
	} {
		if public := (Event{Asks: asks}).Public(); public.Title != title {
			t.Errorf("%s: %q", asks, public.Title)
		}
	}
	bell, err := NewInApp(0, &noHistory{})
	if err != nil {
		t.Fatal(err)
	}
	for asks, edge := range map[marker.Kind]string{marker.Message: "finished", marker.Dialog: "needs_human", Limited: "needs_human"} {
		if err := bell.Send(t.Context(), Event{Key: string(asks), Asks: asks}); err != nil {
			t.Fatal(err)
		}
		if err := bell.Import("far", 1, Bell{Key: "far~" + string(asks), Asks: asks, Edge: "needs_human"}); err != nil {
			t.Fatal(err)
		}
		for _, b := range bell.Recent(2) {
			if b.Edge != edge {
				t.Errorf("%s: bell edge %q, want %q", asks, b.Edge, edge)
			}
		}
		for _, hide := range []bool{false, true} {
			body, err := NewWebPush(WebPushConfig{HideTitles: hide}).payload(Event{Title: "x", Asks: asks})
			if err != nil || !strings.Contains(string(body), `"edge":"`+edge+`"`) {
				t.Errorf("%s: push %s %v", asks, body, err)
			}
		}
	}
}

type noHistory struct{}

func (noHistory) LoadBell(int) ([]uint64, [][]byte, error)              { return nil, nil, nil }
func (noHistory) LastBellID() (uint64, error)                           { return 0, nil }
func (noHistory) AddBell(uint64, []byte, int) error                     { return nil }
func (noHistory) AddBellFrom(string, uint64, uint64, []byte, int) error { return nil }
func (noHistory) DeleteBell(uint64) error                               { return nil }
func (noHistory) ClearBell() error                                      { return nil }

func TestAMarkIsCalledThatAndAlertsNobody(t *testing.T) {
	r := newRig(t)
	mark := ask(marker.Message, "w1", "")
	mark.ReadAgain, mark.TurnEnd = true, t0
	waits := r.see(0, mark)
	r.see(time.Hour, mark)
	r.want(0, "marked unread")
	if len(waits) != 1 || waits[0].Message != "Marked unread" || waits[0].TurnKey != UnreadKey(mark.Conversation) {
		t.Fatalf("%+v", waits)
	}
}
