package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// claudePlan behaves as Claude's dialog about a plan does. No more than two rows of it show.
type claudePlan struct {
	text   string
	cursor int
	draft  string
	closed bool
	// clipped leaves only the first choice on the screen.
	clipped bool
	chosen  string // what came of it
	stuck   string // a key that does nothing
	silent  bool   // it writes nothing down
	path    string // the conversation
}

func (d *claudePlan) press(key string) error {
	n, err := strconv.Atoi(key)
	switch {
	case d.closed || key == d.stuck:
	case key == "Escape":
		d.closed, d.chosen = true, "closed"
	case d.cursor == 3 && err == nil:
		d.draft += key
	case d.cursor == 3 && key == "C-u":
		d.draft = ""
	case d.cursor == 3 && key == "Up":
		d.cursor = 2
	case d.cursor == 3 && key == "Enter" && d.draft != "":
		d.closed, d.chosen = true, d.draft
		if !d.silent {
			return addLine(d.path, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":`+strconv.Quote("The user doesn't want to proceed with this tool use. To tell you how to proceed, the user said:\n"+d.draft)+`}]}}`)
		}
	case n == 3:
		d.cursor = 3
	case n > 0:
		d.closed, d.chosen = true, key
	}
	return nil
}

func addLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	return errors.Join(err, f.Close())
}

func (d *claudePlan) view() harness.Screen {
	if d.closed {
		return claudeEmpty
	}
	at := func(n int) string {
		if n == d.cursor {
			return "   ❯ "
		}
		return "     "
	}
	own := d.draft
	if own == "" {
		own = ownPlanWords
	}
	rows := []string{strings.Repeat("▔", 60), "   Ready to code?", "   Here is Claude's plan:", "  ╌╌╌╌"}
	for _, line := range strings.Split(d.text, "\n")[:2] {
		rows = append(rows, "   "+strings.TrimLeft(line, "# "))
	}
	rows = append(rows, "                    ↓", "  "+strings.Repeat("─", 50), "   Would you like to proceed?", "",
		at(1)+"1. Yes, and do not ask again", at(2)+"2. Yes, manually approve edits", at(3)+"3. "+own, "        "+ownPlanHint,
		"", "   ctrl+g to edit in Vim · …the-shop.md · esc to cancel")
	if d.clipped {
		rows = slices.Delete(rows, len(rows)-5, len(rows)-2)
	}
	return harness.Screen{Styled: strings.Join(rows, "\n"), CursorX: 3, CursorY: 10}
}

const shopPlan = "# A shop\nBuild the counter first\nThen the shelves"

// askingForPlan is a session whose agent shows the dialog. What it returns last writes the plan's
// file and gives the plan's id then.
func askingForPlan(t *testing.T, d *claudePlan) (*Supervisor, *tap, store.Session, func(text string) string) {
	t.Helper()
	k := newTalk(t)
	sup, tap, row, path := k.Supervisor, k.tap, k.row, k.path
	dir := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(path))), "plans")
	file := filepath.Join(dir, "the-shop.md")
	if err := errors.Join(os.MkdirAll(dir, 0o700),
		addLine(path, `{"type":"attachment","attachment":{"type":"plan_mode","isSubAgent":false,"planFilePath":`+strconv.Quote(file)+`}}`),
		addLine(path, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"ExitPlanMode","input":{}}]}}`)); err != nil {
		t.Fatal(err)
	}
	keep := func(text string) string {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		plan, err := chat.Proposed(chat.File{ID: row.ConversationID, Path: path, Format: harness.TranscriptFormatClaude})
		if err != nil {
			t.Fatal(err)
		}
		return plan.ID
	}
	if d.text == "" {
		d.text = shopPlan
	}
	keep(d.text)
	if d.cursor == 0 {
		d.cursor = 1
	}
	d.path = path
	tap.view = d.view()
	tap.onKey = func(key string) error { err := d.press(key); tap.view = d.view(); return err }
	tap.onPasteText = func(text string) {
		if d.cursor == 3 {
			d.draft += text
		}
		tap.view = d.view()
	}
	return sup, tap, row, keep
}

const manually = "Yes, manually approve edits"

func TestPlanToApprove(t *testing.T) {
	d := &claudePlan{}
	sup, tap, row, keep := askingForPlan(t, d)
	read := func() Plan {
		t.Helper()
		p, err := sup.PlanToApprove(context.Background(), row.ID)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	want := []PlanChoice{{Number: 1, Label: "Yes, and do not ask again"}, {Number: 2, Label: manually}, {Number: 3, Label: ownPlanWords, Own: true}}
	if p := read(); p.ID != keep(shopPlan) || p.Text != shopPlan || !slices.Equal(p.Choices, want) {
		t.Errorf("read %+v", p)
	}
	tap.view.Scrolled = true // someone reads back in the terminal
	if p := read(); p.ID == "" {
		t.Errorf("while scrolled: %+v", p)
	}
	d.text = "# Another shop\nPaint everything green"
	tap.view = d.view()
	if p := read(); p.ID != "" || p.Text != shopPlan || len(p.Choices) != 0 || p.MaybeAnswered {
		t.Errorf("with another plan on the screen: %+v", p)
	}
	// What can only be read cannot be answered, with the id that it has nor with its real one.
	for _, id := range []string{"", keep(shopPlan)} {
		m, err := sup.AnswerPlan(context.Background(), row.ID, PlanAnswer{Plan: id, Number: 2, Label: manually, Reading: read().Reading})
		if err != nil || m.Reason != store.RefusedQuestion {
			t.Errorf("answered as %q: %q %q, %v", id, m.Outcome, m.Reason, err)
		}
	}
	next := keep(d.text)
	if p := read(); p.ID != next || p.Text != d.text {
		t.Errorf("the new plan: %+v", p)
	}
	d.clipped = true
	tap.view = d.view()
	if p := read(); p.ID != next || p.Text != d.text || len(p.Choices) != 0 || !p.Clipped {
		t.Errorf("without room for its choices: %+v", p)
	}
	for _, a := range []PlanAnswer{{Number: 1, Label: "Yes, and do not ask again"}, {}} {
		a.Plan, a.Reading = next, read().Reading
		if m, err := sup.AnswerPlan(context.Background(), row.ID, a); err != nil || m.Reason != store.RefusedQuestion {
			t.Errorf("answered %d without room: %q %q, %v", a.Number, m.Outcome, m.Reason, err)
		}
	}
	d.clipped = false
	d.closed = true
	tap.view = d.view()
	if p := read(); p.ID != "" || p.Text != d.text || len(p.Choices) != 0 {
		t.Errorf("without its dialog: %+v", p)
	}
	at := time.Now().Add(time.Minute).Format(time.RFC3339)
	if err := addLine(d.path, `{"type":"user","timestamp":"`+at+`","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"User has approved your plan."}]}}`); err != nil {
		t.Fatal(err)
	}
	if p := read(); p.ID != "" || p.Text != "" {
		t.Errorf("once it is answered: %+v", p)
	}
	if len(tap.keys) != 0 {
		t.Errorf("reading pressed %q", tap.keys)
	}
}

// A terminal that was just closed leaves its size behind.
func TestPlanToApproveGetsItsRoom(t *testing.T) {
	d := &claudePlan{clipped: true}
	sup, tap, row, keep := askingForPlan(t, d)
	d.clipped = false
	tap.roomy = d.view()
	p, err := sup.PlanToApprove(ctx, row.ID)
	if err != nil || p.ID != keep(shopPlan) || len(p.Choices) != 3 || p.Clipped || tap.roomAsked != 1 {
		t.Errorf("read %+v, %v; asked for room %d times", p, err, tap.roomAsked)
	}
}

// A terminal that is open keeps its low window. The plan has its choices all the same, before it is
// answered, and the window is as before between the looks.
func TestPlanInALowWindowThatIsOpen(t *testing.T) {
	for name, unread := range map[string]bool{"the plan is in sight": false, "nothing of it is": true} {
		t.Run(name, func(t *testing.T) {
			d := &claudePlan{clipped: true}
			sup, tap, row, keep := askingForPlan(t, d)
			claudeSays(t, "waiting", "permission prompt")
			low := func() harness.Screen {
				if unread && d.clipped && !d.closed {
					return harness.Screen{Styled: "   ❯ 1. Yes, and do not ask again"}
				}
				return d.view()
			}
			tap.view = low()
			tap.onBorrow = func(roomy bool) {
				d.clipped = !roomy
				tap.view = low()
			}
			var p Plan
			for range 3 { // the page asks again and again
				var err error
				if p, err = sup.PlanToApprove(ctx, row.ID); err != nil || p.ID != keep(shopPlan) || p.Text != shopPlan || len(p.Choices) != 3 || p.Clipped {
					t.Fatalf("read %+v, %v", p, err)
				}
			}
			if tap.borrowed != 1 || !d.clipped || len(tap.keys) != 0 {
				t.Fatalf("borrowed %d times, pressed %q", tap.borrowed, tap.keys)
			}
			m, err := sup.AnswerPlan(ctx, row.ID, PlanAnswer{Plan: p.ID, Number: 2, Label: manually, Reading: p.Reading})
			if err != nil || m.Outcome != store.MessageDelivered || d.chosen != "2" || !d.clipped {
				t.Fatalf("%q %q, %v; chose %q", m.Outcome, m.Reason, err, d.chosen)
			}
		})
	}
}

// A window can be too low even for the question. What Claude says of itself leads to its plan then,
// and nothing is borrowed for a menu.
func TestPlanOutOfSight(t *testing.T) {
	const footer, start = "   ctrl+g to edit in Vim\n   esc to cancel", "   Build the counter first\n   ↓"
	for _, tc := range []struct {
		says, screen string
		want         Hold
	}{
		{"permission prompt", footer, HoldPlan},
		{"permission prompt", start, HoldPlan},
		{"dialog open", footer, HoldMenu},
		{"dialog open", start, HoldPage},
	} {
		d := &claudePlan{clipped: true}
		sup, tap, row, _ := askingForPlan(t, d)
		to, _, err := sup.recipientOf(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		sup.boxSeen.Store(row.ID, to.pane.PID) // it is past its start
		claudeSays(t, "waiting", tc.says)
		low := harness.Screen{Styled: tc.screen}
		tap.view = low
		tap.onBorrow = func(roomy bool) {
			d.clipped = !roomy
			if tap.view = low; roomy {
				tap.view = d.view()
			}
		}
		if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.Hold != tc.want || (tap.borrowed == 1) != (tc.want == HoldPlan) {
			t.Errorf("%s, %q: held by %q, %v; borrowed %d times", tc.says, tc.screen, got.Hold, err, tap.borrowed)
		}
	}
}

// A busy host can stand still for longer than the agent has to draw. The plan that is there after it is
// read all the same.
func TestPlanAfterTheHostStoodStill(t *testing.T) {
	d := &claudePlan{clipped: true}
	sup, tap, row, _ := askingForPlan(t, d)
	stood := false
	tap.onBorrow = func(roomy bool) { d.clipped = !roomy; tap.view = d.view() }
	tap.onView = func(v harness.Screen) harness.Screen {
		if !d.clipped && !stood {
			stood = true
			time.Sleep(borrowWait + 10*time.Millisecond)
		}
		return v
	}
	if p, err := sup.PlanToApprove(ctx, row.ID); err != nil || len(p.Choices) != 3 || tap.borrowed != 1 || !stood {
		t.Errorf("read %+v, %v; borrowed %d times", p, err, tap.borrowed)
	}
}

// Nobody's window changes for a plan that has its answer, nor while they read back in the terminal, nor
// again right after a look.
func TestPlanLeavesTheWindowAlone(t *testing.T) {
	low := harness.Screen{Styled: "   ctrl+g to edit in Vim\n   esc to cancel"}
	set := func(t *testing.T) (*Supervisor, *tap, store.Session, *claudePlan) {
		d := &claudePlan{clipped: true}
		sup, tap, row, _ := askingForPlan(t, d)
		claudeSays(t, "waiting", "permission prompt")
		tap.view = low
		tap.onBorrow = func(roomy bool) {
			d.clipped = !roomy
			if tap.view = low; roomy {
				tap.view = d.view()
			}
		}
		return sup, tap, row, d
	}
	look := func(t *testing.T, sup *Supervisor, row store.Session) {
		t.Helper()
		if _, err := sup.AgentScreen(ctx, row.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := sup.PlanToApprove(ctx, row.ID); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("scrolled up", func(t *testing.T) {
		sup, tap, row, _ := set(t)
		tap.view.Scrolled = true
		if look(t, sup, row); tap.borrowed != 0 {
			t.Errorf("borrowed %d times", tap.borrowed)
		}
	})
	t.Run("answered", func(t *testing.T) {
		sup, tap, row, d := set(t)
		at := time.Now().Add(time.Minute).Format(time.RFC3339)
		if err := addLine(d.path, `{"type":"user","timestamp":"`+at+`","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"User has approved your plan."}]}}`); err != nil {
			t.Fatal(err)
		}
		look(t, sup, row)
		tap.view = d.view()
		if look(t, sup, row); tap.borrowed != 0 {
			t.Errorf("borrowed %d times", tap.borrowed)
		}
	})
	t.Run("just read", func(t *testing.T) {
		sup, tap, row, _ := set(t)
		look(t, sup, row)
		tap.view.Styled = "   another part of it\n" + low.Styled
		if look(t, sup, row); tap.borrowed != 1 {
			t.Errorf("borrowed %d times", tap.borrowed)
		}
		// Claude can draw other rows in the low window after it.
		if p, err := sup.PlanToApprove(ctx, row.ID); err != nil || len(p.Choices) != 3 {
			t.Errorf("read %+v, %v", p, err)
		}
	})
	t.Run("another plan", func(t *testing.T) {
		sup, tap, row, d := set(t)
		look(t, sup, row)
		d.text = "# Another shop\nPaint everything green"
		tap.view = d.view()
		if p, err := sup.PlanToApprove(ctx, row.ID); err != nil || p.ID != "" || tap.borrowed != 1 {
			t.Errorf("read %+v, %v; borrowed %d times", p, err, tap.borrowed)
		}
	})
}

// The window is given back with the key, and what is in sight then is no proof that the plan is gone.
func TestAnswerPlanGivesTheRoomBackAtOnce(t *testing.T) {
	for _, view := range []string{"", "   ctrl+g to edit in Vim\n   esc to cancel"} {
		d := &claudePlan{clipped: true, stuck: "2"}
		sup, tap, row, keep := askingForPlan(t, d)
		tap.onBorrow = func(roomy bool) {
			d.clipped = !roomy
			if tap.view = d.view(); !roomy && view != "" {
				tap.view = harness.Screen{Styled: view}
			}
		}
		m, err := sup.AnswerPlan(ctx, row.ID, PlanAnswer{Plan: keep(shopPlan), Number: 2, Label: manually, Reading: sup.answered.name(time.Now())})
		if err != nil || m.Outcome != store.MessageUnconfirmed || !d.clipped {
			t.Errorf("%q: %q %q, %v", view, m.Outcome, m.Reason, err)
		}
	}
}

// Whoever types in the terminal is not disturbed: the plan has its text meanwhile, and its choices after.
func TestPlanWhileSomebodyTypes(t *testing.T) {
	d := &claudePlan{clipped: true}
	sup, tap, row, keep := askingForPlan(t, d)
	tap.inUse = true
	tap.onBorrow = func(roomy bool) { d.clipped = !roomy; tap.view = d.view() }
	p, err := sup.PlanToApprove(ctx, row.ID)
	if err != nil || p.Text != shopPlan || len(p.Choices) != 0 {
		t.Fatalf("read %+v, %v", p, err)
	}
	m, err := sup.AnswerPlan(ctx, row.ID, PlanAnswer{Plan: keep(shopPlan), Number: 2, Label: manually, Reading: p.Reading})
	if err != nil || m.Reason != store.RefusedBusy || len(tap.keys) != 0 {
		t.Fatalf("%q %q, %v; pressed %q", m.Outcome, m.Reason, err, tap.keys)
	}
	tap.inUse = false
	if p, err = sup.PlanToApprove(ctx, row.ID); err != nil || len(p.Choices) != 3 {
		t.Fatalf("after it: %+v, %v", p, err)
	}
}

// Whoever has the window open is not disturbed again and again for nothing.
func TestAPlanThatCannotBeRead(t *testing.T) {
	d := &claudePlan{clipped: true}
	sup, tap, row, _ := askingForPlan(t, d)
	tap.onBorrow = func(bool) {}
	for range borrowTries + 2 {
		if p, err := sup.PlanToApprove(ctx, row.ID); err != nil || p.ID == "" || !p.Clipped {
			t.Fatalf("read %+v, %v", p, err)
		}
	}
	if tap.borrowed != borrowTries {
		t.Errorf("borrowed %d times", tap.borrowed)
	}
}

// A page that is closed breaks its look off. The next one finds the choices.
func TestALookThatIsBrokenOff(t *testing.T) {
	d := &claudePlan{clipped: true}
	sup, tap, row, _ := askingForPlan(t, d)
	for range borrowTries + 1 {
		short, end := context.WithCancel(ctx)
		tap.onBorrow = func(borrowed bool) {
			if borrowed {
				end()
			}
		}
		_, _ = sup.PlanToApprove(short, row.ID)
		end()
	}
	tap.onBorrow = func(roomy bool) { d.clipped = !roomy; tap.view = d.view() }
	if p, err := sup.PlanToApprove(ctx, row.ID); err != nil || len(p.Choices) != 3 {
		t.Errorf("read %+v, %v", p, err)
	}
}

// With nothing to borrow a look leaves the keys alone, so that Stop is never refused for it.
func TestALookWithNothingToBorrow(t *testing.T) {
	d := &claudePlan{clipped: true}
	sup, tap, row, _ := askingForPlan(t, d)
	tap.onCanBorrow = func() {
		release, ok := sup.holdKeys(row.ID)
		if !ok {
			t.Fatal("the keys are held")
		}
		release()
	}
	if _, err := sup.PlanToApprove(ctx, row.ID); err != nil || tap.borrowAsked != 0 {
		t.Errorf("%v; asked %d times to borrow", err, tap.borrowAsked)
	}
}

func TestAnswerPlan(t *testing.T) {
	for name, tc := range map[string]struct {
		dialog claudePlan
		answer PlanAnswer
		want   string
	}{
		"a choice":                         {claudePlan{}, PlanAnswer{Number: 2, Label: manually}, "2"},
		"with the cursor on another":       {claudePlan{cursor: 2}, PlanAnswer{Number: 1, Label: "Yes, and do not ask again"}, "1"},
		"while someone was writing":        {claudePlan{cursor: 3, draft: "no 1"}, PlanAnswer{Number: 2, Label: manually}, "2"},
		"changes":                          {claudePlan{}, PlanAnswer{Number: 3, Label: ownPlanWords, Own: " Use \"bricks\",\nnot wood "}, `Use "bricks", not wood`},
		"changes in place of older words":  {claudePlan{cursor: 3, draft: "no"}, PlanAnswer{Number: 3, Label: ownPlanWords, Own: "Smaller"}, "Smaller"},
		"changes that start with a number": {claudePlan{}, PlanAnswer{Number: 3, Label: ownPlanWords, Own: "2 counters"}, "2 counters"},
		"closed":                           {claudePlan{}, PlanAnswer{}, "closed"},
	} {
		t.Run(name, func(t *testing.T) {
			sup, tap, row, keep := askingForPlan(t, &tc.dialog)
			tc.answer.Plan = keep(shopPlan)
			tc.answer.Reading = sup.answered.name(time.Now())
			m, err := sup.AnswerPlan(context.Background(), row.ID, tc.answer)
			if err != nil || m.Outcome != store.MessageDelivered || tc.dialog.chosen != tc.want {
				t.Fatalf("%q %q, %v; chose %q with %q", m.Outcome, m.Reason, err, tc.dialog.chosen, tap.keys)
			}
		})
	}
}

// The user approves what they read. Whenever that may be something else, no key is pressed.
func TestAnswerPlanOnlyAsRead(t *testing.T) {
	yes := PlanAnswer{Number: 2, Label: manually}
	green := "# Another shop\nPaint everything green"
	for name, tc := range map[string]struct {
		change func(d *claudePlan, keep func(string) string)
		answer PlanAnswer
	}{
		"the file has another plan":             {func(_ *claudePlan, keep func(string) string) { keep(green) }, yes},
		"both have another plan":                {func(d *claudePlan, keep func(string) string) { d.text = green; keep(green) }, yes},
		"it differs below what is in sight":     {func(_ *claudePlan, keep func(string) string) { keep(shopPlan + "\nand a cellar") }, yes},
		"it differs by a sign":                  {func(_ *claudePlan, keep func(string) string) { keep(shopPlan + ".") }, yes},
		"it differs by the cells of a table":    {func(_ *claudePlan, keep func(string) string) { keep(shopPlan + "\n|a|b c|") }, PlanAnswer{Plan: "|a b|c|", Number: 2, Label: manually}},
		"a newer plan is on the screen already": {func(d *claudePlan, _ func(string) string) { d.text = green }, yes},
		"the dialog is gone":                    {func(d *claudePlan, _ func(string) string) { d.closed = true }, yes},
		"the choice says something else":        {func(*claudePlan, func(string) string) {}, PlanAnswer{Number: 1, Label: manually}},
		"there is no such choice":               {func(*claudePlan, func(string) string) {}, PlanAnswer{Number: 4, Label: manually}},
		"it names another plan":                 {func(*claudePlan, func(string) string) {}, PlanAnswer{Plan: "p1", Number: 2, Label: manually}},
	} {
		t.Run(name, func(t *testing.T) {
			d := &claudePlan{}
			sup, tap, row, keep := askingForPlan(t, d)
			// A table with other cells was read then.
			if strings.HasPrefix(tc.answer.Plan, "|") {
				tc.answer.Plan = keep(shopPlan + "\n" + tc.answer.Plan)
			} else if tc.answer.Plan == "" {
				tc.answer.Plan = keep(shopPlan)
			}
			tc.change(d, keep)
			tap.view = d.view()
			tc.answer.Reading = sup.answered.name(time.Now())
			m, err := sup.AnswerPlan(context.Background(), row.ID, tc.answer)
			if err != nil || m.Outcome != store.MessageRefused || m.Reason != store.RefusedQuestion || len(tap.keys) != 0 {
				t.Fatalf("%q %q, %v; pressed %q", m.Outcome, m.Reason, err, tap.keys)
			}
		})
	}
}

func TestAnswerPlanThatIsReplacedMeanwhile(t *testing.T) {
	d := &claudePlan{cursor: 3, draft: "no"}
	sup, tap, row, keep := askingForPlan(t, d)
	onKey := tap.onKey
	tap.onKey = func(key string) error {
		if key == "Up" {
			defer keep("# Another shop\nPaint everything green")
		}
		return onKey(key)
	}
	m, err := sup.AnswerPlan(context.Background(), row.ID, PlanAnswer{Plan: keep(shopPlan), Number: 2, Label: manually, Reading: sup.answered.name(time.Now())})
	if err != nil || m.Outcome != store.MessageUnconfirmed || d.chosen != "" {
		t.Fatalf("%q, %v; chose %q", m.Outcome, err, d.chosen)
	}
}

func TestAnswerPlanUnconfirmed(t *testing.T) {
	for name, tc := range map[string]struct {
		dialog claudePlan
		answer PlanAnswer
	}{
		"the key did nothing":             {claudePlan{stuck: "2"}, PlanAnswer{Number: 2, Label: manually}},
		"the words did not arrive":        {claudePlan{silent: true}, PlanAnswer{Number: 3, Label: ownPlanWords, Own: "Smaller"}},
		"the sign did not arrive":         {claudePlan{silent: true}, PlanAnswer{Number: 3, Label: ownPlanWords, Own: "👍"}},
		"the line for words did not come": {claudePlan{stuck: "3"}, PlanAnswer{Number: 3, Label: ownPlanWords, Own: "Smaller"}},
	} {
		t.Run(name, func(t *testing.T) {
			sup, _, row, keep := askingForPlan(t, &tc.dialog)
			tc.answer.Plan = keep(shopPlan)
			tc.answer.Reading = sup.answered.name(time.Now())
			if m, err := sup.AnswerPlan(context.Background(), row.ID, tc.answer); err != nil || m.Outcome != store.MessageUnconfirmed {
				t.Fatalf("%q, %v", m.Outcome, err)
			}
		})
	}
}

func TestAnswerPlanThatDoesNotFit(t *testing.T) {
	for name, a := range map[string]PlanAnswer{
		"no words":       {Number: 3, Label: ownPlanWords},
		"too many words": {Number: 3, Label: ownPlanWords, Own: strings.Repeat("x", maxAnswerRunes+1)},
		"words for yes":  {Number: 2, Label: manually, Own: "but smaller"},
	} {
		t.Run(name, func(t *testing.T) {
			sup, tap, row, keep := askingForPlan(t, &claudePlan{})
			a.Plan, a.Reading = keep(shopPlan), sup.answered.name(time.Now())
			if _, err := sup.AnswerPlan(context.Background(), row.ID, a); !errors.Is(err, ErrBadAnswer) || len(tap.keys) != 0 {
				t.Fatalf("%v; pressed %q", err, tap.keys)
			}
		})
	}
}

// Another tab or device can have answered, while the agent has yet to draw what that did.
func TestAnswerPlanOnlyOnce(t *testing.T) {
	d := &claudePlan{stuck: "2"}
	sup, tap, row, keep := askingForPlan(t, d)
	yes := PlanAnswer{Plan: keep(shopPlan), Number: 2, Label: manually, Reading: sup.answered.name(time.Now())}
	press := func(want store.MessageOutcome, why store.MessageRefusal, keys int) {
		t.Helper()
		m, err := sup.AnswerPlan(context.Background(), row.ID, yes)
		if err != nil || m.Outcome != want || m.Reason != why || len(tap.keys) != keys {
			t.Fatalf("%q %q, %v; pressed %q", m.Outcome, m.Reason, err, tap.keys)
		}
	}
	press(store.MessageUnconfirmed, "", 1)
	press(store.MessageRefused, store.RefusedAnswered, 1)
	// Still there after a while, it is really there.
	yes.Reading = sup.answered.name(time.Now().Add(redrawWait))
	press(store.MessageUnconfirmed, "", 2)
	yes.Reading = "another run.1"
	press(store.MessageRefused, store.RefusedQuestion, 2)
}

func TestAnswerPlanBesideTheFocusedPane(t *testing.T) {
	sup, tap, row, keep := askingForPlan(t, &claudePlan{})
	tap.view = harness.Screen{Side: harness.SideFocused}
	m, err := sup.AnswerPlan(context.Background(), row.ID, PlanAnswer{Plan: keep(shopPlan), Number: 2, Label: manually, Reading: sup.answered.name(time.Now())})
	if err != nil || m.Reason != store.RefusedSidePane || len(tap.keys) != 0 {
		t.Fatalf("%q %q, %v; pressed %q", m.Outcome, m.Reason, err, tap.keys)
	}
}

// A screen that cannot be read does not tell that the dialog is gone.
func TestAnswerPlanWaitsForAScreenWithoutThePlan(t *testing.T) {
	half := strings.Join(strings.Split((&claudePlan{text: shopPlan, cursor: 1}).view().Styled, "\n")[:9], "\n")
	permission := "● Editing\n" + strings.Repeat("─", 60) + "\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n esc to cancel"
	for name, tc := range map[string]struct {
		after harness.Screen
		want  store.MessageOutcome
	}{
		"nothing drawn":               {harness.Screen{}, store.MessageUnconfirmed},
		"drawn in part":               {harness.Screen{Styled: half}, store.MessageUnconfirmed},
		"scrolled":                    {harness.Screen{Styled: claudeEmpty.Styled, CursorX: 2, CursorY: claudeEmpty.CursorY, Scrolled: true}, store.MessageUnconfirmed},
		"perhaps beside a pane":       {harness.Screen{Side: harness.SideUnsure}, store.MessageUnconfirmed},
		"with the cursor in a pane":   {harness.Screen{Side: harness.SideFocused}, store.MessageUnconfirmed},
		"no box and no dialog":        {harness.Screen{Styled: "● Working on it"}, store.MessageUnconfirmed},
		"the message box":             {claudeEmpty, store.MessageDelivered},
		"another dialog in its place": {harness.Screen{Styled: permission}, store.MessageDelivered},
	} {
		for _, a := range []PlanAnswer{{Number: 2, Label: manually}, {}} {
			t.Run(fmt.Sprintf("%s, %d", name, a.Number), func(t *testing.T) {
				sup, tap, row, keep := askingForPlan(t, &claudePlan{})
				tap.onKey = func(string) error { tap.view = tc.after; return nil }
				a.Plan, a.Reading = keep(shopPlan), sup.answered.name(time.Now())
				if m, err := sup.AnswerPlan(context.Background(), row.ID, a); err != nil || m.Outcome != tc.want {
					t.Fatalf("%q, %v", m.Outcome, err)
				}
			})
		}
	}
}

func TestCodexPlanToApprove(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-codex"))
	r.started(1)
	file, err := r.Conversation(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`{"type":"task_started"}`, `{"type":"item_completed","item":{"type":"Plan","id":"p","text":` + strconv.Quote(recordedPlan(t, "codex_short")) + `}}`, `{"type":"task_complete","last_agent_message":null}`} {
		if err := addLine(file.Path, `{"type":"event_msg","payload":`+line+`}`); err != nil {
			t.Fatal(err)
		}
	}
	tap := &tap{}
	r.input = tap
	screens := recordedScreens(t, "plan_screens.txt")
	// In 16 rows or fewer Codex draws only what is below the plan.
	whole := strings.Split(screens["cplan-short"].Styled, "\n")
	asks := slices.IndexFunc(whole, func(row string) bool { return strings.Contains(row, codexPlanAsks) })
	low := harness.Screen{Styled: strings.Join(whole[asks-1:], "\n")}
	for name, tc := range map[string]struct {
		view    harness.Screen
		matches bool
	}{
		"the same plan":        {screens["cplan-short"], true},
		"another plan":         {screens["codex-later-80x45"], false},
		"no known dialog":      {harness.Screen{Styled: "Something new"}, false},
		"the plan has no room": {low, true},
	} {
		t.Run(name, func(t *testing.T) {
			tap.view = tc.view
			tap.onBorrow = func(borrowed bool) {
				if tap.view = tc.view; borrowed && name == "the plan has no room" {
					tap.view = screens["cplan-short"]
				}
			}
			p, err := r.PlanToApprove(ctx, row.ID)
			if err != nil || !strings.HasPrefix(recordedPlan(t, "codex_short"), p.Text) || p.Text == "" {
				t.Fatalf("read %+v, %v", p, err)
			}
			if (p.ID != "") != tc.matches || (len(p.Choices) == 3) != tc.matches || p.MaybeAnswered == tc.matches {
				t.Errorf("read %+v", p)
			}
			if tc.matches {
				return
			}
			m, err := r.AnswerPlan(ctx, row.ID, PlanAnswer{Number: 1, Label: "Yes, implement this plan", Reading: p.Reading})
			if err != nil || m.Outcome != store.MessageRefused || len(tap.keys) != 0 {
				t.Errorf("%q %q, %v; pressed %q", m.Outcome, m.Reason, err, tap.keys)
			}
		})
	}
}

// Escape rejects a plan. One that cannot be read is no page that Chat may close.
func TestAPlanIsNoPageToClose(t *testing.T) {
	d := &claudePlan{clipped: true}
	sup, tap, row, _ := askingForPlan(t, d)
	to, _, err := sup.recipientOf(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	sup.boxSeen.Store(row.ID, to.pane.PID) // it is past its start
	claudeSays(t, "waiting", "permission prompt")
	const start = "   Build the counter first\n   ↓"
	tap.view = harness.Screen{Styled: start} // and no rows can be borrowed
	if got, err := sup.AgentScreen(ctx, row.ID); err != nil || got.Hold != HoldPlan || got.Text != "" {
		t.Errorf("held by %q with %q, %v", got.Hold, got.Text, err)
	}
	if why, err := sup.PressDialogKey(ctx, row.ID, "Escape", seenNow(sup, start)); why != store.RefusedQuestion || err != nil || len(tap.keys) > 0 {
		t.Errorf("Escape: %q, %v; pressed %q", why, err, tap.keys)
	}
	if p, err := sup.PlanToApprove(ctx, row.ID); err != nil || p.Text != shopPlan || len(p.Choices) > 0 {
		t.Errorf("%+v, %v", p, err)
	}
}
