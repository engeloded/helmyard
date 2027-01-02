package supervisor

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	asks, edits, plans, auto, yolo = store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionPlan, store.PermissionAuto, store.PermissionYolo
)

// claudeIn is Claude's message box with the mode below it.
func claudeIn(mode store.PermissionMode) harness.Screen {
	line := map[store.PermissionMode]string{asks: "⏸ manual mode on", edits: "⏵⏵ accept edits on", plans: "⏸ plan mode on", auto: "⏵⏵ auto mode on", yolo: "⏵⏵ bypass permissions on"}[mode]
	return harness.Screen{Styled: "────\n❯\u00a0\n────\n  " + line + " (shift+tab to cycle)", CursorX: 2, CursorY: 1}
}

func modeTalk(t *testing.T) *talk {
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&dialogWait: 100 * time.Millisecond, &modelProofWait: 50 * time.Millisecond, &modeRetryWait: 60 * time.Millisecond})
	return k
}

func TestChooseModeByKey(t *testing.T) {
	cycle := []store.PermissionMode{asks, edits, plans, auto}
	k := modeTalk(t)
	for _, tc := range []struct {
		name       string
		from, want store.PermissionMode
		cycle      []store.PermissionMode
		sure       bool
		keys       int
		outcome    ModelOutcome
		mode       store.PermissionMode
	}{
		{"to auto", asks, auto, cycle, true, 3, ModelChanged, auto},
		{"not confirmed", asks, auto, cycle, false, 0, ModeUnsure, asks},
		{"to one that asks more", auto, asks, cycle, false, 1, ModelChanged, asks},
		{"to plan", edits, plans, cycle, false, 1, ModelChanged, plans},
		{"as it is", auto, auto, cycle, false, 0, ModelChanged, auto},
		{"auto is not there", asks, auto, cycle[:3], true, 3, ModeMissing, asks},
		{"a mode that is not known", "", auto, cycle, true, 0, ModelKept, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k.fresh(t)
			at := tc.from
			k.view = claudeIn(at)
			k.onKey = func(string) error {
				at = tc.cycle[(slices.Index(tc.cycle, at)+1)%len(tc.cycle)]
				k.view = claudeIn(at)
				return nil
			}
			got, err := k.ChooseMode(ctx, k.row.ID, tc.want, tc.sure)
			if err != nil || got != (ModeResult{Outcome: tc.outcome, Mode: tc.mode}) || len(k.keys) != tc.keys || at != tc.from && at != got.Mode {
				t.Errorf("%+v, %v; pressed %q, at %q", got, err, k.keys, at)
			}
			if slices.ContainsFunc(k.keys, func(key string) bool { return key != "BTab" }) || len(k.submitted) > 0 {
				t.Errorf("pressed %q, typed %q", k.keys, k.submitted)
			}
		})
	}
}

// In a dialog the key of the modes could allow what the agent asks for.
func TestChooseModeNotInADialog(t *testing.T) {
	k := modeTalk(t)
	k.view = permissionShown
	if got, err := k.ChooseMode(ctx, k.row.ID, auto, true); err != nil || got.Outcome != ModelRefused || len(k.keys) > 0 {
		t.Errorf("a dialog: %+v, %v; pressed %q", got, err, k.keys)
	}
	// One that comes on the way ends it, and what is known is told.
	k.fresh(t)
	k.view = claudeIn(asks)
	k.onKey = func(string) error {
		k.view = claudeIn(edits)
		k.asks = true
		return nil
	}
	if got, err := k.ChooseMode(ctx, k.row.ID, auto, true); err != nil || got != (ModeResult{Outcome: ModelUnconfirmed, Mode: edits}) || len(k.keys) != 1 {
		t.Errorf("on the way: %+v, %v; pressed %q", got, err, k.keys)
	}
	if got := k.rig.row(k.row.ID).PermissionMode; got != edits {
		t.Errorf("a resume would have %q, not what the agent has", got)
	}
	k.fresh(t)
	k.view = claudeIn(asks)
	k.onKey = func(string) error { k.view = permissionShown; return nil }
	if got, err := k.ChooseMode(ctx, k.row.ID, auto, true); err != nil || got != (ModeResult{Outcome: ModelUnconfirmed}) || len(k.keys) != 1 {
		t.Errorf("after a key: %+v, %v; pressed %q", got, err, k.keys)
	}
}

func TestChooseClaudeModeWhileWorking(t *testing.T) {
	k := modeTalk(t)
	cycle := []store.PermissionMode{asks, edits, plans, auto}
	for _, tc := range []struct {
		name        string
		start, want store.PermissionMode
		sure        bool
		outcome     ModelOutcome
		keys        int
	}{
		{"restrict", auto, asks, false, ModelChanged, 1},
		{"permit", asks, edits, true, ModelChanged, 1},
		{"confirm first", asks, edits, false, ModeUnsure, 0},
		{"skip an intermediate escalation", plans, asks, false, "after-turn", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k.fresh(t)
			k.write(t, claudeStarted)
			at := tc.start
			k.view = claudeIn(at)
			k.onKey = func(string) error {
				at = cycle[(slices.Index(cycle, at)+1)%len(cycle)]
				k.view = claudeIn(at)
				return nil
			}
			got, err := k.ChooseMode(ctx, k.row.ID, tc.want, tc.sure)
			if err != nil || got.Outcome != tc.outcome || got.Mode != at || len(k.keys) != tc.keys {
				t.Errorf("%+v, %v; pressed %q, mode %s", got, err, k.keys, at)
			}
		})
	}
}

// On the way from Plan to Manual Claude passes Auto, where it must not be left.
func TestChooseModeStuckInALooserOne(t *testing.T) {
	cycle := []store.PermissionMode{asks, edits, plans, auto}
	k := modeTalk(t)
	for _, tc := range []struct {
		name       string
		from, want store.PermissionMode
		looks      int // that find it busy after the first key
		lost       int // keys after the first one that do nothing
		got        ModeResult
	}{
		{"for a moment", plans, asks, 3, 0, ModeResult{Outcome: ModelChanged, Mode: asks}},
		{"a key is lost", plans, asks, 0, 1, ModeResult{Outcome: ModelChanged, Mode: asks}},
		{"for good", plans, asks, 1 << 30, 0, ModeResult{Outcome: ModeLooser, Mode: auto}},
		{"not looser than the wanted one", asks, auto, 1 << 30, 0, ModeResult{Outcome: ModelUnconfirmed, Mode: edits}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k.fresh(t)
			at, busy, lost := tc.from, 0, tc.lost
			k.view = claudeIn(at)
			k.cfg.Questions = func(string, time.Time) (bool, error) {
				busy--
				return busy >= 0, nil
			}
			k.onKey = func(string) error {
				if len(k.keys) == 1 {
					busy = tc.looks
				} else if lost > 0 {
					lost--
					return nil
				}
				at = cycle[(slices.Index(cycle, at)+1)%len(cycle)]
				k.view = claudeIn(at)
				return nil
			}
			got, err := onFakeClock(t, func() (ModeResult, error) { return k.ChooseMode(ctx, k.row.ID, tc.want, true) })
			if err != nil || got != tc.got || at != got.Mode {
				t.Errorf("%+v, %v; pressed %q, at %q", got, err, k.keys, at)
			}
		})
	}
}

// Only a session that was started without any questions can go back to that.
func TestModesOfASession(t *testing.T) {
	k := modeTalk(t)
	k.view = claudeIn(plans)
	got, err := k.Modes(ctx, k.row.ID)
	if began := k.row.PermissionMode; err != nil || got.Began != began || got.Now != plans || slices.Contains(got.Offered, yolo) != (began == yolo) || !slices.Contains(got.Offered, auto) {
		t.Fatalf("%+v, %v", got, err)
	}
	_, err = k.changeMode(ctx, k.row.ID, harness.ModesOf(store.HarnessClaude, []string{"claude"}), yolo, true)
	if err != ErrNoMode || len(k.keys) > 0 {
		t.Errorf("%v; pressed %q", err, k.keys)
	}
}

// codexModes is Codex's /permissions, as it draws it and by what its keys do.
type codexModes struct {
	current, at          int
	open, asks, cancel   bool
	ignores, stuck, none bool // takes no choice, no Escape, or shows another menu
}

var codexOrder = []store.PermissionMode{edits, auto, yolo, asks}

func (m *codexModes) view() harness.Screen {
	box := "────────────────────\n› Ask Codex to do anything\n────────────────────\n  GPT-6.3 Astra default · ~/w"
	switch {
	case m.asks:
		rows := []string{"› 1. Yes, continue anyway  Apply full access", "  2. Cancel                Go back"}
		if m.cancel {
			rows = []string{"  1. Yes, continue anyway  Apply full access", "› 2. Cancel                Go back"}
		}
		return harness.Screen{Styled: "› hel  Enable full access?   lo\n  " + strings.Join(rows, "\n  ") + "\n\n  enter select · esc back\n" + box, CursorX: 9, CursorY: 4}
	case m.open:
		rows := []string{"  >_ OpenAI Codex (v0.180.0)", "", "  Update Model Permissions", ""}
		if m.none {
			rows[2] = "  Something else"
		}
		for i, label := range []string{"Ask for approval", "Approve for me", "Full Access", "Read Only"} {
			mark, current := " ", ""
			if i == m.at {
				mark = "›"
			}
			if i == m.current {
				current = " (current)"
			}
			rows = append(rows, fmt.Sprintf("%s %d. %s%s  What it does", mark, i+1, label, current))
		}
		return harness.Screen{Styled: strings.Join(append(rows, "", "  enter select · esc back"), "\n"), CursorX: 2, CursorY: 10}
	}
	said := []string{"Ask for approval", "Approve for me", "Full Access", "Read Only"}[m.current]
	return harness.Screen{Styled: "• Permission selection requested: " + said + "\n\n" + strings.Replace(box, "Ask Codex to do anything", "", 1), CursorX: 2, CursorY: 3}
}

func (m *codexModes) press(key string) {
	take := func() {
		if m.open, m.asks = false, false; !m.ignores {
			m.current = m.at
		}
	}
	switch {
	case key == "Escape" && m.stuck:
	case key == "Escape" && m.asks:
		m.asks = false
	case key == "Escape":
		m.open = false
	case m.asks && key == "Up":
		m.cancel = false
	case m.asks && key == "Enter" && !m.cancel:
		take()
	case key == "Up":
		m.at--
	case key == "Down":
		m.at++
	case key == "Enter" && codexOrder[m.at] == yolo && m.current != m.at:
		m.asks = true
	case key == "Enter":
		take()
	}
}

func TestChooseModeInAMenu(t *testing.T) {
	k := modeTalk(t)
	modes := harness.ModesOf(store.HarnessCodex, nil)
	for _, tc := range []struct {
		name string
		menu codexModes
		want store.PermissionMode
		sure bool
		keys []string
		got  ModeResult
	}{
		{"asks less", codexModes{current: 3}, auto, true, []string{"Up", "Up", "Enter", "Escape"}, ModeResult{Outcome: ModelChanged, Mode: auto}},
		{"full access, confirmed there too", codexModes{current: 1}, yolo, true, []string{"Down", "Enter", "Enter", "Escape"}, ModeResult{Outcome: ModelChanged, Mode: yolo}},
		{"full access, from Cancel", codexModes{current: 1, cancel: true}, yolo, true, []string{"Down", "Enter", "Up", "Enter", "Escape"}, ModeResult{Outcome: ModelChanged, Mode: yolo}},
		{"not confirmed", codexModes{current: 1}, yolo, false, []string{"Escape"}, ModeResult{Outcome: ModeUnsure, Mode: auto}},
		{"asks more", codexModes{current: 2}, asks, false, []string{"Down", "Enter", "Escape"}, ModeResult{Outcome: ModelChanged, Mode: asks}},
		{"as it is", codexModes{current: 2}, yolo, false, []string{"Escape"}, ModeResult{Outcome: ModelChanged, Mode: yolo}},
		{"it does not take it", codexModes{current: 3, ignores: true}, edits, true, []string{"Up", "Up", "Up", "Enter", "Escape"}, ModeResult{Outcome: ModelUnconfirmed, Mode: asks}},
		{"it stays open", codexModes{current: 2, stuck: true}, yolo, false, []string{"Escape", "Escape", "Escape", "Escape"}, ModeResult{Outcome: ModelOpen}},
		{"another menu", codexModes{none: true}, auto, true, nil, ModeResult{Outcome: ModelOpen}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k.fresh(t)
			menu := tc.menu
			k.view = menu.view()
			k.pasted = harness.Screen{Styled: "\x1b[7m› /permissions  choose what Codex is allowed to do\x1b[0m\n────\n› /permissions\n────", CursorX: 14, CursorY: 2}
			k.onSubmit = func() error { menu.open, menu.at = true, menu.current; k.view = menu.view(); return nil }
			k.onKey = func(key string) error { menu.press(key); k.view = menu.view(); return nil }
			got, err := k.changeMode(ctx, k.row.ID, modes, tc.want, tc.sure)
			if err != nil || got != tc.got || !slices.Equal(k.keys, tc.keys) {
				t.Errorf("%+v, %v; pressed %q", got, err, k.keys)
			}
		})
	}
}

// Codex's last question before full access stands over the conversation, with the box below it.
func TestMenuOverTheMessageBox(t *testing.T) {
	k := modeTalk(t)
	menu := modelMenu{s: k.Supervisor, part: harness.ModesOf(store.HarnessCodex, nil).Menu}
	for name, view := range recordedScreens(t, "../../harness/testdata/mode_screens.txt") {
		if !strings.HasPrefix(name, "codex-") {
			continue
		}
		want := placeMenu
		if name == "codex-box" || name == "codex-said" {
			want = placeBox
		}
		k.view = view
		if at, err := menu.look(ctx); err != nil || at.place != want {
			t.Errorf("%s: %d, %v", name, at.place, err)
		}
	}
}
