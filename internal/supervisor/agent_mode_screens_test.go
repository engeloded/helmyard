package supervisor

import (
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// The screens of agent_mode_screens.txt were recorded with Claude Code 2.1.358 and Codex 0.180.0,
// each on the normal screen and on the alternate one, in one conversation: at its start, with a
// draft, with /model, asked for a permission, also in a small window, working with a message
// queued, afterwards, and going back, also to an earlier message and to what Claude asks then. Of a plan there are those of
// the normal screen, also in windows too small and tall enough for it; plan_screens.txt has the other. Names and folders are made up.
func TestReadersInBothScreenModes(t *testing.T) {
	recorded := recordedScreens(t, "agent_mode_screens.txt")
	if len(recorded) != 53 {
		t.Fatalf("%d screens", len(recorded))
	}
	for _, kind := range []store.Harness{store.HarnessClaude, store.HarnessCodex} {
		for _, mode := range []string{"normal", "full"} {
			t.Run(string(kind)+"/"+mode, func(t *testing.T) {
				screen := func(name string) harness.Screen {
					v, ok := recorded[string(kind)+"-"+mode+"-"+name]
					if !ok {
						t.Fatalf("no screen %s", name)
					}
					return v
				}
				testMessageBox(t, screen)
				testDialogs(t, kind, screen)
				testModelMenu(t, kind, screen)
				testQueue(t, kind, screen)
				testRewind(t, kind, screen)
				if mode == "normal" {
					testPlan(t, kind, screen)
				}
				for _, name := range []string{"idle", "draft", "model", "dialog", "queue", "after", "rewind"} {
					v := screen(name)
					if got := harness.WithoutSidePane(v); got.Side != harness.SideNone || got.Styled != v.Styled {
						t.Errorf("%s: a side pane was found", name)
					}
					if harness.SubagentShown(v) {
						t.Errorf("%s: taken for a subagent", name)
					}
				}
			})
		}
	}
}

func testMessageBox(t *testing.T, screen func(string) harness.Screen) {
	t.Helper()
	for name, want := range map[string]harness.ComposerState{
		"idle": harness.ComposerEmpty, "draft": harness.ComposerDraft, "after": harness.ComposerEmpty,
		"queued": harness.ComposerEmpty, "dialog": harness.ComposerMissing, "dialog-small": harness.ComposerMissing,
	} {
		if got := harness.ReadComposer(screen(name)); got != want {
			t.Errorf("%s: the message box reads %d, want %d", name, got, want)
		}
	}
	if !harness.ComposerHolds(screen("draft"), "draft words here", 0) {
		t.Error("the draft is not read")
	}
	if start := harness.ReadStart(screen("idle")); !start.Box || start.Wait != (harness.StartScreen{}).Wait {
		t.Errorf("a new session reads %+v", start)
	}
}

func testDialogs(t *testing.T, kind store.Harness, screen func(string) harness.Screen) {
	t.Helper()
	for _, name := range []string{"dialog", "dialog-small"} {
		rows, no := dialogIn(screen(name))
		if no != "" || !strings.Contains(strings.Join(rows, "\n"), "touch a") {
			t.Errorf("%s: no dialog: %q", name, no)
		}
		if hold, err := toldHold(rows, nil); err != nil || hold != HoldUnknown {
			t.Errorf("%s: %q, %v", name, hold, err)
		}
		var numbered []string
		for _, row := range rows {
			if m := chosenRow.FindString(row); m != "" {
				numbered = append(numbered, m)
			}
		}
		if len(numbered) != 1 {
			t.Errorf("%s: the cursor is on %q", name, numbered)
		}
	}
	for _, name := range []string{"idle", "draft", "after"} {
		if rows, _ := dialogIn(screen(name)); rows != nil {
			t.Errorf("%s: taken for a dialog", name)
		}
		if pageIn(screen(name)) != nil {
			t.Errorf("%s: taken for a page", name)
		}
	}
	now := harness.ModesOf(kind, nil).Now
	if kind == store.HarnessClaude {
		if got := now(screen("idle").Rows()); got != store.PermissionAsk {
			t.Errorf("the mode reads %q", got)
		}
	}
}

func testModelMenu(t *testing.T, kind store.Harness, screen func(string) harness.Screen) {
	t.Helper()
	models := harness.ModelsOf(kind)
	if !models.MenuShown(screen("model").Rows()) {
		t.Error("the menu of models is not found")
	}
	if _, no := dialogIn(screen("model")); no != "" {
		t.Errorf("the menu of models is no dialog: %q", no)
	}
	for _, name := range []string{"idle", "dialog"} {
		if models.MenuShown(screen(name).Rows()) {
			t.Errorf("%s: taken for the menu of models", name)
		}
	}
}

func testQueue(t *testing.T, kind store.Harness, screen func(string) harness.Screen) {
	t.Helper()
	queue := harness.QueueOf(kind)
	if queue.FromScreen == nil {
		return // Claude tells of its queue in the transcript
	}
	got := queue.FromScreen(screen("queue").Rows())
	if len(got) != 1 || got[0].Text != "then say ok" || !got[0].Whole {
		t.Errorf("the queue reads %+v", got)
	}
	if got := queue.FromScreen(screen("after").Rows()); len(got) != 0 {
		t.Errorf("a queue after it: %+v", got)
	}
}

func testRewind(t *testing.T, kind store.Harness, screen func(string) harness.Screen) {
	t.Helper()
	rewind := harness.RewindOf(kind)
	v := screen("rewind")
	if rewind.Titled != nil && !rewind.Titled(v.Rows()) {
		t.Error("the list of messages is not found")
	}
	marked, ok := rewind.Marked(v.Rows(), harness.InverseOnly(v.Styled))
	// Claude starts at the end of the conversation, Codex at its last message.
	want := map[store.Harness]string{store.HarnessClaude: "(current)", store.HarnessCodex: "then say ok"}[kind]
	if !ok || !rewind.Shows(marked.Text, want) && marked.Text != want {
		t.Errorf("going back reads %+v, %t", marked, ok)
	}
	if kind == store.HarnessCodex {
		if !strings.Contains(strings.Join(screen("rewind-hint").Rows(), "\n"), rewind.Hint) {
			t.Error("the hint of the first Escape is not found")
		}
		at := screen("rewind-left")
		marked, ok = rewind.Marked(at.Rows(), harness.InverseOnly(at.Styled))
		if !ok || !rewind.Shows(marked.Text, "count from 1 to 400, one number per line") {
			t.Errorf("one message back reads %+v, %t", marked, ok)
		}
	} else {
		at := screen("rewind-up")
		marked, ok = rewind.Marked(at.Rows(), harness.InverseOnly(at.Styled))
		if !ok || marked.Text != "count from 1 to 400, one number per line" || marked.Later != 2 {
			t.Errorf("two messages back reads %+v, %t", marked, ok)
		}
		choice, ok := rewind.Choice(screen("rewind-choice").Rows())
		if !ok || !choice.Conversation || choice.Text != "count from 1 to 400, one number per line" {
			t.Errorf("what to restore reads %+v, %t", choice, ok)
		}
	}
	for _, name := range []string{"idle", "after", "model"} {
		other := screen(name)
		if _, ok := rewind.Marked(other.Rows(), harness.InverseOnly(other.Styled)); ok {
			t.Errorf("%s: taken for going back", name)
		}
		if rewind.Titled != nil && rewind.Titled(other.Rows()) {
			t.Errorf("%s: has the title of going back", name)
		}
	}
}

func testPlan(t *testing.T, kind store.Harness, screen func(string) harness.Screen) {
	t.Helper()
	names := []string{"plan"}
	if kind == store.HarnessClaude {
		names = []string{"plan", "plan-tall"}
	}
	for _, name := range names {
		rows, no := dialogIn(screen(name))
		if hold, err := toldHold(rows, nil); no != "" || err != nil || hold != HoldPlan {
			t.Errorf("%s: %q, %q, %v", name, no, hold, err)
		}
		p, ok := readPlanPage(screen(name))
		if !ok || len(p.choices) != 3 || p.cursor != 1 {
			t.Fatalf("%s: %t %+v", name, ok, p)
		}
		text := strings.Join(p.shown, "\n")
		if !strings.Contains(text, "empty file") {
			t.Errorf("%s: the plan reads %q", name, text)
		}
	}
	rows, no := dialogIn(screen("plan-small"))
	if hold, err := toldHold(rows, nil); no != "" || err != nil || hold != HoldPlan {
		t.Errorf("plan-small: %q, %q, %v", no, hold, err)
	}
}

// A plan that is longer than the window has its beginning in the scrollback on the normal screen. The
// dialog is known then by the file that it names and the words in sight.
func TestPlanWhoseBeginningScrolledOff(t *testing.T) {
	recorded := recordedScreens(t, "agent_mode_screens.txt")
	const file = "/h/.claude/plans/plan-a-file-00000000-0000-4000-8000-000000000000.md"
	text := "Context: you asked for an empty file named b. Change: create /work/shop/b, leaving it untouched if it already " +
		"exists: touch /work/shop/b. Verification: wc -c /work/shop/b reports 0 for a newly created file."
	// The same dialog in windows of 24 rows and of 16, below which the rest has no room.
	tall := recorded["claude-normal-plan"]
	rows := strings.Split(tall.Styled, "\n")
	ask := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, claudePlanAsks) })
	cut := harness.Screen{Styled: strings.Join(rows[ask-7:], "\n")}
	for name, view := range map[string]harness.Screen{"a window of 24 rows": cut, "a window of 16": recorded["claude-normal-plan-small"]} {
		p, ok := readPlanPage(view)
		if !ok || len(p.choices) != 3 || p.clipped || p.cursor != 1 || p.own != 3 {
			t.Fatalf("%s: %t %+v", name, ok, p)
		}
		if strings.Contains(p.choices[2].label, "more lines") {
			t.Errorf("%s: the footer is in a choice: %q", name, p.choices[2].label)
		}
		if !p.shows(text, file) {
			t.Errorf("%s: the plan is not known: %+v", name, p)
		}
		if p.shows(text, "/h/.claude/plans/another.md") || p.shows("# Another plan", file) {
			t.Errorf("%s: another plan is taken for it", name)
		}
	}
	// What the messages say below it, or a box, means that the dialog is gone.
	for name, below := range map[string]string{"a message box": "\n────────\n❯ \n────────", "more output": "\n● Done\n"} {
		if _, ok := readPlanPage(harness.Screen{Styled: cut.Styled + below}); ok {
			t.Errorf("%s below it: read", name)
		}
	}
}

// On the normal screen the line of the keys follows the transcript at once, with no message box.
func TestCodexGoesBackOnTheNormalScreen(t *testing.T) {
	rewind := harness.RewindOf(store.HarnessCodex)
	read := func(v harness.Screen) (harness.Marked, bool) {
		return rewind.Marked(v.Rows(), harness.InverseOnly(v.Styled))
	}
	footer := "  \x1b[38;5;75mBrowsing transcript\x1b[39m · ↑↓/jk scroll · ↵ rewind · esc back"
	footer = strings.TrimPrefix(footer, "  ")
	// A message that is higher than the window: what is marked goes on to the line of the keys.
	rows := strings.Split(recordedScreens(t, "rewind_screens.txt")["x45t-1"].Styled, "\n")
	end := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, "note 6 of a long message") })
	tall := harness.Screen{Styled: strings.Join(append(slices.Clone(rows[:end+1]), footer), "\n")}
	whole := "Reply with just: tall\nnote 1 of a long message\nnote 2 of a long message\nnote 3 of a long message\n" +
		"note 4 of a long message\nnote 5 of a long message\nnote 6 of a long message\nnote 7 of a long message"
	if marked, ok := read(tall); !ok || !rewind.Shows(marked.Text, whole) {
		t.Errorf("a message that is higher than the window reads %+v, %t", marked, ok)
	}
	// What a message says about the keys is not the line of the keys.
	quoted := harness.Screen{Styled: "\x1b[7mhello\x1b[0m\n" + footer + "\n\n› Ask Codex to do anything\n  status"}
	if marked, ok := read(quoted); ok {
		t.Errorf("a quoted line of keys reads %+v", marked)
	}
}
