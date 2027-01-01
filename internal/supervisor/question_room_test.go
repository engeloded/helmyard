package supervisor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// words is an answer of that many letters, in words.
func words(n int) string { return strings.TrimSpace(strings.Repeat("some made up words ", n/19+1)[:n]) }

// In a low window that somebody has open, Claude leaves out rows of a dialog that is higher. Chat borrows
// the rows for as long as it answers, and gives them back whatever comes of it.
func TestAnswerQuestionInALowTerminal(t *testing.T) {
	k := newTalk(t)
	three := []chat.Question{colour, sizes, {Text: "Which name?", Header: "Name", Options: colour.Options}}
	long := []QuestionAnswer{{Own: words(600)}, {Choices: []int{1}, Own: words(610)}, {Own: words(620)}}
	short := []QuestionAnswer{{Choices: []int{0}}, {Choices: []int{1}}, {Choices: []int{0}}}
	for _, tc := range []struct {
		name       string
		cols, rows int
		answers    []QuestionAnswer
		prepare    func(d *claudeDialog)
		want       store.MessageOutcome
		reason     store.MessageRefusal
		lent       int
		pressed    bool
	}{
		{name: "long answers", cols: 80, rows: 23, answers: long, want: store.MessageDelivered, lent: 1, pressed: true},
		{name: "the longest at a phone", cols: 45, rows: 19, answers: []QuestionAnswer{{Own: words(maxAnswerRunes)}, {Own: words(maxAnswerRunes)}, {Own: words(maxAnswerRunes)}},
			want: store.MessageDelivered, lent: 1, pressed: true},
		{name: "one long answer at a phone", cols: 45, rows: 19, answers: []QuestionAnswer{{Own: words(150)}, short[1], short[2]}, want: store.MessageDelivered, lent: 1, pressed: true},
		{name: "there is room for all", cols: 80, rows: 60, answers: short, want: store.MessageDelivered, pressed: true},
		{name: "somebody types there all the time", cols: 80, rows: 23, answers: long, prepare: func(*claudeDialog) { k.inUse = true },
			want: store.MessageRefused, reason: store.RefusedBusy},
		{name: "tmux gives no rows", cols: 80, rows: 23, answers: long, prepare: func(*claudeDialog) { k.lendErr = errors.New("no") },
			want: store.MessageUnconfirmed, pressed: true},
		{name: "a key without effect", cols: 80, rows: 23, answers: long, prepare: func(d *claudeDialog) { d.stuck = "Enter" },
			want: store.MessageUnconfirmed, lent: 1, pressed: true},
		{name: "the question is not on the screen", cols: 80, rows: 23, answers: long, prepare: func(d *claudeDialog) { d.closed = true },
			want: store.MessageRefused, reason: store.RefusedQuestion},
		{name: "nothing is written down", cols: 80, rows: 23, answers: long, prepare: func(d *claudeDialog) { d.silent = true },
			want: store.MessageUnconfirmed, lent: 1, pressed: true},
		{name: "a terminal is opened meanwhile", cols: 80, rows: 23, answers: long, prepare: func(*claudeDialog) {
			k.terminalRows = 400
			k.onPastes = func(n int) { // its own size counts then
				if n == 2 {
					k.terminalRows = 23
				}
			}
		}, want: store.MessageDelivered, lent: 1, pressed: true},
		{name: "a terminal that takes the rows away", cols: 80, rows: 23, answers: long, prepare: func(*claudeDialog) {
			k.onPastes = func(int) { k.lentRows = 0 }
		}, want: store.MessageDelivered, lent: 1, pressed: true},
		{name: "somebody else wrote much before", cols: 80, rows: 30, answers: short, prepare: func(d *claudeDialog) {
			d.own[0], d.chosen[0][3] = words(maxAnswerRunes), true
		}, want: store.MessageDelivered, lent: 1, pressed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := openDialog(three...)
			d.cols = tc.cols
			ref := k.asking(t, d)
			k.terminalRows, k.terminalCols = tc.rows, tc.cols
			if tc.prepare != nil {
				tc.prepare(d)
				k.view = d.view()
			}
			k.onKey = func(press func(string) error) func(string) error {
				return func(key string) error {
					if d.closed {
						t.Errorf("%s was pressed after the end", key)
					}
					return press(key)
				}
			}(k.onKey)
			m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, tc.answers)
			if err != nil || m.Outcome != tc.want || m.Reason != tc.reason || (len(k.keys) > 0) != tc.pressed {
				t.Fatalf("outcome %q %q, want %q %q, %v; pressed %q", m.Outcome, m.Reason, tc.want, tc.reason, err, k.keys)
			}
			if k.lent != tc.lent || k.lentRows != 0 {
				t.Errorf("borrowed %d times, want %d; still has %d rows", k.lent, tc.lent, k.lentRows)
			}
			if tc.want == store.MessageDelivered && len(d.result) != len(three) {
				t.Errorf("answered %q", d.result)
			}
		})
	}
}

// The look at the screen comes last before each key. What changes there while the loan is renewed is seen,
// whenever that is, and no key follows on it.
func TestAnswerQuestionWhileTheLoanIsRenewed(t *testing.T) {
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&keepEvery: 0, &dialogWait: 15 * time.Millisecond, &answerWait: 15 * time.Millisecond})
	broken := errors.New("tmux does not answer")
	const drawing = 4 * time.Millisecond
	shorten(t, map[*time.Duration]time.Duration{&roomDrawn: 3 * drawing})
	for _, tc := range []struct {
		name string
		at   func(renewed int) (resized bool, err error) // what comes of it from the change on
		want store.MessageOutcome                        // once a key was pressed
	}{
		{"another dialog is there", func(int) (bool, error) {
			k.view = openDialog(chat.Question{Text: "Delete it all?", Options: colour.Options}).view()
			return false, nil
		}, store.MessageUnconfirmed},
		{"tmux fails from then on", func(int) (bool, error) { return false, broken }, store.MessageUnconfirmed},
		{"tmux fails once", func(since int) (bool, error) {
			if since == 0 {
				return false, broken
			}
			return false, nil
		}, store.MessageDelivered},
		{"the agent draws it all anew once", func(since int) (bool, error) {
			if since > 0 {
				return false, nil
			}
			drawn := time.Now().Add(drawing)
			k.onView = func(v harness.Screen) harness.Screen {
				if time.Now().Before(drawn) {
					return clipped(v, 6)
				}
				return v
			}
			return true, nil
		}, store.MessageDelivered},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changes := 0
			for from := 1; ; from++ {
				d := openDialog(colour, sizes)
				ref := k.asking(t, d)
				k.terminalRows, k.terminalCols = 10, 80
				renewed, typed := 0, -1
				k.onKeep = func() (bool, error) {
					if renewed++; renewed < from {
						return false, nil
					}
					if typed < 0 {
						typed = len(k.keys) + len(k.pastes)
					}
					return tc.at(renewed - from)
				}
				m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, []QuestionAnswer{{Own: words(150)}, {Choices: []int{1}}})
				if err != nil || k.lentRows != 0 {
					t.Fatalf("change %d: %v, still has %d rows", from, err, k.lentRows)
				}
				if typed < 0 {
					break // it was done before
				}
				changes++
				want := tc.want
				if want == store.MessageUnconfirmed && typed == 0 {
					want = store.MessageRefused
				}
				if now := len(k.keys) + len(k.pastes); m.Outcome != want || want != store.MessageDelivered && now != typed {
					t.Fatalf("change %d: outcome %q, want %q; %d keys and pastes, %d after it: %q", from, m.Outcome, want, typed, now-typed, k.keys)
				}
			}
			if changes < 10 {
				t.Errorf("only %d changes", changes)
			}
		})
	}
}

func TestDeclineQuestionInALowTerminal(t *testing.T) {
	k := newTalk(t)
	tall := sizes
	tall.Text = words(900)
	d := openDialog(tall, colour)
	ref := k.asking(t, d)
	k.terminalRows, k.terminalCols = 10, 80
	m, err := k.DeclineFromChat(ctx, k.row.ID, ref)
	if err != nil || m.Outcome != store.MessageDelivered || fmt.Sprint(k.keys) != "[Escape]" || k.lent != 1 || k.lentRows != 0 {
		t.Fatalf("outcome %q %q, %v; pressed %q, borrowed %d, has %d", m.Outcome, m.Reason, err, k.keys, k.lent, k.lentRows)
	}
}

// Whoever has just typed in the terminal is waited for a moment.
func TestAnswerQuestionAfterTyping(t *testing.T) {
	k := newTalk(t)
	// The first two attempts are refused by the fake, even on a slow runner.
	shorten(t, map[*time.Duration]time.Duration{&quietWait: time.Second})
	d := openDialog(colour, sizes)
	ref := k.asking(t, d)
	k.terminalRows, k.terminalCols, k.inUse = 10, 80, true
	k.onLend = func() { k.inUse = k.lendAsked < 3 }
	m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, []QuestionAnswer{{Choices: []int{0}}, {Choices: []int{1}}})
	if err != nil || m.Outcome != store.MessageDelivered || k.lendAsked != 3 || k.lent != 1 || k.lentRows != 0 {
		t.Fatalf("outcome %q %q, %v; borrow attempts %d, borrowed %d", m.Outcome, m.Reason, err, k.lendAsked, k.lent)
	}
}

// The fake terminal of the tests cuts a dialog as Claude does.
func TestClipped(t *testing.T) {
	v := openDialog(colour).view()
	if clipped(v, 40).Styled != v.Styled {
		t.Error("a high terminal loses rows")
	}
	low := clipped(v, 6)
	if _, ok := readQuestionPage(low); ok || len(low.Rows()) != 6 || !strings.Contains(low.Styled, "more lines") {
		t.Errorf("a low one shows %q", low.Styled)
	}
}

// lendRows behaves as tmux does with a terminal of terminalRows by terminalCols.
func (f *tap) LendRows(_ context.Context, _ tmux.Pane, needed, high func(cols int) int) (*tmux.RowLoan, error) {
	f.lendAsked++
	if f.onLend != nil {
		f.onLend()
	}
	rows := high(f.terminalCols)
	switch {
	case f.terminalRows == 0 || f.terminalRows >= needed(f.terminalCols):
		return nil, nil
	case f.lendErr != nil:
		return nil, f.lendErr
	case f.inUse:
		return nil, tmux.ErrInUse
	}
	f.lent++
	f.lentRows = rows
	return &tmux.RowLoan{
		Keep: func() (resized bool, err error) {
			if f.onKeep != nil {
				if resized, err = f.onKeep(); err != nil {
					f.lentRows = 0 // as tmux.LendRows does then
					return false, err
				}
			}
			resized = resized || f.lentRows != rows
			f.lentRows = rows
			return resized, nil
		},
		GiveBack: func() error { f.lentRows = 0; return nil },
	}, nil
}

// clipped is what Claude draws of a dialog in a window of so many rows: its end, and how much is missing.
func clipped(v harness.Screen, rows int) harness.Screen {
	all := strings.Split(v.Styled, "\n")
	from := 0
	for i, row := range all {
		if strings.HasPrefix(row, harness.Rule) && from == 0 {
			from = i
		}
	}
	if len(all)-from <= rows {
		return v
	}
	footer := len(all) - 1
	for !strings.Contains(all[footer], "esc to cancel") {
		footer--
	}
	left := footer - max(0, rows-1-(len(all)-footer))
	out := append([]string{}, all[left:footer]...)
	out = append(out, fmt.Sprintf(" ↑ %d more lines", left-from))
	v.Styled = strings.Join(append(out, all[footer:]...), "\n")
	return v
}
