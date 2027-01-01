package supervisor

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// The screens are recorded from Claude 2.1.358 and Codex 0.180.0.
func TestShellModeOnTheScreen(t *testing.T) {
	const line = `!git status --short && echo "all is well in this folder, as far as it goes" `
	screens := recordedScreens(t, "shell_screens.txt")
	if len(screens) != 24 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, view := range screens {
		agent, rest, _ := strings.Cut(name, "-")
		kind, _, _ := strings.Cut(rest, "-")
		text, ok := harness.BoxText(view)
		inShell := !slices.Contains([]string{"empty", "left"}, kind)
		if !ok || harness.InShellMode(view) != inShell || !boxShown(view) {
			t.Errorf("%s: box %q, %v", name, text, ok)
		}
		if got := harness.ReadComposer(view); inShell && got != harness.ComposerDraft || !inShell && got != harness.ComposerEmpty {
			t.Errorf("%s: composer state %d", name, got)
		}
		if got := harness.ShellHolds(view, line); got != (kind == "line") {
			t.Errorf("%s: holds the line = %v", name, got)
		}
		if got := harness.ShellHolds(view, "!echo one\necho two "); got != (kind == "lines") {
			t.Errorf("%s: holds the lines = %v", name, got)
		}
		all := "!echo 1\necho 2\necho 3\necho 4\necho 5\necho 6\necho 7\necho 8\necho 9 "
		if got := harness.ShellHolds(view, all); got != (name == "codex-part-80" && strings.Contains(view.Styled, "echo 1")) {
			t.Errorf("%s of %s: holds all = %v", name, agent, got)
		}
		// Not one of them would be sent as a message.
		for _, text := range []string{"", line, line[1:], "!echo one\necho two", "echo one\necho two", all} {
			if inShell && harness.ComposerHolds(view, text, 0) {
				t.Errorf("%s: taken for the message %q", name, text)
			}
		}
	}
}

// shellBox is an agent's message box with its shell mode. What was run is in ran.
type shellBox struct {
	mark, text string
	shell      bool
	// hides shows a long paste in short, stuck takes no key, and dialog is there in its place.
	hides, stuck, dialog bool
	ran                  []string
	// below is the row of the mode, which shell mode hides.
	below string
}

func (b *shellBox) view() harness.Screen {
	switch {
	case b.dialog:
		return claudeMenu
	case b.shell && b.hides && b.text != "":
		return boxWith("", "!", "[Pasted text #1 +9 lines]")
	case b.shell:
		return boxWith("", "!", b.text)
	}
	shown := boxWith("", b.mark, b.text)
	if b.below != "" {
		shown.Styled += "\n" + b.below
	}
	return shown
}

func (b *shellBox) paste(text string) {
	if line, ok := strings.CutPrefix(text, "!"); ok && b.text == "" {
		b.shell, text = true, line
	}
	b.text += text
}

func (b *shellBox) press(key string) {
	switch {
	case b.stuck, b.dialog:
	case key == "C-u":
		b.text = ""
	case key == "BSpace" && b.text == "":
		b.shell = false
	case key == "Enter" && b.shell:
		b.ran, b.text, b.shell = append(b.ran, b.text), "", false
	}
}

func inShellBox(tap *tap, b *shellBox) {
	b.mark = "❯"
	tap.view = b.view()
	tap.onPaste = func() { b.paste(tap.typing); tap.view = b.view() }
	tap.onSubmit = func() error { b.press("Enter"); tap.view = b.view(); return nil }
	tap.onKey = func(key string) error { b.press(key); tap.view = b.view(); return nil }
}

func TestDeliverShellLine(t *testing.T) {
	const pressed = "C-u C-k BSpace C-u C-k"
	line := UserMessage{Text: "!ls -la", Shell: true}
	for name, tc := range map[string]struct {
		message    UserMessage
		box        shellBox
		transcript string
		status     string // of Claude's process
		meanwhile  func(*shellBox, func(status string))
		ran        bool
		outcome    store.MessageOutcome
		reason     store.MessageRefusal
		keys       string
		left       bool // something stays in the box, or in its place
	}{
		"it runs":                          {message: line, ran: true, outcome: store.MessageDelivered},
		"while work goes on behind it":     {message: line, status: "shell", ran: true, outcome: store.MessageDelivered},
		"several rows":                     {message: UserMessage{Text: "!ls\npwd", Shell: true}, ran: true, outcome: store.MessageDelivered},
		"shown in short":                   {message: line, box: shellBox{hides: true}, outcome: store.MessageRefused, reason: store.RefusedShellUnread, keys: pressed},
		"someone typed after it":           {message: line, meanwhile: func(b *shellBox, _ func(string)) { b.text += "x" }, outcome: store.MessageRefused, reason: store.RefusedShellLeft, left: true},
		"someone typed before it":          {message: line, meanwhile: func(b *shellBox, _ func(string)) { b.shell, b.text = false, "x!ls -la" }, outcome: store.MessageRefused, reason: store.RefusedShellLeft, left: true},
		"the box cannot be emptied":        {message: line, box: shellBox{hides: true}, meanwhile: func(b *shellBox, _ func(string)) { b.stuck = true }, outcome: store.MessageRefused, reason: store.RefusedShellLeft, keys: strings.TrimSpace(strings.Repeat("C-u C-k ", 1+idlePresses)), left: true},
		"a dialog opened":                  {message: line, meanwhile: func(b *shellBox, _ func(string)) { b.dialog = true }, outcome: store.MessageRefused, reason: store.RefusedShellLeft, left: true},
		"the user's own line came instead": {message: line, meanwhile: func(b *shellBox, _ func(string)) { b.text = "make" }, outcome: store.MessageRefused, reason: store.RefusedShellLeft, left: true},
		"a turn runs":                      {message: line, transcript: claudeWorking, outcome: store.MessageWaiting},
		"another line runs":                {message: line, status: "busy", outcome: store.MessageWaiting},
		"another line began meanwhile":     {message: line, meanwhile: func(_ *shellBox, says func(string)) { says("busy") }, outcome: store.MessageWaiting, keys: pressed},
		"a draft":                          {message: line, box: shellBox{text: "wait"}, outcome: store.MessageRefused, reason: store.RefusedDraft, left: true},
		"photos":                           {message: UserMessage{Text: "!ls", Photos: []string{"/p/a.png"}, Shell: true}, outcome: store.MessageRefused, reason: store.RefusedNotFound},
		"no command":                       {message: UserMessage{Text: "! ", Shell: true}, outcome: store.MessageRefused, reason: store.RefusedNotFound},
		"no mark":                          {message: UserMessage{Text: "ls", Shell: true}, outcome: store.MessageRefused, reason: store.RefusedNotFound},
		"a message to shell mode":          {message: UserMessage{Text: "rm -rf x"}, box: shellBox{shell: true}, outcome: store.MessageRefused, reason: store.RefusedShellMode, left: true},
		"a message to a shell line":        {message: UserMessage{Text: "rm -rf x"}, box: shellBox{shell: true, text: "ls"}, outcome: store.MessageRefused, reason: store.RefusedShellMode, left: true},
		"shell mode came with the text":    {message: UserMessage{Text: "hello"}, meanwhile: func(b *shellBox, _ func(string)) { b.shell = true }, outcome: store.MessageRefused, reason: store.RefusedNotSubmitted, left: true},
		"user added to the pasted text":    {message: UserMessage{Text: "hello"}, meanwhile: func(b *shellBox, _ func(string)) { b.shell, b.text = true, "echo hello" }, outcome: store.MessageRefused, reason: store.RefusedNotSubmitted, left: true},
		"the user's own line came":         {message: UserMessage{Text: "hello"}, meanwhile: func(b *shellBox, _ func(string)) { b.shell, b.text = true, "make" }, outcome: store.MessageRefused, reason: store.RefusedNotSubmitted, left: true},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			// Each look whether the line left the box asks tmux too, which can take longer than newTalk's wait.
			shorten(t, map[*time.Duration]time.Duration{&boxWait: 20 * time.Millisecond, &turnStartWait: 10 * time.Second})
			t.Cleanup(func() { _, _ = k.CancelLine(k.row.ID, "") })
			if tc.transcript != "" {
				k.write(t, tc.transcript)
			}
			says := func(status string) { k.in(t, k.row.ConversationID, status, time.Now()) }
			if tc.status != "" {
				says(tc.status)
			}
			box := tc.box
			inShellBox(k.tap, &box)
			if paste := k.onPaste; tc.meanwhile != nil {
				k.onPaste = func() { paste(); tc.meanwhile(&box, says); k.view = box.view() }
			}
			sent, err := k.SendFromChat(ctx, k.row.ID, "m", tc.message)
			if err != nil || sent.Outcome != tc.outcome || sent.Reason != tc.reason || sent.Queued {
				t.Errorf("sent = %+v, %v; want %s %s", sent, err, tc.outcome, tc.reason)
			}
			var ran []string
			if tc.ran {
				ran = []string{tc.message.Text[1:] + " "}
			}
			if !reflect.DeepEqual(box.ran, ran) || len(k.submitted) != len(ran) {
				t.Errorf("ran %q, entered %q", box.ran, k.submitted)
			}
			if got := strings.Join(k.keys, " "); got != tc.keys {
				t.Errorf("pressed %q, want %q", got, tc.keys)
			}
			if empty := harness.ReadComposer(k.view) == harness.ComposerEmpty; empty == tc.left {
				t.Errorf("left the box as %+v", box)
			}
		})
	}
}

// The worst that could happen: a message that comes after a line which was refused runs in the shell
// mode that it left behind.
func TestMessageAfterARefusedShellLine(t *testing.T) {
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&boxWait: 20 * time.Millisecond})
	box := &shellBox{hides: true}
	inShellBox(k.tap, box)
	send := func(id string, m UserMessage) Sent {
		sent, err := k.SendFromChat(ctx, k.row.ID, id, m)
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}
	if sent := send("m1", UserMessage{Text: "!ls", Shell: true}); sent.Reason != store.RefusedShellUnread || box.shell || box.text != "" {
		t.Fatalf("refused: %+v, left %+v", sent, box)
	}
	k.onSubmit = func() error {
		if box.shell {
			t.Error("the message ran")
		}
		k.write(t, claudeFinished+claudeStarted)
		return nil
	}
	if sent := send("m2", UserMessage{Text: "hello"}); sent.Outcome != store.MessageDelivered || len(box.ran) > 0 {
		t.Fatalf("the message: %+v, ran %q", sent, box.ran)
	}
}

// Nobody knows whether a line ran that is still there after the Enter. It is entered no second time,
// neither by the daemon nor by a page that asks again with the same id.
func TestShellLineThatStaysIsNotRunAgain(t *testing.T) {
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&boxWait: 20 * time.Millisecond})
	box := &shellBox{}
	inShellBox(k.tap, box)
	k.onSubmit = func() error { return nil }
	sent, err := k.SendFromChat(ctx, k.row.ID, "m", UserMessage{Text: "!ls", Shell: true})
	if err != nil || sent.Outcome != store.MessageUnconfirmed || len(k.submitted) != 1 || !box.shell || strings.TrimSpace(box.text) != "ls" {
		t.Fatalf("sent = %+v, %v; entered %q, left %+v", sent, err, k.submitted, box)
	}
	if again, err := k.SendFromChat(ctx, k.row.ID, "m", UserMessage{Text: "!ls", Shell: true}); err != nil || again.Outcome != store.MessageUnconfirmed || len(k.submitted) != 1 {
		t.Fatalf("again: %v, entered %q", err, k.submitted)
	}
}

// tmux can fail on the Enter itself, before or after the agent had it.
func TestShellLineWhoseEnterFails(t *testing.T) {
	for name, ran := range map[string]bool{"before": false, "after": true} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			shorten(t, map[*time.Duration]time.Duration{&boxWait: 20 * time.Millisecond})
			box := &shellBox{}
			inShellBox(k.tap, box)
			k.onSubmit = func() error {
				if ran {
					box.press("Enter")
					k.view = box.view()
				}
				return errors.New("tmux failed")
			}
			sent, err := k.SendFromChat(ctx, k.row.ID, "m", UserMessage{Text: "!ls", Shell: true})
			if err != nil || sent.Outcome != store.MessageUnconfirmed || len(k.submitted) != 1 || box.shell != !ran || ran && box.text != "" || !ran && strings.TrimSpace(box.text) != "ls" {
				t.Errorf("sent = %+v, %v; entered %q, left %+v", sent, err, k.submitted, box)
			}
		})
	}
}

// Both agents give a text back without the space that was typed before its "!". It stands there as
// a message, recorded from Claude 2.1.358 and Codex 0.180.0. In shell mode it would run.
func TestGivenBackWithoutItsSpace(t *testing.T) {
	screens := recordedScreens(t, "given_back_screens.txt")
	if len(screens) != 4 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, view := range screens {
		_, text, _ := strings.Cut(name, "-!")
		text = "!" + strings.ReplaceAll(text, "_", " ")
		message := []UserMessage{{Text: text}}
		if harness.InShellMode(view) || !harness.ComposerHolds(view, text, 0) || !harness.GivenBack(view, text, 0) || !boxHoldsAll(view, message) {
			t.Errorf("%s: %q is not seen as a message", name, text)
		}
		if boxHoldsAll(view, []UserMessage{{Text: text + "x"}}) || boxHoldsAll(view, []UserMessage{{Text: text[1:]}}) {
			t.Errorf("%s: taken for another message", name)
		}
	}
	shell := boxWith("", "!", "ls")
	if harness.ComposerHolds(shell, "!ls", 0) || !harness.GivenBack(shell, "!ls", 0) || harness.GivenBack(shell, "ls", 0) {
		t.Error("a message in shell mode")
	}
}

// Only what the user writes in Chat's message box can run. All other ways to an agent's box type a
// message, whatever it begins with.
func TestNoOtherTextRunsInAShell(t *testing.T) {
	const text = "!touch /tmp/x"
	fromChat := func(m UserMessage) func(*talk) error {
		return func(k *talk) error {
			_, err := k.SendFromChat(ctx, k.row.ID, "m", m)
			return err
		}
	}
	for name, send := range map[string]func(*talk) error{
		"another session": func(k *talk) error {
			_, _, err := k.Deliver(ctx, k.row.ID, text, nil)
			if errors.Is(err, tmux.ErrNotSubmitted) {
				return nil
			}
			return err
		},
		"a message, a comment": fromChat(UserMessage{Text: text}),
		"with a photo":         fromChat(UserMessage{Text: text, Photos: []string{"/p/a.png"}}),
		"confirmed":            fromChat(UserMessage{Text: text, Sure: true}),
		"into a turn":          fromChat(UserMessage{Text: text, AtOnce: true}),
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			box := &shellBox{}
			inShellBox(k.tap, box)
			if err := send(k); err != nil {
				t.Fatal(err)
			}
			if len(box.ran) > 0 || box.shell || !strings.HasPrefix(k.typing, " !touch") {
				t.Errorf("typed %q, ran %q, box %+v", k.typing, box.ran, box)
			}
		})
	}
	if got := together([]UserMessage{{Text: "!a"}, {Text: "b"}}).typed(); !strings.HasPrefix(got, " !") {
		t.Errorf("queued messages are typed as %q", got)
	}
}

// What takes the place of an earlier message is one too, also when a request says otherwise.
func TestEditIsNoShellLine(t *testing.T) {
	sup, tap, row, mine, talk := canGoBack(t, &goingBack{}, "a", "b")
	got, err := sup.EditFromChat(ctx, row.ID, "m", MessageRef{talk, mine[1].ID}, UserMessage{Text: "!B", Shell: true})
	if err != nil || !got.WentBack || !strings.HasPrefix(tap.typing, " !B") {
		t.Errorf("%+v, %v: typed %q", got, err, tap.typing)
	}
}

// Claude says only of its process that a shell line runs, and puts one that is stopped into its box
// again.
func TestStopShellLine(t *testing.T) {
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&boxWait: 20 * time.Millisecond})
	box := &shellBox{}
	inShellBox(k.tap, box)
	k.in(t, k.row.ConversationID, "busy", time.Now())
	if screen, err := k.AgentScreen(ctx, k.row.ID); err != nil || !screen.Works {
		t.Fatalf("screen = %+v, %v", screen, err)
	}
	k.onKey = func(key string) error {
		if key == "Escape" {
			k.in(t, k.row.ConversationID, "idle", time.Now())
			box.paste("!sleep 600")
		}
		box.press(key)
		k.view = box.view()
		return nil
	}
	got, err := k.StopAgent(ctx, k.row.ID, nil, true)
	if err != nil || !reflect.DeepEqual(got, StopResult{Outcome: StopDone}) || box.shell || box.text != "" {
		t.Fatalf("stop = %+v, %v; left %+v", got, err, box)
	}
	if want := "Escape C-u C-k BSpace C-u C-k"; strings.Join(k.keys, " ") != want {
		t.Errorf("pressed %q", k.keys)
	}
	if screen, err := k.AgentScreen(ctx, k.row.ID); err != nil || screen.Works {
		t.Errorf("afterwards: %+v, %v", screen, err)
	}
	if got, err := k.StopAgent(ctx, k.row.ID, nil, true); err != nil || got.Outcome != StopNotWorking {
		t.Errorf("again: %+v, %v", got, err)
	}
}

func TestShellRulesOfTheAgents(t *testing.T) {
	for kind, want := range map[store.Harness]store.MessageRefusal{store.HarnessClaude: "", store.HarnessCodex: "", "other": store.RefusedNotFound} {
		if got := commandRefusal(kind, UserMessage{Text: "!ls", Shell: true}); got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
}
