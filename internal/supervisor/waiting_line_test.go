package supervisor

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// sharedTap is a tap for a test that changes it while a line waits.
type sharedTap struct {
	mu sync.Mutex
	*tap
}

func (f *sharedTap) View(ctx context.Context, pane tmux.Pane) (harness.Screen, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tap.View(ctx, pane)
}

func (f *sharedTap) Press(ctx context.Context, pane tmux.Pane, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tap.Press(ctx, pane, key)
}

func (f *sharedTap) LeaveCopyMode(ctx context.Context, pane tmux.Pane) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tap.LeaveCopyMode(ctx, pane)
}

func (f *sharedTap) GiveRoom(ctx context.Context, pane tmux.Pane) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tap.GiveRoom(ctx, pane)
}

func (f *sharedTap) Submit(ctx context.Context, pane tmux.Pane, photos []string, text string, ready func() string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tap.Submit(ctx, pane, photos, text, func() string {
		f.mu.Unlock() // it looks at the screen
		defer f.mu.Lock()
		return ready()
	})
}

// lineWaiting is a session whose agent works while the user's "!ls" waits.
type lineWaiting struct {
	*testing.T
	k    *talk
	sup  *Supervisor
	tap  *sharedTap
	row  store.Session
	box  *shellBox
	asks atomic.Bool
}

func waitingFor(t *testing.T) *lineWaiting {
	t.Helper()
	w := shellSession(t)
	w.says("busy")
	w.waits()
	return w
}

// waits sends the line, which has to wait.
func (w *lineWaiting) waits() {
	w.Helper()
	if sent := w.send("m", UserMessage{Text: "!ls", Shell: true}); sent.Outcome != store.MessageWaiting || sent.Reason != "" {
		w.Fatalf("sent = %+v", sent)
	}
}

// shellSession has an idle agent, and no line yet.
func shellSession(t *testing.T) *lineWaiting {
	t.Helper()
	k := newTalk(t)
	// Each look whether the line left the box asks tmux too, which can take longer than newTalk's wait.
	shorten(t, map[*time.Duration]time.Duration{&lineLook: 5 * time.Millisecond, &boxWait: 20 * time.Millisecond, &turnStartWait: 10 * time.Second})
	w := &lineWaiting{T: t, k: k, sup: k.Supervisor, tap: &sharedTap{tap: k.tap}, row: k.row, box: &shellBox{}}
	inShellBox(k.tap, w.box)
	k.input = w.tap
	k.cfg.Questions = func(string, time.Time) (bool, error) { return w.asks.Load(), nil }
	t.Cleanup(func() {
		if _, err := w.sup.CancelLine(w.row.ID, ""); err != nil {
			t.Error(err)
		}
		w.until("over", func() bool { return !w.sup.lineWaits(w.row.ID, "m") })
	})
	return w
}

func (w *lineWaiting) record(id string) store.SessionMessage {
	w.Helper()
	m, err := w.k.store.SessionMessage(id)
	if err != nil {
		w.Fatal(err)
	}
	return m
}

func (w *lineWaiting) says(status string) {
	w.Helper()
	w.k.in(w.T, w.row.ConversationID, status, time.Now())
}

func (w *lineWaiting) send(id string, m UserMessage) Sent {
	w.Helper()
	sent, err := w.sup.SendFromChat(ctx, w.row.ID, id, m)
	if err != nil {
		w.Fatal(err)
	}
	return sent
}

// change does something to the agent's screen.
func (w *lineWaiting) change(f func()) {
	w.tap.mu.Lock()
	defer w.tap.mu.Unlock()
	f()
	w.tap.view = w.box.view()
}

func (w *lineWaiting) until(what string, ok func() bool) {
	w.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			w.Fatalf("not %s: %+v, box %+v", what, w.sup.lines.of(w.row.ID), w.box)
		}
	}
}

func (w *lineWaiting) untilWhy(why store.MessageRefusal) {
	w.Helper()
	w.until("waiting for "+string(why), func() bool { line := w.sup.lines.of(w.row.ID); return line != nil && line.Why == why })
}

// ends waits until the line is settled, and says how often it was entered and what is on record.
func (w *lineWaiting) ends(entered int, outcome store.MessageOutcome, reason store.MessageRefusal) {
	w.Helper()
	w.until("over", func() bool { return w.sup.lines.of(w.row.ID) == nil })
	time.Sleep(10 * lineLook) // and nothing comes after that
	w.tap.mu.Lock()
	defer w.tap.mu.Unlock()
	if m := w.record("m"); m.Outcome != outcome || m.Reason != reason {
		w.Errorf("on record: %+v; want %s %s", m, outcome, reason)
	}
	if len(w.box.ran) != entered || len(w.tap.submitted) != entered {
		w.Errorf("ran %q, entered %q; want %d", w.box.ran, w.tap.submitted, entered)
	}
	if harness.ReadComposer(w.tap.view) != harness.ComposerEmpty {
		w.Errorf("left the box as %+v", w.box)
	}
}

func TestShellLineWaitsForTheAgent(t *testing.T) {
	w := waitingFor(t)
	screen, err := w.sup.AgentScreen(ctx, w.row.ID)
	if err != nil || screen.Line == nil || screen.Line.ID != "m" || screen.Line.Text != "!ls" || screen.Line.Why != store.RefusedShellBusy {
		t.Fatalf("screen = %+v, %v", screen.Line, err)
	}
	// A daemon that ends now leaves the truth on record.
	if m := w.record("m"); m.Outcome != store.MessageRefused || m.Reason != store.RefusedShellDropped {
		t.Errorf("on record meanwhile: %+v", m)
	}
	if !w.sup.lineWaits(w.row.ID, "m") || w.sup.lineWaits(w.row.ID, "m2") || w.sup.lineWaits("other", "m") {
		t.Error("another message waits")
	}
	if sent := w.send("m2", UserMessage{Text: "!pwd", Shell: true}); sent.Outcome != store.MessageRefused || sent.Reason != store.RefusedShellWaiting {
		t.Errorf("a second one: %+v", sent)
	}
	time.Sleep(10 * lineLook)
	w.change(func() {
		if len(w.tap.keys)+len(w.tap.submitted) > 0 || w.tap.typing != "" {
			t.Errorf("pressed %q, typed %q while the agent works", w.tap.keys, w.tap.typing)
		}
	})
	w.says("idle")
	w.ends(1, store.MessageDelivered, "")
}

func TestCancelWaitingShellLine(t *testing.T) {
	w := waitingFor(t)
	if ok, err := w.sup.CancelLine(w.row.ID, "other"); ok || err != nil {
		t.Errorf("another message: %v, %v", ok, err)
	}
	if ok, err := w.sup.CancelLine(w.row.ID, "m"); !ok || err != nil {
		t.Errorf("cancel = %v, %v", ok, err)
	}
	if ok, err := w.sup.CancelLine(w.row.ID, "m"); ok || err != nil {
		t.Errorf("again = %v, %v", ok, err)
	}
	w.says("idle")
	w.ends(0, store.MessageRefused, store.RefusedShellCancelled)
}

// Claude would run a line of its own queue on this Escape.
func TestStopDropsTheWaitingShellLine(t *testing.T) {
	w := waitingFor(t)
	w.tap.mu.Lock()
	press := w.tap.onKey
	w.tap.onKey = func(key string) error {
		if key == "Escape" {
			w.says("idle")
		}
		return press(key)
	}
	w.tap.mu.Unlock()
	got, err := w.sup.StopAgent(ctx, w.row.ID, nil, true)
	if err != nil || got.Outcome != StopDone || got.Line == nil || got.Line.ID != "m" || got.Line.Text != "!ls" {
		t.Fatalf("stop = %+v, %v", got, err)
	}
	w.ends(0, store.MessageRefused, store.RefusedShellCancelled)
}

// The box can be out of sight for a moment, and the line is then tried for some seconds.
func TestStopAndCancelDuringTheFirstTry(t *testing.T) {
	for name, drop := range map[string]func(w *lineWaiting){
		"stop": func(w *lineWaiting) {
			got, err := w.sup.StopAgent(ctx, w.row.ID, nil, true)
			if err != nil || got.Outcome != StopRefused || got.Reason != store.RefusedBusy || got.Line == nil || got.Line.ID != "m" {
				w.Errorf("stop = %+v, %v; want refused, with the line", got, err)
			}
		},
		"cancel": func(w *lineWaiting) {
			if ok, err := w.sup.CancelLine(w.row.ID, "m"); !ok || err != nil {
				w.Errorf("cancel = %v, %v", ok, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := shellSession(t)
			shorten(t, map[*time.Duration]time.Duration{&busyWait: 10 * time.Second})
			w.change(func() { w.box.dialog = true })
			answer := make(chan Sent, 1)
			go func() {
				sent, err := w.sup.SendFromChat(ctx, w.row.ID, "m", UserMessage{Text: "!ls", Shell: true})
				if err != nil {
					t.Error(err)
				}
				answer <- sent
			}()
			w.until("tried", func() bool { return w.sup.lineWaits(w.row.ID, "m") })
			if line := w.sup.lines.of(w.row.ID); line != nil {
				t.Errorf("shows as waiting: %+v", line)
			}
			// The first try can hold the keys for a moment. Stop is then refused just the same.
			drop(w)
			w.change(func() { w.box.dialog = false })
			select {
			case sent := <-answer:
				if sent.Outcome != store.MessageRefused || sent.Reason != store.RefusedShellCancelled {
					t.Errorf("sent = %+v", sent)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("it is still tried")
			}
			w.ends(0, store.MessageRefused, store.RefusedShellCancelled)
		})
	}
}

// The agent has ended, and the user has started it again in the shell of its pane.
func TestShellLineWaitsForAnAgentStartedByHand(t *testing.T) {
	w := shellSession(t)
	w.k.leaves(w.row)
	w.k.pid = w.k.types(w.row.TmuxSession, "claude", "--resume "+w.row.ConversationID).PID
	w.says("busy")
	w.waits()
	time.Sleep(10 * lineLook)
	w.untilWhy(store.RefusedShellBusy)
	w.says("idle")
	w.ends(1, store.MessageDelivered, "")
}

// An agent that ends while the line waits takes it along, also when the user starts another.
func TestShellLineIsNotForTheNextAgentInThePane(t *testing.T) {
	w := waitingFor(t)
	w.k.leaves(w.row)
	w.ends(0, store.MessageRefused, store.RefusedShellDropped)

	held := &heldLine{WaitingLine: WaitingLine{ID: "m"}, runID: "r1"}
	next := recipient{runID: "r1", agent: agentPane{again: procfs.Process{PID: 7}}}
	if err := w.sup.lines.begin(w.k.store, held, next); err == nil || held.entering {
		t.Error("it would be typed to the next agent")
	}
}

// The agent can also end right after the look that found it free.
func TestShellLineWhoseAgentEndsAfterTheLook(t *testing.T) {
	w := waitingFor(t)
	looks, ended := make(chan struct{}), make(chan struct{})
	w.change(func() {
		before, once := w.tap.onView, sync.Once{}
		w.tap.onView = func(v harness.Screen) harness.Screen {
			once.Do(func() { close(looks); <-ended })
			if before != nil {
				v = before(v)
			}
			return v
		}
	})
	w.says("idle")
	<-looks
	w.k.leaves(w.row)
	close(ended)
	w.ends(0, store.MessageRefused, store.RefusedShellDropped)
}

// What the user has in the terminal's box is theirs.
func TestShellLineWaitsForADraft(t *testing.T) {
	for name, tc := range map[string]struct {
		box shellBox
		why store.MessageRefusal
	}{
		"a text": {shellBox{mark: "❯", text: "mine"}, store.RefusedDraft},
		"a line": {shellBox{mark: "❯", text: "make", shell: true}, store.RefusedShellMode},
	} {
		t.Run(name, func(t *testing.T) {
			w := waitingFor(t)
			w.change(func() { *w.box = tc.box })
			w.says("idle")
			w.untilWhy(tc.why)
			time.Sleep(10 * lineLook)
			w.change(func() {
				if w.box.text != tc.box.text || len(w.tap.keys) > 0 {
					t.Errorf("box %+v, pressed %q", w.box, w.tap.keys)
				}
				*w.box = shellBox{mark: "❯"}
			})
			w.ends(1, store.MessageDelivered, "")
		})
	}
}

// Someone who reads further up in the terminal is not brought back for a look at the box.
func TestShellLineWaitsWithoutScrolling(t *testing.T) {
	for name, tc := range map[string]struct {
		view harness.Screen
		asks bool
		why  store.MessageRefusal
	}{
		"a draft":     {boxWith("", "❯", "mine"), false, store.RefusedDraft},
		"a menu":      {claudeMenu, false, store.RefusedShellMenu},
		"a subagent":  {recordedScreens(t, "subagent_screens.txt")["subagent"], false, store.RefusedSubagent},
		"a side pane": {harness.Screen{Side: harness.SideFocused}, false, store.RefusedSidePane},
		"a question":  {boxWith("", "❯", ""), true, store.RefusedQuestion},
	} {
		t.Run(name, func(t *testing.T) {
			w := waitingFor(t)
			w.asks.Store(tc.asks)
			w.tap.mu.Lock()
			w.tap.view = tc.view
			w.tap.view.Scrolled = true
			w.tap.mu.Unlock()
			w.says("idle")
			w.untilWhy(tc.why)
			time.Sleep(10 * lineLook)
			w.tap.mu.Lock()
			if !w.tap.view.Scrolled {
				t.Error("the terminal was scrolled back")
			}
			w.tap.mu.Unlock()
			w.asks.Store(false)
			w.change(func() {})
			w.ends(1, store.MessageDelivered, "")
		})
	}
}

// Codex has its queue on the screen only.
func TestBoxTakesNoLineBeforeTheQueue(t *testing.T) {
	to := recipient{queue: harness.Queue{FromScreen: func([]string) []harness.Queued { return []harness.Queued{{}} }}}
	shown := boxWith("", "›", "")
	shown.Scrolled = true
	if why := boxTakesLine(to, shown); why != store.RefusedShellBusy {
		t.Errorf("why = %q", why)
	}
}

func TestShellLineWaitsForAnAnswer(t *testing.T) {
	w := waitingFor(t)
	w.asks.Store(true)
	w.says("idle")
	w.untilWhy(store.RefusedQuestion)
	w.asks.Store(false)
	w.ends(1, store.MessageDelivered, "")
}

// The agent reads what it has queued before the line.
func TestShellLineWaitsForTheQueue(t *testing.T) {
	w := waitingFor(t)
	write := func(text string) {
		if err := os.WriteFile(w.k.path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	queued := `{"type":"queue-operation","operation":"enqueue","timestamp":"2099-01-01T11:00:00Z","content":"first"}` + "\n"
	write(claudeFinished + queued)
	w.says("idle")
	time.Sleep(20 * lineLook)
	w.untilWhy(store.RefusedShellBusy)
	write(claudeFinished + queued + strings.Replace(queued, "enqueue", "remove", 1))
	w.ends(1, store.MessageDelivered, "")
}

// A turn that begins after the paste: the line comes out of the box and waits again.
func TestShellLineWaitsAgainWhenATurnBegins(t *testing.T) {
	w := waitingFor(t)
	w.tap.mu.Lock()
	paste, pastes := w.tap.onPaste, 0
	w.tap.onPaste = func() {
		paste()
		if pastes++; pastes == 1 {
			w.says("busy")
		}
	}
	w.tap.mu.Unlock()
	w.says("idle")
	w.until("typed once", func() bool {
		w.tap.mu.Lock()
		defer w.tap.mu.Unlock()
		return pastes == 1 && len(w.tap.keys) > 0 && harness.ReadComposer(w.tap.view) == harness.ComposerEmpty
	})
	w.until("waiting on record", func() bool { return w.record("m").Reason == store.RefusedShellDropped })
	if !w.sup.lineWaits(w.row.ID, "m") {
		t.Fatal("it does not wait any more")
	}
	w.says("idle")
	w.ends(1, store.MessageDelivered, "")
}

func TestCancelShellLineBeforeItsEnter(t *testing.T) {
	w := waitingFor(t)
	w.tap.mu.Lock()
	paste := w.tap.onPaste
	w.tap.onPaste = func() {
		paste()
		if ok, err := w.sup.CancelLine(w.row.ID, "m"); ok || err != nil {
			t.Errorf("cancel = %v, %v", ok, err)
		}
	}
	w.tap.mu.Unlock()
	w.says("idle")
	w.ends(0, store.MessageRefused, store.RefusedShellCancelled)
}

func TestWaitingShellLineGoesWithItsAgent(t *testing.T) {
	w := waitingFor(t)
	w.k.killed(w.row.ID)
	w.ends(0, store.MessageRefused, store.RefusedShellDropped)

	held := &heldLine{WaitingLine: WaitingLine{ID: "m"}, runID: "r1"}
	if err := w.sup.lines.begin(w.k.store, held, recipient{runID: "r2"}); err == nil || held.entering {
		t.Error("it would be typed to the agent of another run")
	}
}
