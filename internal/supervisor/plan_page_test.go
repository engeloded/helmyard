package supervisor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
)

const (
	longPlanFile  = "/h/.claude/plans/write-a-plan-for-bubbly-fox-of-d5ea9fc3-299c-4d7c-9239-81828db8513b.md"
	shortPlanFile = "/h/.claude/plans/write-a-plan-of-floofy-crown-of-51433743-d4a0-45cc-a1c2-ba3891dbef56.md"
)

func recordedPlan(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "plan_"+name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The screens are those of Claude 2.1.358 and Codex 0.180.0, in panes of many sizes.
func TestReadPlanPage(t *testing.T) {
	claude := []planChoice{{label: "Yes, and switch to BYPASS PERMISSIONS (no further prompts) for this session"}, {label: "Yes, manually approve edits"}, {label: ownPlanWords}}
	codex := []planChoice{{"Yes, implement this plan", "Switch to Default and start coding"}, {"Yes, clear context and implement", "Start a fresh thread (current context: 2% used)"}, {"No, stay in Plan mode", "Continue planning with the model"}}
	narrow := []planChoice{{label: codex[0].label}, {label: codex[1].label}, {label: codex[2].label}}
	texts := map[string]string{"claude_long": longPlanFile, "claude_second": longPlanFile, "claude_short": shortPlanFile, "codex_long": "", "codex_short": ""}
	screens := recordedScreens(t, "plan_screens.txt")
	for name, tc := range map[string]struct {
		plan    string
		choices []planChoice
		cursor  int
		draft   string
	}{
		"plan-120x45":    {"claude_long", claude, 1, ""},
		"plan-80x24":     {"claude_long", claude, 1, ""},
		"plan-45x30":     {"claude_long", claude, 1, ""},
		"plan-45x15":     {"claude_long", claude, 1, ""}, // no row of the plan is in sight, and not all of the last line
		"plan-own-empty": {"claude_long", claude, 3, ""},
		"plan-own-text":  {"claude_long", claude, 3, "Use SQLite in place of the JSON file, and say in the plan why, with one short reason for each of the choices that you made here."},
		"plan-second":    {"claude_second", claude, 1, ""},
		"plan-short":     {"claude_short", claude, 1, ""},
		"cplan-120x45":   {"codex_long", codex, 1, ""},
		"cplan-45x30":    {"codex_long", narrow, 1, ""},
		"cplan-short":    {"codex_short", codex, 1, ""},
	} {
		t.Run(name, func(t *testing.T) {
			view, ok := screens[name]
			if !ok {
				t.Fatal("no such screen")
			}
			p, ok := readPlanPage(view)
			if !ok || !slices.Equal(p.choices, tc.choices) || p.cursor != tc.cursor || p.draft != tc.draft {
				t.Fatalf("read %t, %+v", ok, p)
			}
			if (p.own == 3) != strings.HasPrefix(tc.plan, "claude") {
				t.Errorf("own = %d", p.own)
			}
			for other, file := range texts {
				same := other == tc.plan || name == "plan-45x15" && file == longPlanFile
				if got := p.shows(recordedPlan(t, other), file); got != same {
					t.Errorf("shows %s: %t", other, got)
				}
			}
		})
	}
	if len(screens) != 11+20+3 {
		t.Errorf("%d screens", len(screens))
	}
}

// In a window of few rows, which someone has open, Claude leaves out some of its choices. The plan's
// file is named there all the same.
func TestReadPlanPageWithChoicesLeftOut(t *testing.T) {
	const file = "/h/.claude/plans/optimized-gliding-toast-of-750f1e80-fe77-4b09-9679-517a8d157709.md"
	screens, text := recordedScreens(t, "plan_screens.txt"), recordedPlan(t, "claude_dummy")
	for _, size := range []string{"47x14", "47x11", "120x13"} {
		p, ok := readPlanPage(screens["clipped-"+size])
		if !ok || !p.clipped {
			t.Errorf("%s: read %t, %+v", size, ok, p)
			continue
		}
		if !p.shows(text, file) || p.shows(text, longPlanFile) {
			t.Errorf("%s: it is not known by its file", size)
		}
		if size != "47x11" && p.shows("# Another plan", file) {
			t.Errorf("%s: it is not known by its words", size)
		}
	}
	for name, view := range screens {
		if p, ok := readPlanPage(view); ok && p.clipped != strings.HasPrefix(name, "clipped-") {
			t.Errorf("%s: clipped = %t", name, p.clipped)
		}
	}
}

// The cursor can stand on the last choice in sight, where the arrow would be.
func TestReadPlanPageWithoutTheLineForWords(t *testing.T) {
	view := recordedScreens(t, "plan_screens.txt")["clipped-47x14"]
	first, second := strings.Replace(view.Styled, "❯", " ", 1), "↓"
	view.Styled = strings.Replace(first, second+"\x1b[39m \x1b[38;5;248m2.", "❯\x1b[39m \x1b[38;5;248m2.", 1)
	if p, ok := readPlanPage(view); !ok || p.cursor != 2 || !p.clipped {
		t.Errorf("read %t, %+v", ok, p)
	}
}

func TestReadPlanPageKnowsNothingElse(t *testing.T) {
	rows := recordedScreens(t, "plan_screens.txt")["plan-80x24"].Rows()
	good := strings.Join(rows, "\n")
	if _, ok := readPlanPage(harness.Screen{Styled: good + "\n──────── the name ─\n"}); !ok {
		t.Error("not with a name below it")
	}
	// Without its top the dialog is known by how it ends, also above a name that is cut off.
	asks := slices.IndexFunc(rows, func(row string) bool { return strings.TrimSpace(row) == claudePlanAsks })
	rule := asks
	for !strings.HasPrefix(strings.TrimSpace(rows[rule]), harness.Rule) {
		rule--
	}
	noTop := strings.Join(rows[rule:], "\n")
	if _, ok := readPlanPage(harness.Screen{Styled: noTop + "\n a-name-too-long-for-the-screen… ─\n"}); !ok {
		t.Error("not with a cut name below it")
	}
	for name, screen := range map[string]string{
		"something below it":     good + "\n────────\n❯ \n────────",
		"a choice out of sight":  strings.Replace(good, "1. Yes", "Yes", 1),
		"no cursor":              strings.Replace(good, "❯", " ", 1),
		"the end is missing":     good[:strings.Index(good, "ctrl+g")],
		"another question":       strings.Replace(good, claudePlanAsks, "Leave?", 1),
		"quoted in the messages": "● It says:\n  " + codexPlanAsks + "\n\n────────\n❯ \n────────",
		"nothing":                "",
	} {
		if _, ok := readPlanPage(harness.Screen{Styled: screen}); ok {
			t.Errorf("%s: read", name)
		}
	}
	for file, screens := range map[string]int{"screens.txt": 1, "subagent_screens.txt": 9} {
		all := recordedScreens(t, file)
		if len(all) < screens {
			t.Errorf("%s has %d", file, len(all))
		}
		for name, view := range all {
			if _, ok := readPlanPage(view); ok != strings.HasPrefix(name, "claude-plan") {
				t.Errorf("%s %s: read %t", file, name, ok)
			}
		}
	}
}

// Codex draws tables, code, links, tasks and diagrams in its own way, for each width.
func TestCodexPlanIsKnownByItsEnd(t *testing.T) {
	screens, plans := recordedScreens(t, "plan_screens.txt"), []string{"table", "script", "later", "diagram", "mixed", "long", "short"}
	read := func(t *testing.T, name string) planPage {
		t.Helper()
		p, ok := readPlanPage(screens[name])
		if !ok {
			t.Fatalf("%s: not read", name)
		}
		return p
	}
	for _, plan := range plans[:5] {
		for _, size := range []string{"200x50", "120x45", "80x45", "45x40"} {
			page := read(t, "codex-"+plan+"-"+size)
			for _, other := range plans {
				if got := page.shows(recordedPlan(t, "codex_"+other), ""); got != (other == plan) {
					t.Errorf("%s %s shows %s: %t", plan, size, other, got)
				}
			}
		}
	}

	// Another plan with the same end.
	for name, tc := range map[string]struct{ screen, plan, old, new string }{
		"a word in a table":         {"codex-table-120x45", "table", "nobody", "somebody"},
		"a word above the table":    {"codex-table-120x45", "table", "deep one", "deep three"},
		"a row more in the table":   {"codex-table-120x45", "table", "| Claim |", "| Test | none | It is late |\n| Claim |"},
		"a character":               {"codex-script-120x45", "script", "添加", "删除"},
		"an option of a command":    {"codex-script-120x45", "script", "maxfail=1", "maxfail=2"},
		"a line less at its start":  {"codex-later-120x45", "later", "# Small\n", ""},
		"a line more at its start":  {"codex-later-120x45", "later", "# Small", "Drop the table\n\n# Small"},
		"a line more in the middle": {"codex-later-120x45", "later", "---", "Drop the table"},
		"words in another order":    {"cplan-120x45", "codex_long", "add items with optional", "add optional items with"},
		"a link to elsewhere":       {"codex-mixed-120x45", "mixed", "docs/dev.md", "docs/ops.md"},
	} {
		t.Run(name, func(t *testing.T) {
			text := recordedPlan(t, "codex_"+strings.TrimPrefix(tc.plan, "codex_"))
			other := strings.Replace(text, tc.old, tc.new, 1)
			page := read(t, tc.screen)
			if other == text || !page.shows(text, "") {
				t.Fatal("the plan itself is not shown")
			}
			if page.shows(other, "") {
				t.Error("shows the other plan")
			}
		})
	}

	// So little of a long plan is no proof.
	page := planPage{codex: true, cut: true}
	page.shown = []string{"  npm test"}
	if page.shows("# Pay once\n\nWrite it.\n\nnpm test", "") {
		t.Error("the last row alone counts")
	}
	page.cut = false
	if !page.shows("npm test", "") {
		t.Error("a plan of one line is not known")
	}
}
