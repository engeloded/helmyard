package supervisor

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/tmux"
)

// wrappedBox is Claude's message box with a text in it, in a window that is high enough.
func wrappedBox(mark, text string, cols int) harness.Screen {
	rows := []string{""}
	for word := range strings.FieldsSeq(text) {
		if last := len(rows) - 1; len(rows[last])+1+len(word) <= cols-3 {
			rows[last] = strings.TrimSpace(rows[last] + " " + word)
		} else {
			rows = append(rows, word)
		}
	}
	rule := strings.Repeat(harness.Rule, cols)
	return harness.Screen{
		Styled:  "an answer\n" + rule + "\n" + mark + "\u00a0" + strings.Join(rows, "\n  ") + "\n" + rule + "\n  ? for shortcuts",
		CursorX: 2 + len(rows[len(rows)-1]), CursorY: 1 + len(rows),
	}
}

// clippedBox is what Claude draws of its message box in a window of so many rows: the end of the text. One
// that does not draw a full screen has the rest scroll off.
func clippedBox(v harness.Screen, rows int, inline bool) harness.Screen {
	all := strings.Split(v.Styled, "\n")
	if off := len(all) - rows; inline {
		if off > 0 {
			v.Styled = strings.Join(all[off:], "\n")
			v.CursorY -= off
		}
		return v
	}
	top := slices.IndexFunc(all, func(row string) bool { return strings.HasPrefix(row, harness.Rule) })
	first, bottom := top+1, len(all)-1
	for !strings.HasPrefix(all[bottom], harness.Rule) {
		bottom--
	}
	left := bottom - first - max(3, rows/2-5)
	if left <= 0 {
		return v
	}
	above := fmt.Sprintf("─── ↑ %d more ", left) + strings.Repeat(harness.Rule, 20)
	text := slices.Clone(all[first+left : bottom])
	if strings.HasPrefix(all[first], harness.ShellMark) {
		text[0] = harness.ShellMark + text[0][1:]
	}
	v.Styled = strings.Join(slices.Concat(all[:top], []string{above}, text, all[bottom:]), "\n")
	v.CursorY -= left
	return v
}

// A text that is higher than the message box of a low window is in sight only in part. It is sent once
// all of it could be read in a higher window, and never without that.
func TestSendALongMessageInALowWindow(t *testing.T) {
	k := newTalk(t)
	text := words(700)
	for _, tc := range []struct {
		name       string
		text       string
		cols, rows int // of the open terminal, none with 0 rows
		prepare    func()
		unsent     bool
		uncertain  bool
		lent       int
		asked      int // how often it was looked for rows, 0 for as often as lent
		roomGiven  bool
		inline     bool
	}{
		{name: "a phone", cols: 45, rows: 20, lent: 1},
		{name: "a phone, not a full screen", cols: 45, rows: 19, inline: true, lent: 1},
		{name: "a small terminal, not a full screen", cols: 80, rows: 24, inline: true},
		{name: "no terminal is open, not a full screen", cols: 45, inline: true, roomGiven: true},
		{name: "the hidden part is another, not a full screen", cols: 45, rows: 19, inline: true, unsent: true, lent: 1, prepare: func() {
			k.pasted = wrappedBox("❯", "do not "+text, 45)
		}},
		{name: "a very low window", cols: 45, rows: 6, lent: 1},
		{name: "a small terminal", cols: 80, rows: 24, lent: 1},
		{name: "there is room for all", cols: 80, rows: 60},
		{name: "a short message", text: "hello", cols: 45, rows: 20},
		{name: "no terminal is open", cols: 45, roomGiven: true},
		{name: "the label changes while the box grows", cols: 45, roomGiven: true, unsent: true, uncertain: true, prepare: func() {
			k.view = wrappedBox("❯", "", 45)
			k.view.Styled = strings.Replace(k.view.Styled, strings.Repeat(harness.Rule, 45), "─── Example name… ───", 1)
			k.roomy.Styled = strings.Replace(k.roomy.Styled, strings.Repeat(harness.Rule, 80), "─── Example name of a different box ───", 1)
		}},
		{name: "somebody has just typed there", cols: 45, rows: 20, lent: 1, asked: 3, prepare: func() {
			k.inUse, k.looks = true, 5
			k.onLend = func() { k.inUse = k.lendAsked < 3 }
		}},
		{name: "somebody types there all the time", cols: 45, rows: 20, unsent: true, uncertain: true, asked: 5, prepare: func() { k.inUse, k.looks = true, 5 }},
		{name: "tmux gives no rows", cols: 45, rows: 20, unsent: true, uncertain: true, asked: 1, prepare: func() { k.lendErr = errors.New("no") }},
		{name: "the terminal closes just then", cols: 45, rows: 20, roomGiven: true, asked: 1, prepare: func() {
			k.looks = 2
			k.onLend = func() {
				k.view, k.roomy = clippedBox(k.pasted, 20, k.inline), k.pasted
				k.terminalRows = 0
			}
		}},
		{name: "a terminal takes the rows away once", cols: 45, rows: 20, lent: 1, prepare: func() {
			taken := false
			k.looks = 2
			k.onView = func(v harness.Screen) harness.Screen {
				if k.lentRows > 0 && !taken {
					taken, k.lentRows = true, 0
				}
				return v
			}
		}},
		{name: "the hidden part is another", cols: 45, rows: 20, unsent: true, lent: 1, prepare: func() {
			k.pasted = wrappedBox("❯", "do not "+text, 45)
		}},
		{name: "the box is in shell mode", cols: 45, rows: 20, unsent: true, lent: 1, prepare: func() {
			k.pasted = wrappedBox("!", text, 45)
		}},
		{name: "the agent asks something meanwhile", cols: 45, rows: 20, unsent: true, lent: 1, prepare: func() {
			k.onLend = func() { k.asks = true }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k.fresh(t)
			message := text
			if tc.text != "" {
				message = tc.text
			}
			k.terminalCols, k.terminalRows, k.inline = tc.cols, tc.rows, tc.inline
			k.pasted = wrappedBox("❯", message, tc.cols)
			if tc.rows == 0 {
				k.pasted, k.roomy = clippedBox(k.pasted, 15, k.inline), wrappedBox("❯", message, 80)
			}
			if tc.prepare != nil {
				tc.prepare()
			}
			k.onSubmit = func() error {
				if !harness.ComposerHolds(mustView(t, k), message, 0) {
					t.Error("Enter was pressed with a part of the text in sight")
				}
				k.view = claudeEmpty
				k.write(t, claudeFinished+strings.Replace(claudeStarted, "hello", message, 1))
				return nil
			}
			sent := k.send(t, UserMessage{Text: message})
			want, reason := store.MessageDelivered, store.MessageRefusal("")
			if tc.unsent {
				want, reason = store.MessageRefused, store.RefusedNotSubmitted
			}
			if tc.uncertain {
				want, reason = store.MessageUnconfirmed, ""
			}
			if sent.Outcome != want || sent.Reason != reason || (len(k.submitted) == 0) != tc.unsent {
				t.Fatalf("outcome %q %q, want %q %q; sent %d", sent.Outcome, sent.Reason, want, reason, len(k.submitted))
			}
			if tc.asked == 0 {
				tc.asked = tc.lent
			}
			if k.lent != tc.lent || k.lendAsked != tc.asked || k.lentRows != 0 {
				t.Errorf("borrowed %d times, want %d; asked %d times, want %d; still has %d rows", k.lent, tc.lent, k.lendAsked, tc.asked, k.lentRows)
			}
			if tc.roomGiven && k.roomy.Styled != "" {
				t.Error("the window was not made high")
			}
		})
	}
}

func mustView(t *testing.T, k *talk) harness.Screen {
	t.Helper()
	shown, err := k.View(ctx, tmux.Pane{})
	if err != nil {
		t.Fatal(err)
	}
	return shown
}

// A shell line runs only when all of it was read, which needs the same room.
func TestRunALongShellLineInALowWindow(t *testing.T) {
	k := newTalk(t)
	line := "!echo " + words(500)
	k.terminalCols, k.terminalRows = 45, 20
	k.pasted = wrappedBox("!", line[1:], 45)
	k.onSubmit = func() error { k.view = claudeEmpty; return nil }
	sent := k.send(t, UserMessage{Text: line, Shell: true})
	if sent.Outcome != store.MessageDelivered || k.lent != 1 || k.lentRows != 0 {
		t.Fatalf("outcome %q %q, borrowed %d, has %d", sent.Outcome, sent.Reason, k.lent, k.lentRows)
	}
}

// Once Claude has gone back, the old message is in its box, which can be cut off as well. The conversation has
// lost it by then, so the new one has to be sent.
func TestEditALongMessageInALowWindow(t *testing.T) {
	long := strings.TrimSuffix(strings.Repeat("a made up row\n", 30), "\n")
	for _, tc := range []struct {
		name     string
		terminal bool
		inline   bool
		inUse    bool // somebody types there for a moment
		other    bool // the box has something else in its hidden part
	}{
		{name: "a terminal", terminal: true},
		{name: "a terminal, not a full screen", terminal: true, inline: true},
		{name: "no terminal"},
		{name: "no terminal, not a full screen", inline: true},
		{name: "somebody has just typed there", terminal: true, inUse: true},
		{name: "the hidden part is another", terminal: true, other: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := &goingBack{}
			sup, tap, row, mine, talk := canGoBack(t, agent, "a", long, "c")
			tap.inline, tap.terminalCols, tap.inUse = tc.inline, 45, tc.inUse
			tap.onLend = func() { tap.inUse = tap.lendAsked < 3 && tc.inUse }
			press := tap.onKey
			tap.onKey = func(key string) error {
				err := press(key)
				if agent.box != long {
					return err
				}
				if tc.other {
					tap.view = boxWith("", "❯", "not "+long)
				}
				if tc.terminal {
					tap.terminalRows = 20
				} else {
					tap.view, tap.roomy = clippedBox(tap.view, 20, tc.inline), tap.view
				}
				return err
			}
			got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
			if err != nil || tap.lentRows != 0 {
				t.Fatalf("%v, still has %d rows", err, tap.lentRows)
			}
			if tc.other {
				if got.WentBack || got.Outcome != store.MessageUnconfirmed || len(agent.turns) > 0 || agent.box != long || slices.Contains(agent.keys, "C-u") {
					t.Errorf("%+v: %+v", got, agent)
				}
				return
			}
			if !got.WentBack || !slices.Equal(agent.turns, []string{"B"}) || !slices.Equal(agent.messages, []string{"a"}) || (tap.lent == 1) != tc.terminal {
				t.Errorf("%+v: sent %q, kept %q, borrowed %d", got, agent.turns, agent.messages, tap.lent)
			}
		})
	}
}

func TestLongInputThatStaysInALowWindow(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mark    string
		text    string
		shell   bool
		outcome store.MessageOutcome
		reason  store.MessageRefusal
	}{
		{"command", "❯", "/unknown " + words(700), false, store.MessageRefused, store.RefusedCommand},
		{"shell line", "!", "echo " + words(500), true, store.MessageUnconfirmed, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			k.terminalCols, k.terminalRows = 45, 20
			k.pasted = wrappedBox(tc.mark, tc.text, 45)
			k.onSubmit = func() error { return nil } // Enter leaves the text in the box.
			k.onKey = func(key string) error {
				if key == "C-u" {
					shown := mustView(t, k)
					whole := harness.ComposerHolds(shown, tc.text, 0)
					if tc.shell {
						whole = harness.ShellHolds(shown, "!"+tc.text)
					}
					if !whole {
						t.Error("the box was cleared before reading the whole input")
					}
					k.view = claudeEmpty
				}
				return nil
			}
			text := tc.text
			if tc.shell {
				text = "!" + text
			}
			sent := k.send(t, UserMessage{Text: text, Shell: tc.shell})
			if sent.Outcome != tc.outcome || sent.Reason != tc.reason || sent.OpenedMenu {
				t.Errorf("outcome %q %q, menu %v, want %q %q without a menu", sent.Outcome, sent.Reason, sent.OpenedMenu, tc.outcome, tc.reason)
			}
			if len(k.submitted) != 1 || !slices.Contains(k.keys, "C-u") || k.lentRows != 0 {
				t.Errorf("entered %d times, pressed %v, still holds %d rows", len(k.submitted), k.keys, k.lentRows)
			}
		})
	}
}
