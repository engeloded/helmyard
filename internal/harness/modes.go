package harness

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/store"
)

// Modes is how an agent's program changes what it may do without asking, in one session only. It
// is zero for a program without any. An agent has either a key or a menu for it.
type Modes struct {
	// Offered are those that the agent can change to, from the one that asks the most.
	Offered []store.PermissionMode
	// Key goes on to the next mode.
	Key string
	// Cycle is the order of the native mode key, including any optional modes it could visit.
	Cycle []store.PermissionMode
	// Now is the mode that the screen tells while the message box is there. With a menu that is only
	// what the agent was last asked for, and "" when that is not in sight.
	Now func(rows []string) store.PermissionMode
	// Command opens the menu. Menu returns what is on the screen of it, or of what it asks after a
	// choice, nil when neither is there. It can stand over the message box.
	Command string
	Menu    func(rows []string) []string
	// Current is the mode that the menu marks as the one that counts.
	Current func(rows []string) store.PermissionMode
	// NextKey is as in Models.
	NextKey func(rows []string, want store.PermissionMode) (key string, chooses bool)
	// Chosen reports that the agent says that it took the choice.
	Chosen func(rows []string, want store.PermissionMode) bool
}

// ModesOf is how the agent of a session changes its mode. argv is the command line it runs with,
// since Claude goes to its most permissive mode only when it was started for that.
func ModesOf(h store.Harness, argv []string) Modes {
	switch h {
	case store.HarnessClaude:
		offered := []store.PermissionMode{store.PermissionAsk, store.PermissionPlan, store.PermissionAcceptEdits, store.PermissionAuto}
		if claudeCanBypass(argv) {
			offered = append(offered, store.PermissionYolo)
		}
		cycle := []store.PermissionMode{store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionPlan}
		if claudeCanBypass(argv) {
			cycle = append(cycle, store.PermissionYolo)
		}
		cycle = append(cycle, store.PermissionAuto)
		return Modes{Offered: offered, Key: "BTab", Cycle: cycle, Now: claudeModeNow}
	case store.HarnessCodex:
		return Modes{
			Offered: []store.PermissionMode{store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionAuto, store.PermissionYolo},
			Now:     codexModeAsked, Command: "/permissions", Menu: codexModeMenu, Current: codexModeNow, NextKey: codexModeKey, Chosen: codexModeChosen,
		}
	default:
		return Modes{}
	}
}

// CanCycleWhileWorking checks the whole route before pressing a key. Optional modes the agent
// skips still count in the check. No intermediate mode may grant more than either endpoint.
func (m Modes) CanCycleWhileWorking(start, now, want store.PermissionMode) bool {
	at := slices.Index(m.Cycle, now)
	if at < 0 || !slices.Contains(m.Cycle, want) {
		return false
	}
	for step := 1; step <= len(m.Cycle); step++ {
		next := m.Cycle[(at+step)%len(m.Cycle)]
		if next == want {
			return true
		}
		if AsksLess(start, next) && AsksLess(want, next) {
			return false
		}
	}
	return false
}

// AsksLess reports that an agent does more without asking after the change. From a mode that is not
// known every one does that asks for less than all.
func AsksLess(from, to store.PermissionMode) bool { return freedom(to) > freedom(from) }

func freedom(mode store.PermissionMode) int {
	return slices.Index([]store.PermissionMode{store.PermissionAcceptEdits, store.PermissionAuto, store.PermissionYolo}, mode)
}

func claudeCanBypass(argv []string) bool {
	for i, arg := range argv {
		switch arg {
		case "--":
			return false // the prompt comes next
		case "--dangerously-skip-permissions", claudeMayBypass, "--permission-mode=bypassPermissions":
			return true
		case "--permission-mode":
			if i+1 < len(argv) && argv[i+1] == "bypassPermissions" {
				return true
			}
		}
	}
	return false
}

func claudeModeNow(rows []string) store.PermissionMode {
	return claudeModeNamed(claudeShown(rows).Now.Mode)
}

func claudeModeNamed(words string) store.PermissionMode {
	switch words {
	case claudeModes["default"]:
		return store.PermissionAsk
	case claudeModes["plan"]:
		return store.PermissionPlan
	case claudeModes["acceptEdits"]:
		return store.PermissionAcceptEdits
	case claudeModes["auto"]:
		return store.PermissionAuto
	case claudeModes["bypassPermissions"]:
		return store.PermissionYolo
	}
	return ""
}

// ModeBegun is the mode that a command line made by LaunchArgv or ResumeArgv begins with, "" when it
// names none.
func ModeBegun(h store.Harness, argv []string) (mode store.PermissionMode) {
	flags := map[string]store.PermissionMode{
		"--dangerously-skip-permissions": store.PermissionYolo, "--permission-mode default": store.PermissionAsk,
		"--permission-mode acceptEdits": store.PermissionAcceptEdits, "--permission-mode plan": store.PermissionPlan, "--permission-mode auto": store.PermissionAuto,
	}
	if h == store.HarnessCodex {
		flags = map[string]store.PermissionMode{
			"--dangerously-bypass-approvals-and-sandbox": store.PermissionYolo, "--approve-for-me": store.PermissionAuto,
			"--sandbox read-only": store.PermissionAsk, "--sandbox workspace-write": store.PermissionAcceptEdits,
		}
	}
	for i, arg := range argv {
		if arg == "--" {
			break // the prompt comes next
		}
		if found, ok := flags[arg]; ok {
			mode = found
		} else if i+1 < len(argv) {
			mode = cmp.Or(flags[arg+" "+argv[i+1]], mode)
		}
	}
	return mode
}

// ModeSaid is the mode that a Setup has in plain words, "" for one that no session is started with.
func ModeSaid(h store.Harness, words string) store.PermissionMode {
	if h == store.HarnessClaude {
		return claudeModeNamed(words)
	}
	for _, p := range codexPresets {
		if words == CodexMode(p.sandbox, p.approval, p.reviewer) {
			return p.mode
		}
	}
	return ""
}

const (
	codexModeTitle = "Update Model Permissions"
	codexModeSaid  = "• Permission selection requested: "
)

// codexPresets are the lines of Codex's menu, with what each comes to in its files.
var codexPresets = []struct {
	mode                        store.PermissionMode
	label                       string
	sandbox, approval, reviewer string
}{
	{store.PermissionAsk, "Read Only", "read-only", "on-request", "user"},
	{store.PermissionAcceptEdits, "Ask for approval", "workspace-write", "on-request", "user"},
	{store.PermissionAuto, "Approve for me", "workspace-write", "on-request", "auto_review"},
	{store.PermissionYolo, "Full Access", "danger-full-access", "never", "user"},
}

func codexPreset(mode store.PermissionMode) string {
	for _, p := range codexPresets {
		if p.mode == mode {
			return p.label
		}
	}
	return ""
}

var (
	codexCurrentRow = regexp.MustCompile(`^[\s›]*\d+\. (\S.*?) \(current\)(?:\s|$)`)
	// Codex asks once more before full access. That stands in the middle of the conversation, whose
	// text can go on at both sides.
	codexFullTitle = regexp.MustCompile(`(?:^|\s)Enable full access\?(?:\s|$)`)
	codexFullRow   = regexp.MustCompile(`› ([12])\. (Yes, continue anyway|Cancel)(?:\s|$)`)
)

func codexModeMenu(rows []string) []string {
	if page := codexFullPage(rows); page != nil {
		return page
	}
	return below(rows, codexModeTitle)
}

func codexFullPage(rows []string) []string {
	for i, row := range slices.Backward(rows) {
		if codexFullTitle.MatchString(row) {
			return rows[i:]
		}
	}
	return nil
}

func codexModeNow(rows []string) store.PermissionMode {
	for _, row := range below(rows, codexModeTitle) {
		m := codexCurrentRow.FindStringSubmatch(row)
		for _, p := range codexPresets {
			if m != nil && m[1] == p.label {
				return p.mode
			}
		}
	}
	return ""
}

func codexModeKey(rows []string, want store.PermissionMode) (key string, chooses bool) {
	takes := func(row string) bool { return strings.Contains(row, "enter select") }
	if page := codexFullPage(rows); page != nil {
		if want != store.PermissionYolo || !slices.ContainsFunc(page, takes) {
			return "", false
		}
		for _, row := range page {
			switch m := codexFullRow.FindStringSubmatch(row); {
			case m == nil:
			case m[1] == "1":
				return "Enter", true
			default:
				return "Up", false
			}
		}
		return "", false
	}
	page, label := below(rows, codexModeTitle), codexPreset(want)
	if label == "" {
		return "", false
	}
	key, there := toRow(menuRows(page), func(row menuRow) bool { return row.label == label })
	if there && slices.ContainsFunc(page, takes) {
		return "Enter", want != store.PermissionYolo
	}
	return key, false
}

// codexModeLast is the preset that Codex last said it was asked for, "" when that is not in sight.
func codexModeLast(rows []string) string {
	for _, row := range slices.Backward(rows) {
		if label, ok := strings.CutPrefix(row, codexModeSaid); ok {
			return strings.TrimSpace(label)
		}
	}
	return ""
}

func codexModeChosen(rows []string, want store.PermissionMode) bool {
	last := codexModeLast(rows)
	return last != "" && last == codexPreset(want)
}

func codexModeAsked(rows []string) store.PermissionMode {
	last := codexModeLast(rows)
	for _, p := range codexPresets {
		if p.label == last {
			return p.mode
		}
	}
	return ""
}

// codexModeSelected says in plain words what Codex was last asked for on the screen.
func codexModeSelected(rows []string) string {
	mode := codexModeAsked(rows)
	for _, p := range codexPresets {
		if p.mode == mode {
			return CodexMode(p.sandbox, p.approval, p.reviewer)
		}
	}
	return ""
}
