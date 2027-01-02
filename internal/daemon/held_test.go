package daemon

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// Claude holds a message long after its start. The user is told as long as the question stands, and
// can answer in Chat.
func TestAHeldMessageNeedsTheUser(t *testing.T) {
	start := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := []store.Session{{ID: "s", Harness: store.HarnessClaude, State: store.StateRunning, Cwd: "/w"}}
	runs := []store.Run{{ID: "r", StartedAt: start}}
	held := harness.StartScreen{Wait: harness.StartWait{Kind: harness.HeldKind, Says: "deliver it?"}}
	box := harness.StartScreen{Box: true}
	finished := []watcher.Ask{{SessionID: "s", Asks: marker.Message}}
	question := []watcher.Ask{{SessionID: "s", Asks: marker.Question}}
	looks := 0
	var all startups
	for i, step := range []struct {
		after   time.Duration
		screen  harness.StartScreen
		unknown bool
		told    []watcher.Ask
		since   time.Duration // 0 for nothing asked
	}{
		{after: 1, screen: box},
		{after: 11, screen: box}, // the start is over
		{after: 20, screen: held, told: finished, since: 20},
		{after: 21, screen: box, told: finished, since: 20}, // not looked at yet
		{after: 26, unknown: true, since: 20},               // someone scrolled up
		{after: 32, screen: held, told: question},           // a hook tells more
		{after: 38, screen: box},
		{after: 44, screen: held, since: 44},
		{after: 50, screen: harness.StartScreen{Wait: harness.StartWait{Kind: "other", Says: "a menu"}}}, // its own dialogs are no such question
	} {
		snap := watcher.Snapshot{At: start.Add(step.after * time.Second), Asks: step.told}
		asks, err := all.look(context.Background(), func(context.Context, string) (harness.StartScreen, bool, error) {
			looks++
			return step.screen, !step.unknown, nil
		}, rows, runs, snap)
		if err != nil {
			t.Fatal(err)
		}
		if step.since == 0 {
			if len(asks) != 0 {
				t.Errorf("step %d: %+v", i, asks)
			}
			continue
		}
		if len(asks) != 1 || asks[0].InTerminal || asks[0].Asks != marker.Dialog || asks[0].Prompt != "deliver it?" || !asks[0].Since.Equal(start.Add(step.since*time.Second)) {
			t.Fatalf("step %d: %+v", i, asks)
		}
		if left := withoutEnds(step.told, asks); len(left) != 0 {
			t.Errorf("step %d: that the turn ended is shown too: %+v", i, left)
		}
	}
	if looks != 8 {
		t.Errorf("%d looks at the screen", looks)
	}
	if left := withoutEnds(question, []watcher.Ask{{SessionID: "s"}}); len(left) != 1 {
		t.Error("a question was dropped")
	}
}

// One can come before the start counts as over, and is no less for Chat.
func TestAMessageHeldAtTheStart(t *testing.T) {
	start := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := []store.Session{{ID: "s", Harness: store.HarnessClaude, State: store.StateRunning}}
	view := harness.Screen{Styled: strings.Repeat("─", 80) + "\n " + harness.HeldMessageTitle + "\n ❯ Deny — drop it", CursorX: 1, CursorY: 2}
	var all startups
	asks, err := all.look(context.Background(), func(context.Context, string) (harness.StartScreen, bool, error) {
		return harness.ReadStart(view), true, nil
	}, rows, []store.Run{{ID: "r", StartedAt: start}}, watcher.Snapshot{At: start.Add(startFlash)})
	if err != nil || len(asks) != 1 || asks[0].InTerminal || strings.Contains(asks[0].Prompt, "terminal") {
		t.Fatalf("%+v, %v", asks, err)
	}
}
