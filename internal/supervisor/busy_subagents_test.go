package supervisor

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func withRow(v harness.Screen, row string) harness.Screen {
	v.Styled += "\n  " + row
	return v
}

// subagentCalled is a turn that has started a subagent, which still works.
func subagentCalled() string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"stop_reason":"end_turn","content":[{"type":"tool_use","id":"call1","name":"Agent","input":{"description":"Read"}}]}}`+"\n",
		time.Now().Add(time.Minute).UTC().Format(time.RFC3339))
}

// writeOld writes the transcript as it was some time ago.
func writeOld(t *testing.T, path, transcript string, ago time.Duration) {
	t.Helper()
	at := time.Now().Add(-ago)
	if err := errors.Join(os.WriteFile(path, []byte(transcript), 0o600), os.Chtimes(path, at, at)); err != nil {
		t.Fatal(err)
	}
}

// Claude's process stays busy until the subagents have ended, also after the turn. What runs is told
// by the row of the mode, below the message box. Without that row in sight something runs.
func TestBusyWithSubagentsOnly(t *testing.T) {
	const list = "\n\n  ● main\n  ◯ general-purpose  Explain esc to interrupt      6s"
	below := func(row string) harness.Screen {
		shown := claudeEmpty
		shown.Styled += "\n  " + row
		return shown
	}
	recorded := recordedScreens(t, "busy_screens.txt") // from Claude 2.1.358, with a subagent all the time
	menu := recordedScreens(t, "shell_screens.txt")["claude-mode-80"]
	scrolled := below("⏵⏵ bypass permissions on · esc to interrupt")
	scrolled.Scrolled = true
	for name, tc := range map[string]struct {
		view harness.Screen
		ago  time.Duration // the status is so old
		runs bool
	}{
		"only the subagent":                  {recorded["only-subagent-80"], time.Hour, false},
		"in a narrow terminal":               {recorded["only-subagent-45"], time.Hour, false},
		"after two lines":                    {recorded["after-10s-80"], time.Hour, false},
		"a subagent has just had its answer": {recorded["only-subagent-80"], 2 * rowDrawn, false},
		"a title like the row":               {below("⏵⏵ bypass permissions on · ← 2 agents" + list), time.Hour, false},
		"manual mode":                        {below("⏸ manual mode on · ? for shortcuts · ← 2 agents"), time.Hour, false},
		"plan mode":                          {below("⏸ plan mode on (shift+tab to cycle)"), time.Hour, false},
		"accept edits":                       {below("⏵⏵ accept edits on (shift+tab to cycle)"), time.Hour, false},
		"auto mode":                          {below("⏵⏵ auto mode on (shift+tab to cycle)"), time.Hour, false},
		"a line":                             {recorded["shell-2s-80"], time.Hour, true},
		"a line, recorded another day":       {recorded["shell-3s-80"], time.Hour, true},
		"the box was emptied":                {recorded["box-cleared-80"], time.Hour, false},
		"a line in shell mode":               {recorded["line-back-80"], time.Hour, true},
		"a line in a narrow terminal":        {recorded["shell-45"], time.Hour, true},
		"two lines":                          {recorded["second-80"], time.Hour, true},
		"a line in manual mode":              {below("⏸ manual mode on · /tasks to see subagents · esc to interrupt · ← 2 agents"), time.Hour, true},
		"a line, the terminal scrolled up":   {scrolled, time.Hour, true},
		"a line, and the row not drawn yet":  {recorded["only-subagent-80"], 0, true},
		"the row is cut before it tells":     {below("⏸ manual mode on · /tasks to see subagen…"), time.Hour, true},
		"the mode itself is cut":             {below("⏵⏵ bypass permi…"), time.Hour, true},
		"shell mode":                         {menu, time.Hour, true},
		"another hint":                       {below("Press Ctrl-C again to exit" + list), time.Hour, true},
		"no room for the row":                {claudeEmpty, time.Hour, true},
		"a text in the box hides the sign":   {withRow(boxWith("", "❯", "go on"), "⏵⏵ bypass permissions on (shift+tab to cycle)"), time.Hour, true},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			k.in(t, k.row.ConversationID, "busy", time.Now().Add(-tc.ago))
			k.view = tc.view
			to, _, err := k.recipientOf(ctx, k.row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if runs, err := k.works(ctx, to); err != nil || runs != tc.runs {
				t.Fatalf("works %t, want %t, %v", runs, tc.runs, err)
			}
			if screen, err := k.AgentScreen(ctx, k.row.ID); err != nil || screen.Works != tc.runs || screen.Idle {
				t.Fatalf("%+v, %v", screen, err)
			}
		})
	}
}

// Claude writes nothing of a turn that is stopped before its first word, and puts the message back
// into its box. With a subagent its process stays busy, so the row of the mode tells that it is over.
func TestStopBeforeTheFirstWordWhileASubagentWorks(t *testing.T) {
	const quiet, runs = "⏵⏵ bypass permissions on · ← 2 agents", "⏵⏵ bypass permissions on · esc to interrupt · ← 2 agents"
	answered := claudeStarted + `{"type":"assistant","timestamp":"2026-05-01T11:00:02Z","message":{"stop_reason":"tool_use"}}` + "\n"
	result := answered + `{"type":"user","timestamp":"2026-05-01T11:00:03Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"ok"}]}}` + "\n"
	thinks := recordedScreens(t, "given_back_screens.txt")["claude-back-!echo_up_>_cu.txt"]
	with := func(text, row string) harness.Screen { return withRow(boxWith("", "❯", text), row) }
	scrolled := with("hello", quiet)
	scrolled.Scrolled = true
	called := subagentCalled()
	for name, tc := range map[string]struct {
		transcript  string
		view        harness.Screen
		ago, status time.Duration // since the transcript was written, and since the process said something new
		over        bool
	}{
		"stopped, and the message is back":     {called + claudeStarted, with("hello", quiet), 0, time.Hour, true},
		"recorded":                             {called + strings.Replace(claudeStarted, "hello", "Say only: hi there", 1), recordedScreens(t, "busy_screens.txt")["message-back-80"], 0, time.Hour, true},
		"the same, the terminal scrolled up":   {called + claudeStarted, scrolled, 0, time.Hour, true},
		"the same, and no row is in sight":     {called + claudeStarted, with("hello", ""), 0, time.Hour, true},
		"stopped a while ago":                  {called + claudeStarted, with("", quiet), time.Hour, time.Hour, true},
		"no subagent works":                    {claudeStarted, with("", quiet), time.Hour, time.Hour, false},
		"just sent, and the row not drawn":     {called + claudeStarted, with("", quiet), 0, time.Hour, false},
		"a line has just begun, and not drawn": {called + claudeStarted, with("", quiet), time.Hour, 0, false},
		"it thinks":                            {called + claudeStarted, with("", runs), time.Hour, time.Hour, false},
		"it thinks, with a text in the box":    {called + claudeStarted, thinks, time.Hour, time.Hour, false},
		"the row is not in sight":              {called + claudeStarted, with("", ""), time.Hour, time.Hour, false},
		"it had begun":                         {called + answered, with("", quiet), time.Hour, time.Hour, false},
		"it had begun, and a tool has ended":   {called + result, with("", quiet), time.Hour, time.Hour, false},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			writeOld(t, k.path, tc.transcript, tc.ago)
			k.in(t, k.row.ConversationID, "busy", time.Now().Add(-tc.status))
			k.view = tc.view
			to, _, err := k.recipientOf(ctx, k.row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if works, err := k.works(ctx, to); err != nil || works == tc.over {
				t.Fatalf("works %t, %v", works, err)
			}
			if screen, err := k.AgentScreen(ctx, k.row.ID); err != nil || screen.Idle != tc.over || screen.Works {
				t.Fatalf("%+v, %v", screen, err)
			}
		})
	}

	// Its transcript never has an end of that turn.
	for name, tc := range map[string]struct {
		meanwhile string
		want      store.MessageOutcome
	}{"then a line runs": {"", store.MessageDelivered}, "but not when the agent begins meanwhile": {answered, store.MessageWaiting}} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			shorten(t, map[*time.Duration]time.Duration{&boxWait: 20 * time.Millisecond, &turnStartWait: 10 * time.Second})
			t.Cleanup(func() { _, _ = k.CancelLine(k.row.ID, "") })
			writeOld(t, k.path, called+claudeStarted, time.Hour)
			k.in(t, k.row.ConversationID, "busy", time.Now().Add(-time.Hour))
			box := &shellBox{below: "  " + quiet}
			inShellBox(k.tap, box)
			if paste := k.onPaste; tc.meanwhile != "" {
				k.onPaste = func() { paste(); k.write(t, called+tc.meanwhile) }
			}
			if sent := k.send(t, UserMessage{Text: "!ls", Shell: true}); sent.Outcome != tc.want {
				t.Fatalf("%+v, want %s; pressed %q", sent, tc.want, k.keys)
			}
		})
	}

	t.Run("Stop takes the message out", func(t *testing.T) {
		k := newTalk(t)
		box := &shellBox{below: "  " + runs}
		inShellBox(k.tap, box)
		writeOld(t, k.path, called+claudeStarted, 0)
		k.in(t, k.row.ConversationID, "busy", time.Now().Add(-time.Hour))
		k.onKey = func(key string) error {
			if box.press(key); key == "Escape" {
				box.text, box.below = "hello", "  "+quiet
			}
			k.view = box.view()
			return nil
		}
		got, err := k.StopAgent(ctx, k.row.ID, nil, true)
		if err != nil || got.Outcome != StopDone || len(got.Messages) != 1 || got.Messages[0].Text != "hello" || box.text != "" {
			t.Fatalf("%+v, %v; left %q", got, err, box.text)
		}
	})
}

// The turn is over with the note of it, whatever the process still says because of a subagent.
func TestStopWhileASubagentWorks(t *testing.T) {
	k := newTalk(t)
	k.write(t, claudeStarted)
	k.in(t, k.row.ConversationID, "busy", time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC))
	k.view = withRow(k.view, "⏵⏵ bypass permissions on · ← 2 agents")
	k.onKey = func(string) error { k.write(t, claudeStarted+claudeInterrupted); return nil }
	got, err := k.StopAgent(ctx, k.row.ID, nil, true)
	if err != nil || got.Outcome != StopDone || !slices.Equal(k.keys, []string{"Escape"}) {
		t.Fatalf("%+v, %v, %q", got, err, k.keys)
	}
}

// Claude puts a stopped line back, in shell mode, which hides the row of its mode.
func TestStopShellLineWhileASubagentWorks(t *testing.T) {
	k := newTalk(t)
	box := &shellBox{below: "  ⏵⏵ bypass permissions on · esc to interrupt · ← 2 agents"}
	inShellBox(k.tap, box)
	recorded := recordedScreens(t, "busy_screens.txt")
	k.view = recorded["shell-3s-80"]
	k.in(t, k.row.ConversationID, "busy", time.Now().Add(-time.Hour))
	k.onKey = func(key string) error {
		if key == "Escape" {
			box.below = "  ⏵⏵ bypass permissions on · ← 2 agents"
			box.paste("!sleep 20")
			k.view = recorded["line-back-80"]
			return nil
		}
		box.press(key)
		k.view = box.view()
		return nil
	}
	got, err := k.StopAgent(ctx, k.row.ID, nil, true)
	if err != nil || !reflect.DeepEqual(got, StopResult{Outcome: StopDone}) || box.shell || box.text != "" {
		t.Fatalf("stop = %+v, %v; left %+v", got, err, box)
	}
}

// Claude does not show all of a long line, above the box or in it. Then only the time tells that it is
// the stopped one.
func TestStopShellLineShownInPart(t *testing.T) {
	for name, tc := range map[string]struct {
		above string
		hides bool // what is in the box
	}{
		"cut above the box":     {"! sleep 20 && echo a very…", false},
		"a mark above the box":  {"! [Pasted text #1 +9 lines]", false},
		"a mark in the box":     {"! sleep 20 && echo a very long line", true},
		"cut, and a mark in it": {"! sleep 20 && echo a very…", true},
	} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			box := &shellBox{below: "  ⏵⏵ bypass permissions on · esc to interrupt · ← 2 agents", hides: tc.hides}
			inShellBox(k.tap, box)
			k.view = boxWith(tc.above+"\n  ⎿  Running… (2s)\n", "❯", "")
			k.in(t, k.row.ConversationID, "busy", time.Now().Add(-time.Hour))
			k.onKey = func(key string) error {
				if key == "Escape" {
					box.paste("!sleep 20 && echo a very long line")
				} else {
					box.press(key)
				}
				k.view = box.view()
				return nil
			}
			got, err := k.StopAgent(ctx, k.row.ID, nil, true)
			if err != nil || !reflect.DeepEqual(got, StopResult{Outcome: StopDone}) || box.shell || box.text != "" {
				t.Fatalf("stop = %+v, %v; left %+v", got, err, box)
			}
		})
	}
}

func TestRunningLine(t *testing.T) {
	recorded := recordedScreens(t, "busy_screens.txt")
	for name, want := range map[string]string{"shell-2s-80": "! sleep 30", "second-80": "! sleep 30", "shell-3s-80": "", "after-10s-80": "", "only-subagent-80": ""} {
		if got := harness.RunningLine(recorded[name]); strings.TrimSpace(got) != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	long := harness.Screen{Styled: "! echo one two\n  three\n  ⎿  Running… (2s)"}
	if got := harness.RunningLine(long); harness.Bare(got) != "!echoonetwothree" {
		t.Errorf("a line of two rows: %q", got)
	}
}

// What the user types in the terminal after the Escape is theirs.
func TestStopLeavesTheUsersOwnLine(t *testing.T) {
	recorded := recordedScreens(t, "busy_screens.txt")
	const later = 30 * time.Millisecond
	for name, tc := range map[string]struct {
		screen string
		after  time.Duration
		status string // after the Escape
		want   StopResult
	}{
		"another line than the one that ran": {"shell-2s-80", 0, "busy", StopResult{Outcome: StopUnconfirmed, Returned: Returned{Left: true}}},
		"the same, and nothing runs":         {"shell-2s-80", 0, "idle", StopResult{Outcome: StopDone, Returned: Returned{Left: true}}},
		"some time later":                    {"shell-3s-80", later, "busy", StopResult{Outcome: StopUnconfirmed, Returned: Returned{Left: true}}},
	} {
		t.Run(name, func(t *testing.T) {
			shorten(t, map[*time.Duration]time.Duration{&stopWait: 300 * time.Millisecond}) // it ends after the typing
			k := newTalk(t)
			box := &shellBox{below: "  ⏵⏵ bypass permissions on · esc to interrupt · ← 2 agents"}
			inShellBox(k.tap, box)
			k.view = recorded[tc.screen]
			k.in(t, k.row.ConversationID, "busy", time.Now().Add(-time.Hour))
			var escaped time.Time
			typed := false
			k.onKey = func(key string) error {
				if key == "Escape" {
					k.in(t, k.row.ConversationID, tc.status, time.Now())
					escaped = time.Now()
				} else {
					box.press(key)
				}
				k.view = box.view()
				return nil
			}
			k.onView = func(shown harness.Screen) harness.Screen {
				if escaped.IsZero() || typed || time.Since(escaped) < tc.after {
					return shown
				}
				typed = true
				box.paste("!make mine")
				k.view = box.view()
				return k.view
			}
			got, err := k.StopAgent(ctx, k.row.ID, nil, true)
			if err != nil || !reflect.DeepEqual(got, tc.want) || strings.Join(k.keys, " ") != "Escape" || box.text != "make mine" {
				t.Fatalf("stop = %+v, %v; pressed %q, left %+v", got, err, k.keys, box)
			}
		})
	}
}

// A line does not wait for the subagents, but for another line.
func TestShellLineWhileASubagentWorks(t *testing.T) {
	for name, tc := range map[string]struct {
		row  string
		want store.MessageOutcome
	}{"only a subagent": {"  ⏵⏵ bypass permissions on", store.MessageDelivered}, "another line": {"  ⏵⏵ bypass permissions on · esc to interrupt", store.MessageWaiting}} {
		t.Run(name, func(t *testing.T) {
			k := newTalk(t)
			shorten(t, map[*time.Duration]time.Duration{&boxWait: 20 * time.Millisecond, &turnStartWait: 10 * time.Second})
			t.Cleanup(func() { _, _ = k.CancelLine(k.row.ID, "") })
			k.in(t, k.row.ConversationID, "busy", time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC))
			inShellBox(k.tap, &shellBox{below: tc.row})
			if sent := k.send(t, UserMessage{Text: "!ls", Shell: true}); sent.Outcome != tc.want {
				t.Fatalf("%+v, want %s", sent, tc.want)
			}
		})
	}
}
