package supervisor

import (
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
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
