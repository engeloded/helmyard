package supervisor

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

var (
	// walkWait is how long the way to a line may take in all, while nobody else can type.
	walkWait = 10 * time.Second
	// answerDrawn is how long an agent may take to draw what Enter did.
	answerDrawn = 3 * time.Second
)

var (
	// These are how Chat reads the same list, see numbered in chatDialog.ts.
	choiceRow  = regexp.MustCompile(`^\s*([❯›]?)\s*([1-9])\.(?:\s+(.*))?$`)
	cursorMark = regexp.MustCompile(`^\s*[❯›]`)
	belowList  = regexp.MustCompile(`^\s*[❯›▸▾]|^\s*[↑↓]\s*$|^[─━═▔]{20}|▔$`)
)

// numberedChoice is what a dialog asks, and its numbered lines. It is told by its words alone: how
// they wrap and what the hints say can change with every step of the cursor.
type numberedChoice struct {
	// asked is all above the lines, and lines are their texts, without white space.
	asked string
	lines []string
	// at is the line that has the cursor, from 0.
	at int
}

// numberedChoiceIn reads the last list of a dialog. A command above it can have one too. It is not ok
// unless one of the lines has the cursor.
func numberedChoiceIn(part []string) (c numberedChoice, ok bool) {
	first := -1
	for i, row := range part {
		if m := choiceRow.FindStringSubmatch(row); m != nil && m[2] == "1" {
			first = i
		}
	}
	// The agent has one cursor. Another one means that a command or a message drew one of them.
	hasCursor := func(row string) bool { m := choiceRow.FindStringSubmatch(row); return m != nil && m[1] != "" }
	if first < 0 || slices.ContainsFunc(part[:first], hasCursor) {
		return numberedChoice{}, false
	}
	c = numberedChoice{asked: harness.Bare(strings.Join(part[:first], "\n")), at: -1}
	afterBlank := false
	for i, row := range part[first:] {
		m := choiceRow.FindStringSubmatch(row)
		switch {
		case m != nil && int(m[2][0]-'1') == len(c.lines):
			if m[1] != "" {
				if c.at >= 0 {
					return numberedChoice{}, false
				}
				c.at = len(c.lines)
			}
			c.lines = append(c.lines, harness.Bare(m[3]))
			afterBlank = false
		case harness.Bare(row) == "":
			afterBlank = true
		case afterBlank || belowList.MatchString(row):
			return c, c.at >= 0 && !slices.ContainsFunc(part[first+i:], cursorMark.MatchString)
		default:
			c.lines[len(c.lines)-1] += harness.Bare(row)
		}
	}
	return c, c.at >= 0
}

// asksSame reports that both ask the same, and mean the same with that line. Any other line can have
// changed: one that takes text can look different once the cursor has left it.
func (c numberedChoice) asksSame(other numberedChoice, line int) bool {
	return c.asked == other.asked && len(c.lines) == len(other.lines) && line < len(c.lines) && c.lines[line] == other.lines[line]
}

// chooseNumber takes the cursor to the line with that number and presses Enter there. The number itself
// is never typed: an agent can have a field for text in any line, and only sometimes takes a number
// for a choice. The screen is read after every step, and Enter comes only on that line, in a dialog
// that asks what the person saw.
func (s *Supervisor) chooseNumber(ctx context.Context, id string, d shownDialog, number string) (store.MessageRefusal, error) {
	saw, isSeen := numberedChoiceIn(d.rows)
	now, isThere := numberedChoiceIn(d.part)
	target := int(number[0] - '1')
	if !isSeen || !isThere || target >= len(saw.lines) || !slices.Equal(saw.lines, now.lines) || slices.ContainsFunc(d.rows, clippedRow.MatchString) {
		return store.RefusedQuestion, nil
	}
	asked, until := now, time.Now().Add(walkWait)
	for now.at != target {
		key, step := "Down", 1
		if target < now.at {
			key, step = "Up", -1
		}
		if err := s.step(ctx, id, d, key); err != nil {
			return "", err
		}
		next, part, err := s.awaitChoice(ctx, d, asked, target, now.at, until)
		if err != nil {
			return "", err
		}
		if part == nil {
			return store.RefusedQuestion, nil
		}
		if next.at != now.at+step {
			s.steps.arrived(id)
			return store.RefusedQuestion, nil
		}
		s.steps.arrived(id)
		now, d.part = next, part
	}
	if err := s.answer(ctx, id, d, "Enter"); err != nil {
		return "", err
	}
	return s.confirmChoice(ctx, d, now)
}

// awaitChoice waits until the cursor has left that line, and returns what the dialog is then: no
// rows when that does not come, or it asks something else.
func (s *Supervisor) awaitChoice(ctx context.Context, d shownDialog, asked numberedChoice, target, from int, until time.Time) (numberedChoice, []string, error) {
	deadline := time.Now().Add(dialogWait)
	if until.Before(deadline) {
		deadline = until
	}
	for ; ; time.Sleep(dialogPoll) {
		next, part, err := s.choiceNow(ctx, d)
		if err != nil {
			return numberedChoice{}, nil, err
		}
		// Anything else can be the same dialog, half drawn.
		if part != nil && next.at != from && next.asksSame(asked, target) {
			return next, part, nil
		}
		if time.Now().After(deadline) {
			return numberedChoice{}, nil, nil
		}
	}
}

// confirmChoice waits until the dialog is gone or another one. One that stays as it was has not taken
// the answer, as far as anybody can see: the agent can also have asked the very same again.
func (s *Supervisor) confirmChoice(ctx context.Context, d shownDialog, chosen numberedChoice) (store.MessageRefusal, error) {
	for deadline := time.Now().Add(answerDrawn); ; time.Sleep(dialogPoll) {
		now, part, err := s.choiceNow(ctx, d)
		if err != nil {
			return "", err
		}
		if part == nil || now.at != chosen.at || now.asked != chosen.asked || !slices.Equal(now.lines, chosen.lines) {
			return "", nil
		}
		if time.Now().After(deadline) {
			return store.RefusedUnanswered, nil
		}
	}
}

// choiceNow reads the dialog anew, no rows when there is none with numbered lines.
func (s *Supervisor) choiceNow(ctx context.Context, d shownDialog) (numberedChoice, []string, error) {
	shown, err := s.input.View(ctx, d.pane)
	if err != nil {
		return numberedChoice{}, nil, err
	}
	rows, no := d.look(shown)
	if no != "" {
		return numberedChoice{}, nil, nil
	}
	part := d.to.dialogBody(rows)
	c, ok := numberedChoiceIn(part)
	if !ok {
		return numberedChoice{}, nil, nil
	}
	return c, part, nil
}
