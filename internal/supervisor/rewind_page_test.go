package supervisor

import (
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// The screens are of Claude 2.1.358 and Codex 0.180.0.
func TestRecordedRewinds(t *testing.T) {
	const three = "Reply with just: three\nsecond line of it\nfourth line, which is a good deal longer than the others so that it does not fit into one row of a pane that is 120 wide, nor one of 45"
	tall := "Reply with just: tall"
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		tall += "\nnote " + n + " of a long message"
	}
	marks := map[string]harness.Marked{
		"c120-0": {Text: "(current)"}, "c120-3": {Text: "Reply with just: two", Later: 3}, "c120-5": {Text: "Reply with just: ok", Later: 5},
		"c80-2": {Text: "Reply with just: three…", Later: 2}, "c45-1": {Text: "Reply with just: ok", Later: 1}, "c45-2": {Text: "Reply with just: three…", Later: 2},
		"c45t-3": {Text: "Use your Write tool to make f.txt …", Later: 3}, "c100-kinds": {Text: "(current)"}, "c100-compact": {Text: "(current)"},
		// Sessions with a name have a line with it below the list and the page.
		"c120n-list": {Text: "(current)"}, "c45n-list": {Text: "(current)"}, "c45long-list": {Text: "(current)"},
		"x120-1": {Text: "Reply with just: ok", Later: -1}, "x120-2": {Text: three, Later: -1}, "x80-1": {Text: "Reply with just: ok", Later: -1}, "x80-2": {Text: three, Later: -1},
		"x45-1": {Text: "Reply with just: ok", Later: -1}, "x45-2": {Text: three + "…", Later: -1}, "x45t-1": {Text: tall + "…", Later: -1}, "x100t-1": {Later: -1}, "x-photo": {Text: "[Image #1]  Which color? One word", Later: -1},
		"x45x24-cut":   {Text: "wraps, and it ends with third.", Later: -1, Cut: true},
		"x45x24-whole": {Text: "The second message is long enough to need more than one line on a phone, so that it wraps, and it ends with second.", Later: -1},
		"x80x24-cut":   {Text: "needs three rows of its own, and on a phone more than that. Such a message is nothing special at all, and it ends with sixth.", Later: -1, Cut: true},
		"x60x20-whole": {Text: "The sixth message is longer still, so that on a screen of eighty columns it needs three rows of its own, and on a phone more than that. Such a message is nothing special at all, and it ends with sixth.", Later: -1},
	}
	choices := map[string]harness.RewindChoice{
		"c120-page":  {Text: "Reply with just: three\nsecond line of it\n…", Line: "Restore conversation", Conversation: true},
		"c45-page":   {Text: "Reply with just: two", Line: "Restore conversation", Conversation: true},
		"c120n-page": {Text: "Reply with just: yes", Line: "Restore conversation", Conversation: true},
		"c45n-page":  {Text: "Reply with just: yes", Line: "Restore conversation", Conversation: true},
		"c45t-page":  {Text: "Which exact replies did I ask you for\nso far? List them, nothing else", Line: "Restore code and conversation"},
		"c45t-page2": {Text: "Which exact replies did I ask you for\nso far? List them, nothing else", Line: "Restore conversation", Conversation: true},
	}
	screens := recordedScreens(t, "rewind_screens.txt")
	if len(screens) != 33 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, view := range screens {
		rw := harness.RewindOf(store.HarnessClaude)
		if name[0] == 'x' {
			rw = harness.RewindOf(store.HarnessCodex)
		}
		rows := view.Rows()
		got, ok := rw.Marked(rows, harness.InverseOnly(view.Styled))
		want, wanted := marks[name]
		if name == "x100t-1" {
			got.Text, got.Later = "", -1 // it has all 41 rows
		}
		if ok != wanted || harness.Bare(got.Text) != harness.Bare(want.Text) || got.Later != want.Later || got.Cut != want.Cut {
			t.Errorf("%s: marked %+v %v, want %+v %v", name, got, ok, want, wanted)
		}
		if rw.Titled != nil {
			_, inList := marks[name]
			_, onPage := choices[name]
			// A low screen has scrolled the title of the page away.
			if titled := rw.Titled(rows); titled != inList && !onPage {
				t.Errorf("%s: titled %v", name, titled)
			}
		}
		if rw.Choice != nil {
			got, ok := rw.Choice(rows)
			want, wanted := choices[name]
			if ok != wanted || got != want {
				t.Errorf("%s: choice %+v %v, want %+v %v", name, got, ok, want, wanted)
			}
		}
		if hint := rw.Hint != "" && strings.Contains(strings.Join(rows, "\n"), rw.Hint); hint != (name == "x120-esc") {
			t.Errorf("%s: hint %v", name, hint)
		}
	}
}

// In a session with a name, the line below a dialog is none above it.
func TestRecordedDialogsOfNamedSessions(t *testing.T) {
	screens := recordedScreens(t, "named_dialog_screens.txt")
	if len(screens) != 2 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, view := range screens {
		view.CursorHidden, view.Cols = true, 45
		if rows, no := dialogIn(view); no != "" || !slices.ContainsFunc(dialogPart(rows), chosenRow.MatchString) {
			t.Errorf("%s: dialog %q", name, no)
		}
		if _, options, framed, ok := harness.ReadActiveScreenChoice(view); !ok || !framed || !options.Cancel {
			t.Errorf("%s: choice %+v %v %v", name, options, framed, ok)
		}
	}
	// A held message has the same frame. Its words here are made up.
	rule := strings.Repeat("─", 45)
	held := harness.Screen{Styled: rule + "\n  " + harness.HeldMessageTitle + "\n\n  ❯ Deny — drop it\n" + strings.Repeat("─", 32) + " probe-name ─"}
	if !harness.ShowsHeldMessage(held) {
		t.Error("held message not seen")
	}
}
