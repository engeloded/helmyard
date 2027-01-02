package supervisor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestSendFromChat(t *testing.T) {
	k := newTalk(t)
	asked := time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC) // when claudeStarted was written
	for _, tc := range []struct {
		name       string
		message    UserMessage
		transcript string
		idle       time.Time // since when Claude says so
		scrolled   bool
		draft      bool
		asks       bool
		pasted     harness.Screen
		after      harness.Screen // what the pane shows after Enter
		answers    string
		typed      string // with its spaces, "" for nothing
		outcome    store.MessageOutcome
		reason     store.MessageRefusal
		menu       bool
		detail     string
		leaves     bool // the agent, with its pane
	}{
		{name: "a message", message: UserMessage{Text: "hello"}, transcript: claudeFinished, answers: claudeStarted, typed: "hello ", outcome: store.MessageDelivered},
		{name: "the first message", message: UserMessage{Text: "hello"}, answers: claudeStarted, typed: "hello ", outcome: store.MessageDelivered},
		{name: "the first message, not taken", message: UserMessage{Text: "hello"}, typed: "hello ", outcome: store.MessageUnconfirmed},
		{name: "after the user stopped the agent", message: UserMessage{Text: "hello"}, transcript: claudeStarted + claudeInterrupted, answers: claudeStarted, typed: "hello ", outcome: store.MessageDelivered},
		{name: "after the user stopped it before its first word", message: UserMessage{Text: "hello"}, transcript: claudeStarted, idle: asked.Add(time.Second), answers: claudeStarted, typed: "hello ", outcome: store.MessageDelivered},
		{name: "idle was before the message", message: UserMessage{Text: "hello"}, transcript: claudeStarted, idle: asked.Add(-time.Second), typed: "hello ", outcome: store.MessageUnconfirmed},
		{name: "while the agent works", message: UserMessage{Text: "hello"}, transcript: claudeWorking, typed: "hello ", outcome: store.MessageUnconfirmed},
		{name: "a draft in the terminal", message: UserMessage{Text: "hello"}, transcript: claudeFinished, draft: true, outcome: store.MessageRefused, reason: store.RefusedDraft},
		{name: "an open question", message: UserMessage{Text: "hello"}, transcript: claudeWorking, asks: true, outcome: store.MessageRefused, reason: store.RefusedQuestion},
		{name: "a terminal that was scrolled up", message: UserMessage{Text: "hello"}, transcript: claudeFinished, scrolled: true, answers: claudeStarted, typed: "hello ", outcome: store.MessageDelivered},
		{name: "photos", message: UserMessage{Text: "hello", Photos: []string{"/p/a.png", "/p/b.png"}}, transcript: claudeFinished,
			pasted: harness.Screen{Styled: "────\n❯\u00a0[Image #3] [Image #4] hello\n────", CursorX: 29, CursorY: 1}, answers: claudeWithPhotos, typed: "hello ", outcome: store.MessageDelivered},
		{name: "a photo that the agent did not take", message: UserMessage{Text: "hello", Photos: []string{"/p/a.png"}}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedNotSubmitted},
		{name: "no shell command", message: UserMessage{Text: "!ls"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0 !ls\n────", CursorX: 7, CursorY: 1},
			typed: " !ls ", outcome: store.MessageUnconfirmed},
		{name: "a command that starts no turn", message: UserMessage{Text: "/compact"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/compact\n────", CursorX: 11, CursorY: 1},
			after: claudeEmpty, typed: "/compact ", outcome: store.MessageDelivered},
		{name: "an empty composer after a command error", message: UserMessage{Text: "/compact"}, transcript: claudeFinished,
			pasted: harness.Screen{Styled: "────\n❯\u00a0/compact\n────", CursorX: 11, CursorY: 1},
			after:  harness.Screen{Styled: "  ⎿  Error: Cannot compact now\n" + claudeEmpty.Styled, CursorX: claudeEmpty.CursorX, CursorY: claudeEmpty.CursorY + 1},
			typed:  "/compact ", outcome: store.MessageUnconfirmed, detail: "Error: Cannot compact now"},
		{name: "a command with a menu", message: UserMessage{Text: "/rewind"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/rewind\n────", CursorX: 10, CursorY: 1},
			after: claudeMenu, typed: "/rewind ", outcome: store.MessageDelivered, menu: true},
		{name: "a command the agent does not know", message: UserMessage{Text: "/what"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/what\n────", CursorX: 8, CursorY: 1},
			typed: "/what ", outcome: store.MessageUnconfirmed},
		{name: "a command that stays in the box", message: UserMessage{Text: "/what"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/what\n────", CursorX: 8, CursorY: 1},
			typed: "/what ", outcome: store.MessageUnconfirmed},
		{name: "a command with a hint", message: UserMessage{Text: "/clear"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/clear  \x1b[38;5;248m[name]\x1b[39m\n────", CursorX: 9, CursorY: 1},
			after: claudeEmpty, typed: "/clear ", outcome: store.MessageDelivered},
		{name: "a command with an emoji and a hint", message: UserMessage{Text: "/note 👨‍👩‍👧 hi"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/note 👨‍👩‍👧 hi  \x1b[38;5;248m[when]\x1b[39m\n────", CursorX: 14, CursorY: 1},
			after: claudeEmpty, typed: "/note 👨‍👩‍👧 hi ", outcome: store.MessageDelivered},
		{name: "a command that someone typed after", message: UserMessage{Text: "/clear"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/clear wait\n────", CursorX: 13, CursorY: 1},
			outcome: store.MessageRefused, reason: store.RefusedNotSubmitted},
		{name: "a command that Claude says it does not know", message: UserMessage{Text: "/what"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/what\n────", CursorX: 8, CursorY: 1},
			answers: `{"type":"system","subtype":"informational","content":"Unknown command: /what"}` + "\n", after: claudeEmpty, typed: "/what ", outcome: store.MessageRefused, reason: store.RefusedCommand},
		{name: "a command that ends the agent", message: UserMessage{Text: "/gone"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0/gone\n────", CursorX: 8, CursorY: 1},
			leaves: true, typed: "/gone ", outcome: store.MessageDelivered},
		{name: "one for the terminal alone, before a line break", message: UserMessage{Text: "/logout\nnow"}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedTerminal},
		{name: "one for the terminal alone, before a tab", message: UserMessage{Text: "/exit\tnow"}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedTerminal},
		{name: "one for the terminal alone", message: UserMessage{Text: "/exit"}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedTerminal},
		{name: "a word that ends the session", message: UserMessage{Text: "exit ", Sure: true}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedTerminal},
		{name: "one that chooses the model of new sessions too", message: UserMessage{Text: "/Effort high", Sure: true}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedModel},
		{name: "one that counts for new sessions too", message: UserMessage{Text: "/fast"}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedDefault},
		{name: "one to confirm first", message: UserMessage{Text: "/fork it"}, transcript: claudeFinished, outcome: store.MessageRefused, reason: store.RefusedUnsure},
		{name: "a path is no command", message: UserMessage{Text: "/home/me"}, transcript: claudeFinished, pasted: harness.Screen{Styled: "────\n❯\u00a0 /home/me\n────", CursorX: 12, CursorY: 1},
			typed: " /home/me ", outcome: store.MessageUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.outcome != store.MessageUnconfirmed {
				// Each look at what became of a command asks tmux too, which can take longer than newTalk's wait.
				shorten(t, map[*time.Duration]time.Duration{&turnStartWait: 10 * time.Second})
			}
			k.fresh(t)
			k.write(t, tc.transcript)
			if !tc.idle.IsZero() {
				k.in(t, k.row.ConversationID, "idle", tc.idle)
			}
			if tc.draft {
				k.view = claudeDraft
			}
			k.view.Scrolled, k.asks = tc.scrolled, tc.asks
			if tc.pasted.Styled != "" {
				k.pasted = tc.pasted
			}
			k.onSubmit = func() error {
				if tc.after.Styled != "" {
					k.view = tc.after
				}
				if tc.leaves {
					k.ends(t)
					k.viewErr = errors.New("no such pane")
				}
				switch {
				case tc.transcript == "" && tc.answers != "": // this begins the conversation
					k.write(t, string(writtenNow(tc.answers)))
				case tc.transcript+tc.answers != "":
					k.write(t, tc.transcript+tc.answers)
				}
				return nil
			}
			sent := k.send(t, tc.message)
			if sent.Outcome != tc.outcome || sent.Reason != tc.reason || sent.OpenedMenu != tc.menu {
				t.Errorf("sent = %s %s menu=%v, want %s %s menu=%v", sent.Outcome, sent.Reason, sent.OpenedMenu, tc.outcome, tc.reason, tc.menu)
			}
			if sent.Detail != tc.detail || len(k.keys) != 0 {
				t.Errorf("detail %q (want %q), cleanup keys %v", sent.Detail, tc.detail, k.keys)
			}
			if recorded, err := k.SentFromChat(k.row.ID, sent.ID); err != nil || recorded != sent.SessionMessage {
				t.Errorf("recorded %+v, %v; want %+v", recorded, err, sent.SessionMessage)
			}
			var want []string
			if tc.typed != "" {
				want = []string{tc.typed}
			}
			if !reflect.DeepEqual(k.submitted, want) {
				t.Errorf("typed %q, want %q", k.submitted, want)
			}
			if len(want) > 0 && !reflect.DeepEqual(k.photos, tc.message.Photos) {
				t.Errorf("photos %q", k.photos)
			}
		})
	}
}

func TestChatSendReturnsNewTerminalErrorBeforeSubmit(t *testing.T) {
	k := newTalk(t)
	k.fresh(t)
	k.pasted = claudeEmpty
	k.pasted.Styled = "  ⎿  Error: Could not process the attachment.\n" + k.pasted.Styled
	k.pasted.CursorY++

	sent := k.send(t, UserMessage{Text: "hello", Photos: []string{"/p/a.png"}})
	if sent.Outcome != store.MessageRefused || sent.Reason != store.RefusedNotSubmitted || sent.Detail != "Error: Could not process the attachment." || len(k.submitted) != 0 {
		t.Fatalf("outcome=%s reason=%s submitted=%v", sent.Outcome, sent.Reason, k.submitted)
	}
}

func TestChatSendUsesReceiptIfTerminalSubmittedFirst(t *testing.T) {
	k := newTalk(t)
	k.fresh(t)
	k.pasted = claudeEmpty
	k.onPaste = func() { k.write(t, claudeFinished+claudeStarted) }

	sent := k.send(t, UserMessage{Text: "hello"})
	if sent.Outcome != store.MessageDelivered || len(k.submitted) != 0 {
		t.Fatalf("outcome=%s reason=%s submitted=%v", sent.Outcome, sent.Reason, k.submitted)
	}
}

func TestChatDoesNotConfirmAnUnpressedSendFromAnOlderQueueEntry(t *testing.T) {
	k := newTalk(t)
	k.fresh(t)
	k.write(t, claudeWorking+claudeQueued)
	k.pasted = claudeEmpty
	k.onPaste = func() {
		k.write(t, claudeWorking+claudeQueued+`{"type":"system","subtype":"informational","content":"new notice"}`+"\n")
	}

	sent := k.send(t, UserMessage{Text: "hello"})
	if sent.Outcome != store.MessageUnconfirmed || sent.Queued || len(k.submitted) != 0 {
		t.Fatalf("outcome=%s reason=%s queued=%v submitted=%v", sent.Outcome, sent.Reason, sent.Queued, k.submitted)
	}
}

func TestChatDoesNotConfirmAnEmptyCommandComposerWithAmbiguousError(t *testing.T) {
	k := newTalk(t)
	k.fresh(t)
	k.view.Styled = "  ⎿  Error: Cannot compact now\n" + k.view.Styled
	k.view.CursorY++
	k.pasted = harness.Screen{Styled: "────\n❯\u00a0/compact\n────", CursorX: 11, CursorY: 1}
	after := k.view
	k.onSubmit = func() error { k.view = after; return nil }

	sent := k.send(t, UserMessage{Text: "/compact"})
	if sent.Outcome != store.MessageUnconfirmed || sent.Detail != "" || len(k.submitted) != 1 {
		t.Fatalf("outcome=%s detail=%q submitted=%v", sent.Outcome, sent.Detail, k.submitted)
	}
}

func TestChatDoesNotConfirmAnUnpressedCommandFromAnEmptyComposer(t *testing.T) {
	k := newTalk(t)
	k.fresh(t)
	k.pasted = claudeEmpty
	k.onPaste = func() {
		k.write(t, claudeFinished+`{"type":"system","subtype":"informational","content":"a new notice"}`+"\n")
	}

	sent := k.send(t, UserMessage{Text: "/compact"})
	if sent.Outcome != store.MessageUnconfirmed || len(k.submitted) != 0 {
		t.Fatalf("outcome=%s reason=%s submitted=%v", sent.Outcome, sent.Reason, k.submitted)
	}
}

func TestChatSendReturnsTerminalErrorWithoutClaimingItWasUnsent(t *testing.T) {
	k := newTalk(t)
	k.fresh(t)
	k.onSubmit = func() error {
		k.view = claudeEmpty
		k.view.Styled = "  ⎿  Error: Could not read the input.\n" + k.view.Styled
		k.view.CursorY++
		return nil
	}

	sent := k.send(t, UserMessage{Text: "hello"})
	if sent.Outcome != store.MessageUnconfirmed || sent.Detail != "Error: Could not read the input." || len(k.submitted) != 1 {
		t.Fatalf("outcome=%s detail=%q submitted=%v", sent.Outcome, sent.Detail, k.submitted)
	}
}

// The agent begins only with the plan that the user has read, and only once.
func TestDeliverStartOfAPlan(t *testing.T) {
	const waits = `{"type":"system","subtype":"informational","pluginRow":{"plugin":"cc-plugin-plan","data":{"key":"isWaiting","value":true}}}` + "\n"
	started := strings.Replace(claudeStarted, "hello", chat.StartPlan, 1)
	if started == claudeStarted {
		t.Fatal("the recorded turn begins with another message")
	}
	for name, tc := range map[string]struct {
		transcript, then string // the file's text when it is read, and when it is to begin
		outcome          store.MessageOutcome
		reason           store.MessageRefusal
	}{
		"the plan that was read":    {transcript: claudeFinished + waits, outcome: store.MessageDelivered},
		"after the user stopped it": {transcript: claudeFinished + waits + claudeStarted + claudeInterrupted, outcome: store.MessageDelivered},
		"another version":           {transcript: claudeFinished + waits, then: "# Another plan", outcome: store.MessageRefused, reason: store.RefusedChanged},
		"it has begun already":      {transcript: claudeFinished + waits + started + claudeFinished, outcome: store.MessageRefused, reason: store.RefusedChanged},
		"the agent works, no queue": {transcript: claudeWorking + waits, outcome: store.MessageRefused, reason: store.RefusedBusy},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			sup, tap, row, path := k.Supervisor, k.tap, k.row, k.path
			tap.pasted = harness.Screen{Styled: "────\n❯\u00a0" + chat.StartPlan + "\n────", CursorX: 16, CursorY: 1}
			drafts := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(path))), "plans", row.ConversationID+"-drafts")
			plan := filepath.Join(drafts, "plan-for-review.md")
			if err := errors.Join(os.MkdirAll(drafts, 0o700), os.WriteFile(plan, []byte("# A plan"), 0o600), os.WriteFile(path, []byte(tc.transcript), 0o600)); err != nil {
				t.Fatal(err)
			}
			read, err := sup.Beside(chat.File{ID: row.ConversationID, Path: path, Format: harness.TranscriptFormatClaude})
			if err != nil || read.Version == "" {
				t.Fatalf("beside = %+v, %v", read, err)
			}
			if tc.then != "" {
				if err := os.WriteFile(plan, []byte(tc.then), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tap.onSubmit = func() error { return os.WriteFile(path, []byte(tc.transcript+started), 0o600) }
			sent, err := sup.SendFromChat(ctx, row.ID, uuid.NewString(), UserMessage{Start: read.Version})
			if err != nil || sent.Outcome != tc.outcome || sent.Reason != tc.reason {
				t.Fatalf("sent = %s %s, %v", sent.Outcome, sent.Reason, err)
			}
			var want []string
			if tc.outcome == store.MessageDelivered {
				want = []string{chat.StartPlan + " "}
			}
			if !reflect.DeepEqual(tap.submitted, want) {
				t.Errorf("typed %q, want %q", tap.submitted, want)
			}
		})
	}
}

// The page repeats a request when it lost the answer. The message is typed once.
func TestARepeatedMessageIsTypedOnce(t *testing.T) {
	k := newTalk(t)
	k.onSubmit = func() error { k.write(t, claudeFinished+claudeStarted); return nil }
	id := uuid.NewString()
	for range 2 {
		sent, err := k.SendFromChat(ctx, k.row.ID, id, UserMessage{Text: "hello"})
		if err != nil || sent.Outcome != store.MessageDelivered || len(k.submitted) != 1 {
			t.Fatalf("%+v %v; typed %q", sent, err, k.submitted)
		}
	}
	if _, err := k.SendFromChat(ctx, "nobody", id, UserMessage{Text: "hello"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the message of another session: %v", err)
	}
	if _, err := k.SendFromChat(ctx, "nobody", uuid.NewString(), UserMessage{Text: "hello"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no such session: %v", err)
	}
}

// The daemon can learn a moment late that the turn ended.
func TestSendFromChatLooksAgain(t *testing.T) {
	k := newTalk(t)
	busyWait = 10 * time.Second
	k.onSubmit = func() error { k.write(t, claudeFinished+claudeStarted); return nil }
	looks := 0
	k.cfg.Questions = func(string, time.Time) (bool, error) {
		if looks++; looks < 4 {
			return false, errors.New("behind")
		}
		return false, nil
	}
	if sent := k.send(t, UserMessage{Text: "hello"}); sent.Outcome != store.MessageDelivered || len(k.submitted) != 1 {
		t.Fatalf("sent = %+v; typed %q", sent, k.submitted)
	}
}

func TestStopAgent(t *testing.T) {
	k := newTalk(t)
	asked := time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		transcript string
		view       harness.Screen
		asks       bool
		effect     string // what the agent writes when it stops
		idle       bool   // it says that it is idle then
		back       harness.Screen
		lines      int // to delete before its box is empty, 0 for one and -1 for never

		keys []string
		want StopResult
	}{
		{name: "it works", transcript: claudeFinished + claudeStarted, view: claudeEmpty, effect: claudeInterrupted, keys: []string{"Escape"}, want: StopResult{Outcome: StopDone}},
		{name: "a draft, or a dialog that looks like one", transcript: claudeFinished + claudeStarted, view: claudeDraft, want: StopResult{Outcome: StopRefused, Reason: store.RefusedDraft}},
		{name: "it is idle", transcript: claudeFinished, view: claudeEmpty, want: StopResult{Outcome: StopNotWorking}},
		{name: "it was stopped already", transcript: claudeStarted + claudeInterrupted, view: claudeEmpty, want: StopResult{Outcome: StopNotWorking}},
		{name: "it goes on", transcript: claudeWorking, view: claudeEmpty, keys: []string{"Escape"}, want: StopResult{Outcome: StopUnconfirmed}},
		{name: "a dialog is open", transcript: claudeWorking, view: claudeMenu, want: StopResult{Outcome: StopRefused, Reason: store.RefusedBusy}},
		{name: "it asks something", transcript: claudeWorking, view: claudeEmpty, asks: true, want: StopResult{Outcome: StopRefused, Reason: store.RefusedQuestion}},
		{name: "it gives the message back", transcript: claudeFinished + claudeStarted, view: claudeEmpty, idle: true, back: claudeHello, keys: []string{"Escape", "C-u", "C-k"}, want: StopResult{Outcome: StopDone, Returned: Returned{Messages: []UserMessage{{Text: "hello"}}}}},
		{name: "it gives a message back in shell mode", transcript: claudeFinished + strings.Replace(claudeStarted, "hello", "!ls", 1), view: claudeEmpty, idle: true, back: boxWith("", "!", "ls"), keys: []string{"Escape", "C-u", "C-k"}, want: StopResult{Outcome: StopDone, Returned: Returned{Messages: []UserMessage{{Text: "!ls"}}}}},
		{name: "it gives a long message back", transcript: claudeFinished + claudeStarted, view: claudeEmpty, idle: true, back: claudeHello, lines: 60, keys: append([]string{"Escape"}, slices.Repeat([]string{"C-u", "C-k"}, 60)...), want: StopResult{Outcome: StopDone, Returned: Returned{Messages: []UserMessage{{Text: "hello"}}}}},
		{name: "its box cannot be emptied", transcript: claudeFinished + claudeStarted, view: claudeEmpty, idle: true, back: claudeHello, lines: -1, keys: append([]string{"Escape"}, slices.Repeat([]string{"C-u", "C-k"}, 1+idlePresses)...), want: StopResult{Outcome: StopDone, Returned: Returned{Messages: []UserMessage{{Text: "hello"}}, Left: true}}},
		{name: "something else is in its box", transcript: claudeFinished + claudeStarted, view: claudeEmpty, idle: true, back: claudeDraft, keys: []string{"Escape"}, want: StopResult{Outcome: StopDone}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k.fresh(t)
			k.write(t, tc.transcript)
			k.view, k.asks = tc.view, tc.asks
			cleared := 0
			k.onKey = func(key string) error {
				if key == "C-u" {
					return nil
				}
				if key == "C-k" {
					cleared++
					if tc.lines >= 0 {
						k.view = harness.Screen{Styled: fmt.Sprintf("────\n❯\u00a0%d\n────", cleared), CursorX: 4, CursorY: 1}
					}
					if cleared == max(tc.lines, 1) && tc.lines >= 0 {
						k.view = claudeEmpty
					}
					return nil
				}
				if tc.back.Styled != "" {
					k.view = tc.back
				}
				if tc.idle {
					k.in(t, k.row.ConversationID, "idle", asked.Add(time.Second))
				}
				k.write(t, tc.transcript+tc.effect)
				return nil
			}
			got, err := k.StopAgent(ctx, k.row.ID, nil, true)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("stop = %+v, %v; want %+v", got, err, tc.want)
			}
			if !reflect.DeepEqual(k.keys, tc.keys) {
				t.Errorf("pressed %q, want %q", k.keys, tc.keys)
			}
		})
	}
}

// The agent can already work on a message that is still being delivered.
func TestStopWaitsForADelivery(t *testing.T) {
	for name, tc := range map[string]struct {
		takes time.Duration // the delivery, negative for longer than Stop waits
		want  StopResult
		keys  []string
	}{
		"it ends soon": {30 * time.Millisecond, StopResult{Outcome: StopDone}, []string{"Escape"}},
		"it does not":  {-1, StopResult{Outcome: StopRefused, Reason: store.RefusedBusy}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			k.write(t, claudeFinished+claudeStarted)
			k.onKey = func(string) error { k.write(t, claudeFinished+claudeStarted+claudeInterrupted); return nil }
			delivered, ok := k.sending.tryAcquire(k.row.ID)
			if !ok {
				t.Fatal("the session is taken")
			}
			defer delivered()
			if tc.takes > 0 {
				shorten(t, map[*time.Duration]time.Duration{&deliveryWait: 10 * time.Second})
				time.AfterFunc(tc.takes, delivered)
			}
			got, err := k.StopAgent(ctx, k.row.ID, nil, true)
			if err != nil || !reflect.DeepEqual(got, tc.want) || !slices.Equal(k.keys, tc.keys) {
				t.Fatalf("%+v, %v; pressed %q", got, err, k.keys)
			}
			delivered()
			if release, ok := k.holdKeys(k.row.ID); !ok {
				t.Error("the keys are still held")
			} else {
				release()
			}
		})
	}
}

// Two presses on Stop are one Escape: a second one could rewind the conversation.
func TestStopAgentTwice(t *testing.T) {
	k := newTalk(t)
	k.write(t, claudeFinished+claudeStarted)
	second := StopResult{}
	stop := func() StopResult {
		got, err := k.StopAgent(ctx, k.row.ID, nil, true)
		if err != nil {
			t.Error(err)
		}
		return got
	}
	k.onKey = func(string) error {
		second = stop()
		k.write(t, claudeFinished+claudeStarted+claudeInterrupted)
		return nil
	}
	if got := stop(); got.Outcome != StopDone || second.Outcome != StopRefused {
		t.Fatalf("stopped %+v, meanwhile %+v", got, second)
	}
	if got := stop(); got.Outcome != StopNotWorking || strings.Join(k.keys, " ") != "Escape" {
		t.Fatalf("again: %+v, pressed %q", got, k.keys)
	}
}

// After /clear the first message can begin a conversation while the one before is still open.
func TestSendFromChatInANewConversation(t *testing.T) {
	k := newTalk(t)
	const next = "0d3e007d-d3ed-4f6e-b998-8e568e684da8"
	k.onSubmit = func() error {
		k.in(t, next, "", time.Time{})
		return os.WriteFile(filepath.Join(filepath.Dir(k.path), next+".jsonl"), writtenNow(claudeStarted), 0o600)
	}
	if sent := k.send(t, UserMessage{Text: "hello"}); sent.Outcome != store.MessageDelivered {
		t.Fatalf("sent = %+v", sent)
	}
}

// Sending waits for a session that starts, so the rules must hold before that too.
func TestCommandsAreCheckedWhileTheSessionStarts(t *testing.T) {
	k := newTalk(t)
	for text, want := range map[string]store.MessageRefusal{"/exit": store.RefusedTerminal, "/fast": store.RefusedDefault, "/effort low": store.RefusedModel} {
		if got := k.beforeMessage(ctx, k.row.ID, UserMessage{Text: text}); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}
