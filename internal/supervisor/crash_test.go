package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// free fails the test when somebody still has the session's keys.
func (k *talk) free(t *testing.T) {
	t.Helper()
	release, ok := k.holdKeys(k.row.ID)
	if !ok {
		t.Fatal("the session stays locked")
	}
	release()
}

func TestAPanicDuringADeliveryLeavesTheSessionFree(t *testing.T) {
	k := newTalk(t)
	views := 0
	panicAt := func(at int) {
		views = 0
		k.onView = func(v harness.Screen) harness.Screen {
			if views++; views >= at {
				panic("the words on the screen")
			}
			return v
		}
	}
	panicAt(1)
	outcome, why, err := k.Deliver(ctx, k.row.ID, "hello", nil)
	if outcome != store.MessageRefused || why != store.RefusedUnchecked || !guard.IsCrash(err) || k.typing != "" {
		t.Errorf("before the typing: %s %s %v, typed %q", outcome, why, err, k.typing)
	}
	k.free(t)

	k.onView = nil
	k.onPaste = func() { panicAt(1) }
	outcome, why, err = k.Deliver(ctx, k.row.ID, "hello", nil)
	if outcome != store.MessageUnconfirmed || why != "" || err == nil || len(k.submitted) != 0 {
		t.Errorf("while typing: %s %s %v, sent %q", outcome, why, err, k.submitted)
	}
}

func TestAPanicWhileTakingTheKeysGivesThemBack(t *testing.T) {
	k := newTalk(t)
	k.onView = func(harness.Screen) harness.Screen { panic("the words on the screen") }
	if err := guard.Do("a test", func() error { _, _, _, err := k.takeQueue(ctx, k.row.ID); return err }); !guard.IsCrash(err) {
		t.Fatal(err)
	}
	k.free(t)
}

func TestAWaitingShellLineOutlivesAPanic(t *testing.T) {
	w := waitingFor(t)
	// The screen is looked at once the agent is free. If it broke after that, the line could be in the box already, and
	// would be refused for good.
	w.change(func() {
		w.tap.onView = func(harness.Screen) harness.Screen { panic("the words on the screen") }
	})
	w.says("idle")
	w.untilWhy(store.RefusedUnchecked)
	w.change(func() { w.tap.onView = nil })
	w.ends(1, store.MessageDelivered, "")
}

func TestASessionThatBreaksIsLeftToItself(t *testing.T) {
	k := newTalk(t)
	err := k.tryLocked(k.row.ID, func() error { panic("the words of a file") })
	if !guard.IsCrash(err) {
		t.Fatal(err)
	}
	k.free(t)
}

func TestAPanicWhileAskingForAContextLimitKeepsNobodyWaiting(t *testing.T) {
	var l contextLimits
	done := make(chan struct{})
	go func() {
		defer close(done)
		got := l.get("a", "p", "m", "", func() (harness.ContextLimit, error) { panic("an answer") })
		if got != (harness.ContextLimit{}) {
			t.Errorf("%+v", got)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting")
	}
}

// Nobody may run by accident later what stayed in the box.
func TestAShellLineIsTakenOutAfterAPanic(t *testing.T) {
	w := shellSession(t)
	w.change(func() {
		paste := w.tap.onPaste
		w.tap.onPaste = func() {
			paste()
			w.tap.onView = func(harness.Screen) harness.Screen {
				w.tap.onView = nil
				panic("the words on the screen")
			}
		}
	})
	sent := w.send("m", UserMessage{Text: "!ls", Shell: true})
	if sent.Outcome != store.MessageRefused || len(w.box.ran) != 0 || harness.ReadComposer(w.tap.view) != harness.ComposerEmpty {
		t.Errorf("%+v, box %+v", sent, w.box)
	}
}

// A name that is on its way is sent once: one that stays marked so would never be sent again.
func TestAPanicWhileRenamingIsTriedAgainLater(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-codex", "")
	r.look()
	if _, err := r.SetLabel(ctx, row.ID, "a new name"); err != nil {
		t.Fatal(err)
	}
	resolve := r.cfg.Resolve
	r.cfg.Resolve = func(context.Context, string) (AgentSpec, error) { panic("the words of a file") }
	if err := guard.Do("a test", func() error { return r.SyncNames(ctx) }); !guard.IsCrash(err) {
		t.Fatal(err)
	}
	r.cfg.Resolve = resolve
	r.look() // not before its time
	if len(r.asked()) != 0 {
		t.Error("the pause before the next try was left out")
	}
	r.later(time.Hour)
	r.look()
	if got := r.agentCalls(row); got != "a new name" {
		t.Errorf("the agent calls it %q", got)
	}
}
