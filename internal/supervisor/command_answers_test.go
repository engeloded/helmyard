package supervisor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestPageWithoutAMessageBox(t *testing.T) {
	screens := recordedScreens(t, "command_screens.txt")
	for name, words := range map[string]string{"claude-page-status": "System diagnostics", "claude-page-mobile": "▀▀▀", "claude-page-keybindings": "keybindings.json"} {
		if page := strings.Join(pageIn(screens[name]), "\n"); !strings.Contains(page, words) {
			t.Errorf("%s: %q", name, page)
		}
	}
	for _, file := range []string{"command_screens.txt", "screens.txt", "dialog_screens.txt", "subagent_screens.txt"} {
		for name, view := range recordedScreens(t, file) {
			if _, no := dialogIn(view); (no == "" || boxShown(view) || elsewhere(view) != "") && pageIn(view) != nil {
				t.Errorf("%s is a page too", name)
			}
		}
	}
	if pageIn(harness.Screen{Styled: "\n  \n"}) != nil {
		t.Error("an empty screen is a page")
	}
}

func boxBelow(rows ...string) harness.Screen {
	rows = append(slices.Clone(rows), "", "────────────────────────", "› ", "────────────────────────", "  GPT-6.2 Sol low · ~")
	return harness.Screen{Styled: strings.Join(rows, "\n"), CursorX: 2, CursorY: len(rows) - 3}
}

func TestWhatACommandSaysOnTheScreen(t *testing.T) {
	box, now := boxBelow, time.Now()
	for name, tc := range map[string]struct {
		shown harness.Screen
		want  string
		cut   bool
	}{
		"nothing yet":                 {box("• one", "• two", "• three"), "", false},
		"below what was there":        {box("• one", "• two", "• three", "", "/pwd", "• /home/me"), "/pwd\n• /home/me", false},
		"the first rows are gone":     {box("• three", "", "/pwd", "• /home/me"), "/pwd\n• /home/me", false},
		"longer than the screen":      {box("  • docs: connected", "  • mail: failed"), "  • docs: connected\n  • mail: failed", true},
		"while a dialog is there":     {harness.Screen{Styled: "  Pick\n\n› 1. Yes\n  2. No"}, "", false},
		"while somebody scrolls back": {harness.Screen{Styled: box("• x").Styled, Scrolled: true}, "", false},
		"another command after it":    {box("• three", "/pwd", "• /home/me", "", "/status", "• ok"), "", false},
		"the agent works":             {box("• three", "", "• Working (3s • esc to interrupt)"), "", false},
		"a message after it":          {box("• three", "/pwd", "• /home/me", "", "› Fix it"), "", false},
	} {
		var said commandAnswers
		said.begin("a", "/pwd\nnow", "log 1", box("• one", "• two", "• three"), now, nil)
		got := said.since("a", "log 1", tc.shown, now)
		if (got == nil) != (tc.want == "") || got != nil && (got.Text != tc.want || got.Cut != tc.cut || got.Command != "/pwd" || got.Run == "") {
			t.Errorf("%s: %+v, want %q", name, got, tc.want)
		}
		if said.since("b", "log 1", tc.shown, now) != nil {
			t.Errorf("%s: another session has it too", name)
		}
	}
	screen := recordedScreens(t, "command_screens.txt")["codex-said-mcp"]
	rows := screen.Rows()
	var said commandAnswers
	said.begin("a", "/mcp", "", boxBelow(rows[:slices.Index(rows, "/mcp")]...), now, nil)
	if got := said.since("a", "", screen, now); got == nil || !strings.Contains(got.Text, "codex_tui: connected (13 tools)") {
		t.Errorf("/mcp of Codex: %+v", got)
	}
}

func TestAnAnswerIsOnlyWhatTheCommandWrote(t *testing.T) {
	before, start := boxBelow("• one"), time.Now()
	half, whole := boxBelow("• one", "", "• docs: connected"), boxBelow("• one", "", "• docs: connected", "• mail: failed")
	type look struct {
		after   time.Duration
		written string
		shown   harness.Screen
		want    string
	}
	all := "• docs: connected\n• mail: failed"
	asks, blinks, asking := boxBelow("• one", "", "• Loading MCP inventory…"), boxBelow("• one", "", "◦ Loading MCP inventory…"), "• Loading MCP inventory…"
	warned := boxBelow("• one", "", "• Loading MCP inventory…", "", "⚠ slow")
	for name, looks := range map[string][]look{
		"it comes in parts":                             {{2 * time.Second, "log 1", half, "• docs: connected"}, {4 * time.Second, "log 1", whole, all}},
		"a turn begins":                                 {{2 * time.Second, "log 1", whole, all}, {4 * time.Second, "log 2", whole, ""}, {6 * time.Second, "log 1", whole, ""}},
		"a new conversation":                            {{2 * time.Second, "", whole, ""}},
		"something else comes later":                    {{2 * time.Second, "log 1", whole, all}, {8 * time.Second, "log 1", whole, all}, {10 * time.Second, "log 1", boxBelow("• docs: connected", "• mail: failed", "• Fast mode on"), all}},
		"it waits for a slow server":                    {{2 * time.Second, "log 1", asks, asking}, {8 * time.Second, "log 1", blinks, asking}, {14 * time.Second, "log 1", asks, asking}, {30 * time.Second, "log 1", asks, asking}, {70 * time.Second, "log 1", whole, all}, {76 * time.Second, "log 1", whole, all}, {80 * time.Second, "log 1", boxBelow("• docs: connected", "• mail: failed", "• Fast mode on"), all}},
		"the answer comes long after the line has gone": {{2 * time.Second, "log 1", asks, asking}, {4 * time.Second, "log 1", before, ""}, {10 * time.Second, "log 1", before, ""}, {16 * time.Second, "log 1", whole, all}},
		"a row below the line":                          {{2 * time.Second, "log 1", warned, asking + "\n\n⚠ slow"}, {9 * time.Second, "log 1", warned, asking + "\n\n⚠ slow"}, {15 * time.Second, "log 1", boxBelow("• one", "", "⚠ slow", "", "/mcp", "", "• docs: connected", "• mail: failed"), "/mcp\n\n" + all}},
		"nobody looked while it loaded":                 {{2 * time.Second, "log 1", asks, asking}, {time.Minute, "log 1", whole, all}},
		"a turn began while it loaded":                  {{2 * time.Second, "log 1", asks, asking}, {time.Minute, "log 2", whole, ""}},
		"a command came while it loaded":                {{2 * time.Second, "log 1", asks, asking}, {time.Minute, "log 1", boxBelow("• one", "", "• docs: connected", "", "/ps", "• none"), ""}},
		"it was typed again while it loaded":            {{2 * time.Second, "log 1", asks, asking}, {time.Minute, "log 1", boxBelow("• one", "", "/mcp", "", "• docs: failed", "", "/mcp", "", "• docs: connected", "• mail: failed"), "/mcp\n\n" + all}},
		"it cannot be told from an older one":           {{2 * time.Second, "log 1", asks, asking}, {14 * time.Second, "log 1", boxBelow("  its end", "", "/mcp", "", "• docs: failed", "", "• mail: failed"), ""}},
		"another command and then the same again":       {{2 * time.Second, "log 1", asks, asking}, {14 * time.Second, "log 1", boxBelow("• one", "", "/ps", "• none", "", "/mcp", "", "• docs: connected"), ""}},
		"it fills the screen":                           {{2 * time.Second, "log 1", asks, asking}, {14 * time.Second, "log 1", boxBelow("• docs: connected", "• mail: failed"), all}},
		"nobody looked for long":                        {{time.Minute, "log 1", whole, ""}, {time.Minute + time.Second, "log 1", whole, ""}},
		"nobody looked after the end":                   {{2 * time.Second, "log 1", whole, all}, {8 * time.Second, "log 1", whole, all}, {time.Hour, "log 1", whole, all}},
		"nobody looked before the end":                  {{2 * time.Second, "log 1", half, "• docs: connected"}, {time.Hour, "log 1", whole, ""}},
	} {
		var said commandAnswers
		said.begin("a", "/mcp", "log 1", before, start, harness.RulesOf(store.HarnessCodex).Loading)
		for _, l := range looks {
			text := ""
			if got := said.since("a", l.written, l.shown, start.Add(l.after)); got != nil {
				text = got.Text
			}
			if text != l.want {
				t.Errorf("%s, after %s: %q, want %q", name, l.after, text, l.want)
			}
		}
	}
	var said commandAnswers
	runs := map[string]bool{}
	for i := range 2 { // the same command with the same answer
		now := start.Add(time.Duration(i) * time.Second)
		said.begin("a", "/mcp", "log 1", before, now, nil)
		runs[said.since("a", "log 1", whole, now).Run] = true
	}
	if len(runs) != 2 {
		t.Error("two runs of a command cannot be told apart")
	}
	said.forget("a")
	if said.since("a", "log 1", whole, start) != nil {
		t.Error("it is still there after the next message")
	}
}

// Codex keeps the last message in the first row once the conversation is higher than the screen.
func TestAnswerBelowThePinnedMessage(t *testing.T) {
	var said commandAnswers
	now := time.Now()
	box := func(rows ...string) harness.Screen {
		rule := strings.Repeat("─", 43)
		return harness.Screen{Styled: strings.Join(append(rows, "", rule, "› Ask Codex to do anything", rule), "\n"), CursorX: 2, CursorY: len(rows) + 2}
	}
	said.begin("a", "/mcp", "log 1", box("  the banner", "", "› hello", "", "■ no", "model here"), now, nil)
	got := said.since("a", "log 1", box("› hello", "", "model here", "", "/mcp", "", "  • docs: connected (3 tools)"), now.Add(time.Second))
	if got == nil || got.Cut || !strings.Contains(got.Text, "docs") || strings.Contains(got.Text, "hello") {
		t.Fatalf("%+v", got)
	}
	// The same command again, with nothing new on the screen but its answer.
	again := box("› hello", "", "/mcp", "", "  • docs: connected (3 tools)")
	said.begin("a", "/mcp", "log 1", again, now, nil)
	if got = said.since("a", "log 1", box("› hello", "", "  • docs: connected (3 tools)", "", "/mcp", "", "  • docs: connected (3 tools)"), now.Add(time.Second)); got == nil || got.Text != "/mcp\n\n  • docs: connected (3 tools)" {
		t.Fatalf("again: %+v", got)
	}
}
