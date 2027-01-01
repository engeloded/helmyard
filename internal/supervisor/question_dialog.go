package supervisor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
)

// questionDialog is the dialog of questions on an agent's screen. Each has a page with its
// options by number and one more for the user's own words. A choice of one goes on to the next
// page by itself. After several questions comes a page with all answers.
//
// A key means something else on any other screen. So before each one the question must still be
// open in the conversation, its agent alive, and the page exactly the one the key is for.
type questionDialog struct {
	ctx       context.Context
	input     input
	to        recipient
	questions []chat.Question
	asked     func() (chat.Asked, error)
	exited    func() bool
	room      *questionRoom
	// touched says that a key was pressed that can change an answer.
	touched bool
}

type pageCheck func(questionPage) bool

func (d *questionDialog) answer(answers []QuestionAnswer) error {
	if err := d.toFirst(); err != nil {
		return err
	}
	for i, q := range d.questions {
		var err error
		if q.Multi {
			err = d.fillSeveral(i, answers[i])
		} else {
			err = d.fillOne(i, answers[i])
		}
		if err != nil {
			return err
		}
	}
	if len(d.questions) > 1 {
		sums := func(p questionPage) bool { return p.sums(d.questions, answers) }
		if err := d.await("page with these answers", sums); err != nil {
			return err
		}
		if err := d.press("1", sums); err != nil {
			return err
		}
	}
	return d.confirm(func(asked chat.Asked) bool { return holdsAnswers(asked, answers) })
}

func (d *questionDialog) decline() error {
	if err := d.await("dialog", d.has); err != nil {
		return err
	}
	if err := d.press("Escape", d.has); err != nil {
		return err
	}
	return d.confirm(func(asked chat.Asked) bool {
		return asked.Interrupted || asked.Result != nil && len(asked.Result.Answers) == 0
	})
}

// holdsAnswers reports that the conversation has these answers, each to its question.
func holdsAnswers(asked chat.Asked, answers []QuestionAnswer) bool {
	if asked.Result == nil || len(asked.Result.Answers) != len(answers) {
		return false
	}
	for i, q := range asked.Questions {
		if !slices.ContainsFunc(asked.Result.Answers, func(a chat.Answer) bool {
			return a.Question == q.Text && slices.ContainsFunc(answers[i].written(q), func(text string) bool { return harness.Bare(text) == harness.Bare(a.Answer) })
		}) {
			return false
		}
	}
	return true
}

// confirm waits for what the conversation says of the question. The screen proves nothing: the
// dialog is gone too when someone else answered, or when the agent ended.
func (d *questionDialog) confirm(is func(chat.Asked) bool) error {
	d.room.close() // no other key follows
	for deadline := time.Now().Add(answerWait); ; time.Sleep(dialogPoll) {
		asked, err := d.asked()
		switch {
		case err != nil:
			return err
		case is(asked):
			return nil
		case !asked.Open():
			return fmt.Errorf("%w: the conversation has another end of it", errDialogChanged)
		case time.Now().After(deadline):
			return fmt.Errorf("%w: the conversation has no answer", errDialogChanged)
		}
	}
}

// has reports that any page of the dialog is on the screen.
func (d *questionDialog) has(p questionPage) bool {
	return d.pageOf(p) >= 0
}

// pageOf is the place of a page, after all questions for the last one, and -1 for a page of
// another dialog.
func (d *questionDialog) pageOf(p questionPage) int {
	if len(d.questions) > 1 && p.isLast() {
		return len(d.questions)
	}
	return slices.IndexFunc(d.questions, p.asks)
}

// on is a check for the page of a question, with the cursor where a digit chooses.
func (d *questionDialog) on(i int, also ...pageCheck) pageCheck {
	return func(p questionPage) bool {
		return p.asks(d.questions[i]) && p.cursor < len(p.lines) && !slices.ContainsFunc(also, func(is pageCheck) bool { return !is(p) })
	}
}

// at is a check for the page of a question, with the cursor on a line.
func (d *questionDialog) at(i, line int, also ...pageCheck) pageCheck {
	return func(p questionPage) bool {
		return p.asks(d.questions[i]) && p.cursor == line && !slices.ContainsFunc(also, func(is pageCheck) bool { return !is(p) })
	}
}

// toFirst goes to the first question. Someone may have looked at another in the terminal.
func (d *questionDialog) toFirst() error {
	if err := d.await("dialog", d.has); err != nil {
		return err
	}
	p, err := d.look()
	if err != nil {
		return err
	}
	for i := d.pageOf(p); i > 0; i-- {
		leftFrom := pageCheck(questionPage.isLast)
		if i < len(d.questions) {
			leftFrom = d.on(i)
		}
		if err := d.key("Left", leftFrom); err != nil {
			return err
		}
		if err := d.await("page before", d.on(i-1)); err != nil {
			return err
		}
	}
	return nil
}

// fillOne answers a question that takes one answer. That leads on by itself.
func (d *questionDialog) fillOne(i int, a QuestionAnswer) error {
	if err := d.await("question", d.on(i)); err != nil {
		return err
	}
	if a.Own == "" {
		return d.press(strconv.Itoa(a.Choices[0]+1), d.on(i))
	}
	own := len(d.questions[i].Options) + 1
	if err := d.press(strconv.Itoa(own), d.on(i)); err != nil {
		return err
	}
	if err := d.await("line to write on", d.at(i, own)); err != nil {
		return err
	}
	// Words from before are still there.
	if err := d.press("C-u", d.at(i, own)); err != nil {
		return err
	}
	empty := func(p questionPage) bool { return p.lines[own-1].text() == plain(ownWords) }
	if err := d.await("empty line", d.at(i, own, empty)); err != nil {
		return err
	}
	return d.write(i, a.Own, d.at(i, own, empty))
}

// fillSeveral answers a question that takes several, and goes on from there.
func (d *questionDialog) fillSeveral(i int, a QuestionAnswer) error {
	if err := d.await("question", d.on(i)); err != nil {
		return err
	}
	q := d.questions[i]
	own := len(q.Options) + 1
	for line := 1; line <= own; line++ {
		want := " "
		if line == own && a.Own != "" || line < own && a.chooses(line-1) {
			want = "✔"
		}
		marked := func(p questionPage) bool { return p.lines[line-1].mark == want }
		p, err := d.look()
		if err != nil {
			return err
		}
		if len(p.lines) == own && marked(p) {
			continue
		}
		if err := d.press(strconv.Itoa(line), d.on(i, func(p questionPage) bool { return !marked(p) })); err != nil {
			return err
		}
		if err := d.await("mark", d.on(i, marked)); err != nil {
			return err
		}
	}
	holds := func(p questionPage) bool { return p.holds(q, a) }
	way := d.at(i, own+1, holds)
	p, err := d.look()
	if err != nil {
		return err
	}
	if a.Own != "" && !d.on(i, holds)(p) { // not there from before
		// The cursor comes with the first letter.
		if err := d.write(i, a.Own, d.on(i, func(p questionPage) bool { return p.lines[own-1].text() == plain(ownWords) })); err != nil {
			return err
		}
	} else if err := d.press("Right", d.on(i, holds)); err != nil {
		return err
	} else if len(d.questions) > 1 {
		return nil // that was the way to the next page
	}
	if err := d.await("way on", way); err != nil {
		return err
	}
	return d.press("Enter", way)
}

// write puts the user's own words on their line and enters them.
func (d *questionDialog) write(i int, text string, where pageCheck) error {
	if err := d.check("line to write on", where); err != nil {
		return err
	}
	d.touched = true
	if err := d.input.Paste(d.ctx, d.to.pane, text); err != nil {
		return err
	}
	own := len(d.questions[i].Options) + 1
	written := d.at(i, own, func(p questionPage) bool { return p.lines[own-1].text() == plain(text) })
	if err := d.await("words", written); err != nil {
		return err
	}
	return d.press("Enter", written)
}

// press is key for one that can change an answer.
func (d *questionDialog) press(key string, where pageCheck) error {
	err := d.key(key, where)
	d.touched = d.touched || !errors.Is(err, errDialogChanged)
	return err
}

func (d *questionDialog) key(key string, where pageCheck) error {
	if err := d.check("page for "+key, where); err != nil {
		return err
	}
	return d.input.Press(d.ctx, d.to.pane, key)
}

// check reports whether the agent still waits for this question and its screen is right. The
// screen comes last, so that nothing is between it and the key.
func (d *questionDialog) check(name string, where pageCheck) error {
	asked, err := d.asked()
	if err != nil {
		return err
	}
	if !asked.Open() || d.exited() {
		return fmt.Errorf("%w: the question is over", errDialogChanged)
	}
	p, err := d.look()
	if err != nil {
		return err
	}
	if !where(p) {
		return fmt.Errorf("%w: no %s", errDialogChanged, name)
	}
	return nil
}

// look is the page on the screen, an empty one when it is not known.
func (d *questionDialog) look() (questionPage, error) {
	if !d.room.tend() {
		return questionPage{}, nil
	}
	v, err := d.input.View(d.ctx, d.to.pane)
	if err != nil {
		return questionPage{}, err
	}
	p, ok := readQuestionPage(v)
	d.room.note(ok || boxShown(v)) // the message box needs no room
	if !ok {
		return questionPage{}, nil
	}
	return p, nil
}

// await looks until the screen shows what a key should lead to. The name is for the log.
func (d *questionDialog) await(name string, is pageCheck) error {
	for deadline := time.Now().Add(dialogWait); ; time.Sleep(dialogPoll) {
		p, err := d.look()
		if err != nil {
			return err
		}
		if is(p) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: no %s", errDialogChanged, name)
		}
	}
}

func (a QuestionAnswer) chooses(option int) bool { return slices.Contains(a.Choices, option) }

// written is the answer as the agent writes it down. Own words with a comma can have quotes
// among several.
func (a QuestionAnswer) written(q chat.Question) []string {
	parts := a.parts(q)
	plainly := strings.Join(parts, ", ")
	if a.Own == "" || !q.Multi {
		return []string{plainly}
	}
	parts[len(parts)-1] = `"` + a.Own + `"`
	return []string{plainly, strings.Join(parts, ", ")}
}
