package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

const (
	ask, edits, plan, auto, yolo = store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionPlan, store.PermissionAuto, store.PermissionYolo
)

// modeScreens are recorded from Claude 2.1.358 and Codex 0.180.0.
func modeScreens(t *testing.T) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "mode_screens.txt"))
	if err != nil {
		t.Fatal(err)
	}
	screens := map[string][]string{}
	for _, screen := range strings.Split(string(raw), "=== ")[1:] {
		head, styled, _ := strings.Cut(screen, "\n")
		screens[strings.Fields(head)[0]] = Screen{Styled: styled}.Rows()
	}
	return screens
}

func TestModesOfClaude(t *testing.T) {
	screens := modeScreens(t)
	for name, want := range map[string]store.PermissionMode{
		"claude-manual": ask, "claude-accept": edits, "claude-plan": plan, "claude-auto": auto, "claude-auto-30": auto, "claude-bypass": yolo, "codex-box": "",
	} {
		if got := ModesOf(store.HarnessClaude, nil).Now(screens[name]); got != want || len(screens[name]) == 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
	for args, want := range map[string]bool{
		"claude --permission-mode default":                                false,
		"claude --dangerously-skip-permissions":                           true,
		"claude --allow-dangerously-skip-permissions":                     true,
		"router claude --permission-mode bypassPermissions":               true,
		"claude --permission-mode plan -- --dangerously-skip-permissions": false,
	} {
		if got := slices.Contains(ModesOf(store.HarnessClaude, strings.Fields(args)).Offered, yolo); got != want {
			t.Errorf("%s: %t", args, got)
		}
	}
	if modes := ModesOf(store.HarnessShell, nil); len(modes.Offered) > 0 {
		t.Errorf("a shell has %v", modes.Offered)
	}
}

func TestModesOfCodex(t *testing.T) {
	screens, modes := modeScreens(t), ModesOf(store.HarnessCodex, nil)
	for name, want := range map[string]store.PermissionMode{"codex-menu": auto, "codex-menu-full": yolo, "codex-menu-30": ask, "codex-box": "", "codex-full": ""} {
		if got := modes.Current(screens[name]); got != want {
			t.Errorf("%s: %q", name, got)
		}
		if isMenu := modes.Menu(screens[name]) != nil; isMenu == (name == "codex-box") {
			t.Errorf("%s: a menu: %t", name, isMenu)
		}
	}
	for _, tc := range []struct {
		screen  string
		want    store.PermissionMode
		key     string
		chooses bool
	}{
		{"codex-menu", yolo, "Down", false},
		{"codex-menu", edits, "Up", false},
		{"codex-menu", auto, "Enter", true},
		{"codex-menu", plan, "", false},
		{"codex-menu-full", yolo, "Enter", false}, // it still asks
		{"codex-menu-30", ask, "Enter", true},
		{"codex-menu-30", yolo, "Up", false},
		{"codex-full", yolo, "Enter", true},
		{"codex-full", auto, "", false},
		{"codex-full-cancel", yolo, "Up", false},
		{"codex-full-30", yolo, "Enter", true},
		{"codex-full-over-text", yolo, "Enter", true},
		{"codex-box", yolo, "", false},
	} {
		key, chooses := modes.NextKey(screens[tc.screen], tc.want)
		if key != tc.key || chooses != tc.chooses {
			t.Errorf("%s to %s: %q, %t", tc.screen, tc.want, key, chooses)
		}
	}
	if !modes.Chosen(screens["codex-said"], yolo) || modes.Chosen(screens["codex-said"], auto) || modes.Chosen(screens["codex-box"], "") {
		t.Error("what it was asked for last")
	}
	if modes.Now(screens["codex-said"]) != yolo {
		t.Error("the screen tells it after a change")
	}
	if got := codexShown(screens["codex-said"]).Began.Mode; got != "full access, never asks" {
		t.Errorf("shown: %q", got)
	}
}

func TestAsksLess(t *testing.T) {
	for _, tc := range []struct {
		from, to store.PermissionMode
		want     bool
	}{{ask, edits, true}, {edits, auto, true}, {auto, yolo, true}, {plan, yolo, true}, {"", edits, true}, {plan, ask, false}, {ask, plan, false}, {yolo, auto, false}, {auto, auto, false}} {
		if got := AsksLess(tc.from, tc.to); got != tc.want {
			t.Errorf("%q to %q: %t", tc.from, tc.to, got)
		}
	}
}
