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

// askingClaude is a permission request of Claude 2.1.358, as it was recorded: a digit goes into the
// rule while the cursor is in it, the hints are others on each line, and a narrow screen wraps the
// rule in another way while the cursor is there.
type askingClaude struct {
	command, rule string
	at            int // from 0
	narrow        bool
	chosen        int // the number that got the answer, 0 for none
	deaf          string
	around        bool // the list goes on at its other end
}

const ruleLine = 1

func (c *askingClaude) press(key string) {
	switch {
	case key == c.deaf:
	case key == "Enter":
		c.chosen = c.at + 1
	case c.around && key == "Down":
		c.at = (c.at + 1) % 4
	case c.around && key == "Up":
		c.at = (c.at + 3) % 4
	case key == "Down":
		c.at = min(c.at+1, 3)
	case key == "Up":
		c.at = max(c.at-1, 0)
	case len(key) == 1 && c.at == ruleLine:
		c.rule += key
	case key >= "1" && key <= "4":
		c.chosen = int(key[0] - '0')
	}
}

func (c *askingClaude) view() harness.Screen {
	if c.chosen > 0 {
		return claudeEmpty
	}
	rule := "2. Yes, and don’t ask again for: " + c.rule
	auto := "3. Yes, and switch to auto mode · auto mode handles these prompts for you"
	if c.narrow {
		rule = strings.Replace(rule, " *", "\n      *", 1)
		if c.at == ruleLine {
			rule = strings.Replace(rule, "\n      *", "\n                                    *", 1)
		}
		auto = strings.Replace(auto, "auto mode h", "auto\n      mode h", 1)
	}
	text, y := "● Working\n"+strings.Repeat("─", 60)+"\n Bash command\n\n "+c.command+"\n\n Do you want to proceed?\n", 0
	for i, line := range []string{"1. Yes", rule, auto, "4. No"} {
		mark := "   "
		if i == c.at {
			mark, y = " ❯ ", strings.Count(text, "\n")
		}
		text += mark + line + "\n"
	}
	hint := " esc to cancel"
	if c.at == 0 {
		hint = " tab to amend · esc to cancel"
	}
	return harness.Screen{Styled: text + "\n" + hint + "\n", CursorX: 1, CursorY: y}
}

// asks has the session's agent show that request.
func (c *askingClaude) asks(t *testing.T) *talk {
	t.Helper()
	return c.asksIn(t, newTalk(t))
}

// asksIn does so in a session that had another one before, which nobody remembers.
func (c *askingClaude) asksIn(t *testing.T, k *talk) *talk {
	t.Helper()
	k.fresh(t)
	k.answered, k.steps = answeredDialogs{}, dialogSteps{}
	claudeSays(t, "waiting", "permission prompt")
	k.view = c.view()
	k.onKey = func(key string) error {
		c.press(key)
		k.view = c.view()
		return nil
	}
	return k
}

// tapNumber reads the screen as Chat does, and taps the line with that number.
func (k *talk) tapNumber(t *testing.T, key string) store.MessageRefusal {
	t.Helper()
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || got.Text == "" {
		t.Fatalf("%+v, %v", got, err)
	}
	why, err := k.PressDialogKey(ctx, k.row.ID, key, Seen{Text: got.Text, Reading: got.Reading})
	if err != nil {
		t.Fatal(err)
	}
	return why
}

// The line that was tapped gets the answer wherever the cursor is, and nothing is typed into the rule.
func TestANumberChoosesItsLine(t *testing.T) {
	k := newTalk(t)
	for _, narrow := range []bool{false, true} {
		for from := range 4 {
			for number := 1; number <= 4; number++ {
				t.Run(fmt.Sprintf("narrow %t, from %d to %d", narrow, from+1, number), func(t *testing.T) {
					c := &askingClaude{command: "gh pr view 1", rule: "gh pr *", at: from, narrow: narrow}
					c.asksIn(t, k)
					if why := k.tapNumber(t, fmt.Sprint(number)); why != "" || c.chosen != number || c.rule != "gh pr *" {
						t.Fatalf("refused %q; chose %d with the rule %q; pressed %q", why, c.chosen, c.rule, k.keys)
					}
					if slices.ContainsFunc(k.keys, func(key string) bool { return key >= "0" && key <= "9" }) {
						t.Fatalf("pressed %q", k.keys)
					}
				})
			}
		}
	}
}

// What cannot be followed on the screen gets no Enter, and an answer that changes nothing is told.
func TestANumberThatIsNotTaken(t *testing.T) {
	for name, tc := range map[string]struct {
		deaf   string
		number string
		after  func(c *askingClaude) // what else happens with the first key
		want   store.MessageRefusal
		keys   []string
	}{
		"the arrows do nothing":           {"Down", "3", nil, store.RefusedQuestion, []string{"Down"}},
		"Enter does nothing":              {"Enter", "1", nil, store.RefusedUnanswered, []string{"Enter"}},
		"Enter does nothing further down": {"Enter", "2", nil, store.RefusedUnanswered, []string{"Down", "Enter"}},
		"no such line":                    {"", "5", nil, store.RefusedQuestion, nil},
		"another command meanwhile":       {"", "3", func(c *askingClaude) { c.command = "rm -r shop" }, store.RefusedQuestion, []string{"Down"}},
		"another rule meanwhile":          {"", "2", func(c *askingClaude) { c.rule = "gh *" }, store.RefusedQuestion, []string{"Down"}},
		"it was answered meanwhile":       {"", "3", func(c *askingClaude) { c.chosen = 4 }, store.RefusedQuestion, []string{"Down"}},
		"the cursor jumps past it":        {"", "2", func(c *askingClaude) { c.at = 3 }, store.RefusedQuestion, []string{"Down"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &askingClaude{command: "gh pr view 1", rule: "gh pr *", deaf: tc.deaf}
			k := c.asks(t)
			if tc.after != nil {
				k.onKey = func(key string) error {
					c.press(key)
					tc.after(c)
					k.view = c.view()
					return nil
				}
			}
			if why := k.tapNumber(t, tc.number); why != tc.want || !slices.Equal(k.keys, tc.keys) {
				t.Fatalf("refused %q, want %q; pressed %q, want %q", why, tc.want, k.keys, tc.keys)
			}
		})
	}
}

// A second tap, from another device, does not reach a dialog that has its answer, although its
// hints are others since the cursor moved.
func TestASecondNumber(t *testing.T) {
	c := &askingClaude{command: "gh pr view 1", rule: "gh pr *", deaf: "Enter"}
	k := c.asks(t)
	if why := k.tapNumber(t, "3"); why != store.RefusedUnanswered {
		t.Fatalf("%q", why)
	}
	pressed := len(k.keys)
	if why := k.tapNumber(t, "4"); why != store.RefusedAnswered || len(k.keys) != pressed {
		t.Fatalf("%q; pressed %q", why, k.keys)
	}
}

// The recorded screens of one request are the same request, wherever its cursor is.
func TestNumberedChoiceOfRecordedScreens(t *testing.T) {
	screens := recordedScreens(t, "numbered_screens.txt")
	if len(screens) != 6 {
		t.Fatalf("%d screens", len(screens))
	}
	for _, width := range []string{"100", "45"} {
		read := map[string]numberedChoice{}
		for _, kind := range []string{"start", "field", "typed"} {
			rows, no := dialogIn(screens[kind+"-"+width])
			c, ok := numberedChoiceIn(dialogPart(rows))
			if no != "" || !ok || len(c.lines) != 4 || c.lines[2] != "Yes,andswitchtoautomode·automodehandlesthesepromptsforyou" {
				t.Fatalf("%s-%s: %q, %t, %+v", kind, width, no, ok, c)
			}
			read[kind] = c
		}
		if read["start"].at != 0 || read["field"].at != 1 || read["typed"].at != 1 {
			t.Errorf("%s: the cursor is at %d, %d and %d", width, read["start"].at, read["field"].at, read["typed"].at)
		}
		if !read["start"].asksSame(read["field"], 1) || read["start"].asksSame(read["typed"], 1) || !read["start"].asksSame(read["typed"], 2) {
			t.Errorf("%s: %+v", width, read)
		}
	}
}

// Only the last list has the choices. What a command has above it, or in it, is none.
func TestNumberedChoiceIn(t *testing.T) {
	for name, tc := range map[string]struct {
		rows  string
		lines []string
		at    int
	}{
		"a list in the command":        {" 1. rm\n 2. mv\n\n Proceed?\n   1. Yes\n ❯ 2. No\n\n esc to cancel", []string{"Yes", "No"}, 1},
		"a list with a cursor there":   {" ❯ 1. rm\n   2. mv\n\n Proceed?\n   1. Yes\n ❯ 2. No\n\n esc to cancel", nil, 0},
		"a prompt in the command":      {" ❯ ls\n\n Proceed?\n   1. Yes\n ❯ 2. No\n\n esc to cancel", []string{"Yes", "No"}, 1},
		"other choices below a list":   {" ❯ 1. Cancel\n   2. More\n\n Accept?\n ❯ Accept\n   Decline\n\n esc to cancel", nil, 0},
		"a cursor in the command only": {" ❯ 1. rm\n\n Proceed?\n   1. Yes\n   2. No\n\n esc to cancel", nil, 0},
		"the cursor below the list":    {"   1. Yes\n   2. No\n ❯ Something else\n\n esc to cancel", nil, 0},
		"two cursors":                  {" ❯ 1. Yes\n ❯ 2. No\n\n esc to cancel", nil, 0},
		"no list":                      {" ❯ Yes\n   No\n\n esc to cancel", nil, 0},
		"a list of Codex":              {"› 1. Yes, proceed (y)\n  2. No, and tell Codex\n     what to do (esc)\n\n  enter confirm · esc cancel", []string{"Yes,proceed(y)", "No,andtellCodexwhattodo(esc)"}, 0},
		"an empty field":               {"   1. Yes\n ❯ 2.\n   3. No\n\n esc to cancel", []string{"Yes", "", "No"}, 1},
	} {
		c, ok := numberedChoiceIn(strings.Split(tc.rows, "\n"))
		if ok != (tc.lines != nil) || ok && (!slices.Equal(c.lines, tc.lines) || c.at != tc.at) {
			t.Errorf("%s: %+v, %t", name, c, ok)
		}
	}
}

// slowClaude is that request on a screen that is drawn late: each key shows after so many looks,
// or once drawn is called.
type slowClaude struct {
	*askingClaude
	k     *talk
	looks int // until the next frame is drawn, below 0 for never
	left  int
	late  []harness.Screen
}

func (c *slowClaude) asksIn(t *testing.T, k *talk) *talk {
	t.Helper()
	c.k = c.askingClaude.asksIn(t, k)
	c.k.onKey = func(key string) error {
		c.press(key)
		c.late = append(c.late, c.view())
		c.left = c.looks
		return nil
	}
	c.k.onView = func(shown harness.Screen) harness.Screen {
		if len(c.late) > 0 && c.looks >= 0 {
			if c.left--; c.left < 0 {
				c.k.view, c.late, c.left = c.late[0], c.late[1:], c.looks
			}
		}
		return c.k.view
	}
	return c.k
}

func (c *slowClaude) drawn() {
	if len(c.late) > 0 {
		c.k.view, c.late = c.late[len(c.late)-1], nil
	}
}

// Enter goes to the line that the agent is on, not to the one that a late screen still shows. So nothing
// but Escape is pressed until every step that was sent is in sight.
func TestAStepThatIsDrawnLate(t *testing.T) {
	k := newTalk(t)
	newSlow := func(t *testing.T, looks int) (*slowClaude, *talk) {
		shorten(t, map[*time.Duration]time.Duration{&stepDrawn: 10 * time.Millisecond})
		c := &slowClaude{askingClaude: &askingClaude{command: "gh pr view 1", rule: "gh pr *"}, looks: looks}
		return c, c.asksIn(t, k)
	}
	for _, what := range []string{"a step of the person", "a tap that gave up"} {
		t.Run(what, func(t *testing.T) {
			c, k := newSlow(t, -1)
			if what == "a step of the person" {
				if why := k.tapNumber(t, "Down"); why != "" {
					t.Fatalf("%q", why)
				}
			} else if why := k.tapNumber(t, "3"); why != store.RefusedQuestion {
				t.Fatalf("%q", why)
			}
			for _, key := range []string{"1", "2", "Enter", "Down"} {
				if why := k.tapNumber(t, key); why != store.RefusedUnseen || !slices.Equal(k.keys, []string{"Down"}) {
					t.Fatalf("%s: %q; pressed %q", key, why, k.keys)
				}
			}
			got, err := k.AgentScreen(ctx, k.row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if why, err := k.ChooseDialogLine(ctx, k.row.ID, "1. Yes", Seen{Text: got.Text, Reading: got.Reading}); why != store.RefusedUnseen || err != nil || len(k.keys) != 1 {
				t.Fatalf("a line: %q, %v; pressed %q", why, err, k.keys)
			}
			c.drawn()
			if why := k.tapNumber(t, "Escape"); why != "" {
				t.Fatalf("%q", why)
			}
		})
	}
	t.Run("it can be used once that is drawn", func(t *testing.T) {
		c, k := newSlow(t, -1)
		if why := k.tapNumber(t, "Down"); why != "" {
			t.Fatalf("%q", why)
		}
		c.drawn()
		// From here each step is drawn, after two looks: a slow machine is waited for.
		shorten(t, map[*time.Duration]time.Duration{&dialogWait: 5 * time.Second, &answerDrawn: 5 * time.Second})
		c.looks = 2
		if why := k.tapNumber(t, "1"); why != "" || c.chosen != 1 {
			t.Fatalf("%q, chose %d; pressed %q", why, c.chosen, k.keys)
		}
	})
	t.Run("closing it does not wait", func(t *testing.T) {
		_, k := newSlow(t, -1)
		k.tapNumber(t, "Down")
		if why := k.tapNumber(t, "Escape"); why != "" || !slices.Equal(k.keys, []string{"Down", "Escape"}) {
			t.Fatalf("%q; pressed %q", why, k.keys)
		}
	})
	t.Run("a step that leads nowhere", func(t *testing.T) {
		c, k := newSlow(t, 0)
		if why := k.tapNumber(t, "Up"); why != "" {
			t.Fatalf("%q", why)
		}
		if why := k.tapNumber(t, "1"); why != "" || c.chosen != 1 || !slices.Equal(k.keys, []string{"Enter"}) {
			t.Fatalf("%q, chose %d; pressed %q", why, c.chosen, k.keys)
		}
	})
	t.Run("the end of a list that goes around", func(t *testing.T) {
		c, k := newSlow(t, -1)
		c.at, c.around = 3, true
		k.view = c.view()
		k.tapNumber(t, "Down")
		if k.tapNumber(t, "4"); c.chosen != 4 {
			t.Fatalf("chose %d; pressed %q", c.chosen, k.keys)
		}
	})
	for name, other := range map[string]func(shown harness.Screen) harness.Screen{
		"a terminal that was scrolled": func(shown harness.Screen) harness.Screen { shown.Scrolled = true; return shown },
		"rows that wrap anew": func(shown harness.Screen) harness.Screen {
			shown.Styled = strings.Replace(shown.Styled, "gh pr view 1", "gh pr\n view 1", 1)
			return shown
		},
		"nothing drawn for a moment": func(harness.Screen) harness.Screen { return harness.Screen{} },
	} {
		t.Run(name+" proves no step", func(t *testing.T) {
			_, k := newSlow(t, -1)
			k.tapNumber(t, "Down")
			before := k.view
			got, err := k.AgentScreen(ctx, k.row.ID)
			if err != nil {
				t.Fatal(err)
			}
			looks := 0
			k.onView = func(harness.Screen) harness.Screen {
				if looks++; looks < 5 {
					return other(before)
				}
				return before
			}
			for _, key := range []string{"1", "1"} {
				if why, err := k.PressDialogKey(ctx, k.row.ID, key, Seen{Text: got.Text, Reading: got.Reading}); why == "" || err != nil || len(k.keys) != 1 {
					t.Fatalf("%q, %v; pressed %q", why, err, k.keys)
				}
			}
		})
	}
	t.Run("a step that got lost", func(t *testing.T) {
		c, k := newSlow(t, 0)
		c.deaf = "Down"
		k.tapNumber(t, "Down")
		if why := k.tapNumber(t, "1"); why != store.RefusedUnseen {
			t.Fatalf("%q", why)
		}
		shorten(t, map[*time.Duration]time.Duration{&stepLost: time.Nanosecond})
		if why := k.tapNumber(t, "1"); why != "" || c.chosen != 1 {
			t.Fatalf("%q, chose %d; pressed %q", why, c.chosen, k.keys)
		}
	})
	for looks := range 6 {
		for number := 1; number <= 4; number++ {
			t.Run(fmt.Sprintf("%d looks late, to %d", looks, number), func(t *testing.T) {
				c, k := newSlow(t, looks)
				shorten(t, map[*time.Duration]time.Duration{&dialogWait: 5 * time.Second}) // all is drawn in the end
				got, err := k.AgentScreen(ctx, k.row.ID)
				if err != nil {
					t.Fatal(err)
				}
				seen := Seen{Text: got.Text, Reading: got.Reading}
				if why, err := k.PressDialogKey(ctx, k.row.ID, "Down", seen); why != "" || err != nil {
					t.Fatalf("%q, %v", why, err)
				}
				// Another device still has the first screen, and this one the next.
				if _, err := k.PressDialogKey(ctx, k.row.ID, fmt.Sprint(number), seen); err != nil || c.chosen != 0 && c.chosen != number {
					t.Fatalf("chose %d, %v; pressed %q", c.chosen, err, k.keys)
				}
				if c.chosen == 0 {
					if k.tapNumber(t, fmt.Sprint(number)); c.chosen != number {
						t.Fatalf("chose %d; pressed %q", c.chosen, k.keys)
					}
				}
			})
		}
	}
}

// A step is known by the line it began on, and is one of that run of the agent alone.
func TestDialogSteps(t *testing.T) {
	rows := func(text string) []string { return strings.Split(text, "\n") }
	first, second := rows(" Do you want this?\n ❯ Yes\n   No\n\n esc to cancel"), rows(" Do you want this?\n   Yes\n ❯ No\n\n esc to cancel")
	for name, tc := range map[string]struct {
		part []string
		key  string
		out  bool
	}{
		"up from the first, below words": {first, "Up", true},
		"down from the first":            {first, "Down", false},
		"up from the last":               {second, "Up", false},
		"down from the last":             {second, "Down", true},
		"a line that goes on below":      {rows(" ❯ A\n     what A does\n\n   B\n\n esc to cancel"), "Down", false},
		"up past what a line says":       {rows("   A\n     what A does\n ❯ B\n\n esc to cancel"), "Up", false},
		"the last goes on below":         {rows("   1. A\n ❯ 2. B\n      and more\n\n esc to cancel"), "Down", true},
		"a tenth line":                   {rows(" ❯ 1. A\n   2. B\n   3. C\n   4. D\n   5. E\n   6. F\n   7. G\n   8. H\n   9. I\n  10. J\n\n esc to cancel"), "Down", false},
		"from the ninth to it":           {rows("   1. A\n   2. B\n   3. C\n   4. D\n   5. E\n   6. F\n   7. G\n   8. H\n ❯ 9. I\n  10. J\n\n esc to cancel"), "Down", false},
		"a line without a number":        {rows("   1. A\n ❯ 2. B\n   Submit\n\n esc to cancel"), "Down", false},
		"hints below the lines of Codex": {rows("  1. Yes\n› 2. No\n\n  enter confirm · esc cancel"), "Down", true},
		"no cursor":                      {rows(" words\n esc to cancel"), "Down", false},
	} {
		if got := leadsOut(tc.part, tc.key); got != tc.out {
			t.Errorf("%s: %t", name, got)
		}
	}
	var steps dialogSteps
	steps.note("s", 7, first)
	taken := time.Now().Add(time.Millisecond)
	if steps.see("s", first, taken); !steps.waits("s", 7) || steps.waits("s", 8) || steps.waits("other", 7) {
		t.Error("the same screen proves a step, or another agent has to wait for it")
	}
	if steps.see("s", second, taken.Add(-time.Hour)); !steps.waits("s", 7) {
		t.Error("a screen from before the key proves it")
	}
	if steps.see("s", second, taken); steps.waits("s", 7) {
		t.Error("a step that was drawn is still waited for")
	}
}

// The arrows still walk through what has no numbers, or no lines at all.
func TestStepsWithoutNumbers(t *testing.T) {
	for name, tc := range map[string]struct {
		view harness.Screen
		then string
	}{
		"a list of Codex with descriptions": {recordedScreens(t, "dialog_screens.txt")["menu-codex-experimental-80x24"], ""},
		"no line to choose":                 {harness.Screen{Styled: "● ok\n" + strings.Repeat("─", 40) + "\n Read this\n\n enter to continue · esc to cancel\n"}, "Enter"},
	} {
		k := newTalk(t)
		claudeSays(t, "busy", "")
		k.view = tc.view
		if why := k.tapNumber(t, "Down"); why != "" || !slices.Equal(k.keys, []string{"Down"}) {
			t.Fatalf("%s: %q; pressed %q", name, why, k.keys)
		}
		if tc.then != "" {
			if why := k.tapNumber(t, tc.then); why != "" || !slices.Equal(k.keys, []string{"Down", tc.then}) {
				t.Fatalf("%s: %q; pressed %q", name, why, k.keys)
			}
		}
	}
}

// A dialog can have blank rows above its first words, which are no line to go to.
func TestBlankRowsAboveADialog(t *testing.T) {
	for blank := range 3 {
		screen := func(at int) harness.Screen {
			text := "● ok\n" + strings.Repeat("─", 40) + "\n" + strings.Repeat("\n", blank) + " Go on?\n\n"
			for i, line := range []string{"Yes", "No"} {
				text += map[bool]string{true: " ❯ ", false: "   "}[i == at] + line + "\n"
			}
			return harness.Screen{Styled: text + "\n esc to cancel\n"}
		}
		k := newTalk(t)
		claudeSays(t, "waiting", "permission prompt")
		k.view = screen(0)
		k.onKey = func(key string) error {
			if key == "Down" {
				k.view = screen(1)
			}
			return nil
		}
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil {
			t.Fatal(err)
		}
		if why, err := k.ChooseDialogLine(ctx, k.row.ID, "No", Seen{Text: got.Text, Reading: got.Reading}); why != "" || err != nil || !slices.Equal(k.keys, []string{"Down", "Enter"}) {
			t.Errorf("%d blank rows: %q, %v; pressed %q", blank, why, err, k.keys)
		}
		if !leadsOut(dialogPart(screen(1).Rows()), "Down") || !leadsOut(dialogPart(screen(0).Rows()), "Up") {
			t.Errorf("%d blank rows: an end is not known", blank)
		}
	}
}
