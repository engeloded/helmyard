package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// Plan is what a session's agent wants to do, and waits for the user's approval of.
type Plan struct {
	// ID tells it from the plan before and the next one. It is "" when it is not known to
	// be the one on the agent's screen, and nothing can be answered then.
	ID   string `json:"id"`
	Text string `json:"text"`
	// Cut says that the text is longer than what is here.
	Cut bool `json:"cut,omitempty"`
	// Choices are the agent's own, none when they can only be made in the terminal.
	Choices []PlanChoice `json:"choices"`
	// Clipped says that the agent's screen has no room for its choices.
	Clipped bool `json:"clipped,omitempty"`
	// MaybeAnswered says of a plan without an id that the user may have answered it already.
	MaybeAnswered bool `json:"maybeAnswered,omitempty"`
	// Reading names this one look at the screen. An answer comes with it.
	Reading string `json:"reading"`
}

// PlanChoice is one of the agent's numbered lines.
type PlanChoice struct {
	Number int    `json:"number"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	// Own says that it takes the user's own words.
	Own bool `json:"own,omitempty"`
}

// PlanAnswer is what the user chose for a plan.
type PlanAnswer struct {
	Plan string `json:"plan"`
	// Number is the choice and Label what the user saw there. 0 closes the dialog.
	Number int    `json:"number"`
	Label  string `json:"label"`
	// Own are the user's words, for a choice that takes them.
	Own string `json:"own"`
	// Reading is the look at the screen that the user chose by.
	Reading string `json:"reading"`
}

// PlanToApprove is the plan that the session's agent asks about. One that is not known to
// be on the agent's screen has its text, for the user to compare, but no id and no choices.
func (s *Supervisor) PlanToApprove(ctx context.Context, id string) (Plan, error) {
	unknown := Plan{Choices: []PlanChoice{}}
	file, err := s.Conversation(ctx, id)
	if err != nil {
		return Plan{}, err
	}
	to, refusal, err := s.dialogRecipient(ctx, id)
	if err != nil || refusal != "" {
		return unknown, err
	}
	shown, at, err := s.viewWithRoom(ctx, id, to)
	unknown.Reading = s.answered.name(at)
	if err != nil {
		return Plan{}, err
	}
	page, ok := readPlanPage(shown)
	plan, err := chat.Proposed(file)
	if err != nil || plan.ID == "" {
		return unknown, err
	}
	matches := ok && page.shows(plan.Text, plan.File)
	if !matches || page.clipped {
		if choices := s.choicesWithRoom(ctx, id, to, shown, file, plan, matches); choices != nil {
			return Plan{ID: plan.ID, Text: plan.Text, Cut: plan.Cut, Choices: choices, Reading: unknown.Reading}, nil
		}
	}
	if !matches {
		answer, err := chat.AnswerTo(file, plan)
		if err != nil || answer == chat.PlanAnswered {
			return unknown, err
		}
		unknown.Text, unknown.Cut, unknown.MaybeAnswered = plan.Text, plan.Cut, answer != chat.PlanOpen
		return unknown, nil
	}
	out := Plan{ID: plan.ID, Text: plan.Text, Cut: plan.Cut, Choices: []PlanChoice{}, Clipped: page.clipped, Reading: unknown.Reading}
	if page.clipped {
		return out, nil // their numbers and words are not known
	}
	out.Choices = page.offers()
	return out, nil
}

// offers are the choices as Chat shows them.
func (p planPage) offers() []PlanChoice {
	out := make([]PlanChoice, len(p.choices))
	for i, c := range p.choices {
		out[i] = PlanChoice{Number: i + 1, Label: c.label, Detail: c.detail, Own: i+1 == p.own}
	}
	return out
}

// AnswerPlan makes the user's choice in the agent's dialog about a plan. Before each key the plan
// must still be the one the user read, and the dialog on the screen the one about it. One that can
// have its answer already, from another tab or device, gets no second one.
func (s *Supervisor) AnswerPlan(ctx context.Context, id string, a PlanAnswer) (store.SessionMessage, error) {
	ctx = context.WithoutCancel(ctx)
	m := store.SessionMessage{SessionID: id}
	a.Own = strings.Join(strings.Fields(a.Own), " ")
	if len([]rune(a.Own)) > maxAnswerRunes {
		return store.SessionMessage{}, fmt.Errorf("%w: it is too long", ErrBadAnswer)
	}
	file, err := s.Conversation(ctx, id)
	if err != nil {
		return store.SessionMessage{}, err
	}
	to, release, refusal, err := s.takeKeys(ctx, id)
	if err != nil {
		return store.SessionMessage{}, err
	}
	if refusal != "" {
		return refusedAnswer(m, refusal), nil
	}
	defer release()
	shown, err := s.viewPrompt(ctx, to, true)
	if err != nil {
		return store.SessionMessage{}, err
	}
	if refusal := elsewhere(shown); refusal != "" {
		return refusedAnswer(m, refusal), nil
	}
	rows := shown.Rows()
	taken, known := s.answered.taken(a.Reading)
	if !known {
		return refusedAnswer(m, store.RefusedQuestion), nil
	}
	if s.answered.has(id, dialogPart(rows), taken) {
		return refusedAnswer(m, store.RefusedAnswered), nil
	}
	pressed := func() {}
	if plan, err := chat.Proposed(file); err == nil && plan.ID != "" && plan.ID == a.Plan && !fullPlan(shown, plan) && !isAnswered(file, plan) {
		full, giveBack, err := s.borrowRoom(ctx, id, to, shown, plan)
		if giveBack != nil {
			defer giveBack()
			pressed = giveBack
		}
		if errors.Is(err, tmux.ErrInUse) {
			return refusedAnswer(m, store.RefusedBusy), nil
		}
		if err != nil {
			return store.SessionMessage{}, err
		}
		if s.answered.has(id, dialogPart(full.Rows()), taken) {
			return refusedAnswer(m, store.RefusedAnswered), nil
		}
	}
	d := &planDialog{ctx: ctx, input: s.input, to: to, conversation: file, answer: a,
		exited:  func() bool { return s.agentLeft(ctx, to) },
		pressed: pressed,
		ends:    func(p planPage) { s.answered.note(id, p.part, time.Now()) },
	}
	switch err := d.choose(); {
	case err == nil:
		m.Outcome = store.MessageDelivered
	case !d.touched && errors.Is(err, errDialogChanged):
		return refusedAnswer(m, store.RefusedQuestion), nil
	case !d.touched:
		return store.SessionMessage{}, err
	default:
		log.Printf("answer plan: session=%s: %v", id, err)
		m.Outcome = store.MessageUnconfirmed
	}
	return m, nil
}

// planDialog is the dialog about one plan on an agent's screen.
type planDialog struct {
	ctx   context.Context
	input input
	to    recipient
	// conversation has the plan, and what became of the user's own words.
	conversation chat.File
	answer       PlanAnswer
	exited       func() bool
	// ends takes note of the page on which a key was pressed that can end the dialog.
	ends func(planPage)
	// pressed follows the last key. The agent needs no room any more.
	pressed func()
	// touched says that a key was pressed.
	touched bool
}

func (d *planDialog) choose() error {
	a := d.answer
	if a.Number == 0 {
		return d.finish("Escape", d.fits)
	}
	p, err := d.check("choice", d.fits)
	if err != nil {
		return err
	}
	if a.Number == p.own {
		if a.Own == "" {
			return fmt.Errorf("%w: it needs words", ErrBadAnswer)
		}
		return d.write(a.Own, p)
	}
	if a.Own != "" {
		return fmt.Errorf("%w: this choice takes no words", ErrBadAnswer)
	}
	if p.cursor == p.own { // a digit would be text there
		if err := d.clear(); err != nil {
			return err
		}
		if err := d.press("Up", d.onOwn); err != nil {
			return err
		}
		if err := d.await("another choice", d.offOwn); err != nil {
			return err
		}
	}
	return d.finish(strconv.Itoa(a.Number), d.offOwn)
}

// fits reports that the choice is there as the user saw it. With some of them left out nobody saw
// them all.
func (d *planDialog) fits(p planPage) bool {
	n := d.answer.Number
	return !p.clipped && (n == 0 || n > 0 && n <= len(p.choices) && harness.Bare(p.choices[n-1].label) == harness.Bare(d.answer.Label))
}

func (d *planDialog) onOwn(p planPage) bool  { return d.fits(p) && p.own > 0 && p.cursor == p.own }
func (d *planDialog) offOwn(p planPage) bool { return d.fits(p) && p.cursor != p.own }
func (d *planDialog) empty(p planPage) bool  { return d.onOwn(p) && p.draft == "" }

// clear empties the line for the user's words, which has the cursor.
func (d *planDialog) clear() error {
	if err := d.press("C-u", d.onOwn); err != nil {
		return err
	}
	return d.await("empty line", d.empty)
}

// write sends the plan back with the user's words.
func (d *planDialog) write(text string, p planPage) error {
	before, err := os.Stat(d.conversation.Path)
	if err != nil {
		return err
	}
	if p.cursor != p.own { // else the digit would be text
		if err := d.press(strconv.Itoa(p.own), d.offOwn); err != nil {
			return err
		}
		if err := d.await("line to write on", d.onOwn); err != nil {
			return err
		}
	}
	if err := d.clear(); err != nil {
		return err
	}
	if _, err := d.check("line to write on", d.empty); err != nil {
		return err
	}
	if err := d.input.Paste(d.ctx, d.to.pane, text); err != nil {
		return err
	}
	written := func(p planPage) bool { return d.onOwn(p) && harness.Bare(p.draft) == harness.Bare(text) }
	if err := d.await("words", written); err != nil {
		return err
	}
	if err := d.pressLast("Enter", written); err != nil {
		return err
	}
	// The dialog is gone too when someone else closed it.
	return d.until("the conversation has no answer", answerWait, func() (bool, error) {
		return chat.SentBack(d.conversation, before.Size(), text)
	})
}

// finish presses the key that closes the dialog, and waits for that.
func (d *planDialog) finish(key string, where func(planPage) bool) error {
	if err := d.pressLast(key, where); err != nil {
		return err
	}
	return d.until("the dialog is still there", answerWait, func() (bool, error) {
		v, err := d.input.View(d.ctx, d.to.pane)
		if err != nil {
			return false, err
		}
		if p, ok := readPlanPage(v); ok {
			return !p.clipped && !d.fits(p), nil // in a low window it can be the same one
		}
		return withoutPlan(v), nil
	})
}

// withoutPlan reports that the screen can be read and has something else than a plan: the message
// box, or another dialog.
func withoutPlan(v harness.Screen) bool {
	if v.Scrolled || v.Side != harness.SideNone || elsewhere(v) != "" {
		return false
	}
	rows, no := dialogIn(v)
	if slices.ContainsFunc(rows, planFooter.MatchString) {
		return false // the rest of the plan has no room
	}
	return boxShown(v) || no == "" && !slices.ContainsFunc(dialogPart(rows), planAsked.MatchString)
}

func (d *planDialog) press(key string, where func(planPage) bool) error {
	_, err := d.pressOn(key, where)
	return err
}

// pressLast presses a key that can end the dialog.
func (d *planDialog) pressLast(key string, where func(planPage) bool) error {
	p, err := d.pressOn(key, where)
	if p.part != nil {
		d.ends(p) // also when it is not known whether the key came there
		d.pressed()
	}
	return err
}

// pressOn returns the page on which the key was pressed.
func (d *planDialog) pressOn(key string, where func(planPage) bool) (planPage, error) {
	p, err := d.check("page for "+key, where)
	if err != nil {
		return planPage{}, err
	}
	d.touched = true
	return p, d.input.Press(d.ctx, d.to.pane, key)
}

// check reports whether the agent still waits for this plan and its screen is right. The screen
// comes last, so that nothing is between it and the key.
func (d *planDialog) check(name string, where func(planPage) bool) (planPage, error) {
	plan, err := chat.Proposed(d.conversation)
	if err != nil {
		return planPage{}, err
	}
	if plan.ID == "" || plan.ID != d.answer.Plan || d.exited() {
		return planPage{}, fmt.Errorf("%w: the plan is another one, or none", errDialogChanged)
	}
	v, err := d.input.View(d.ctx, d.to.pane)
	if err != nil {
		return planPage{}, err
	}
	p, ok := readPlanPage(v)
	if v.Scrolled || !ok || !p.shows(plan.Text, plan.File) || !where(p) {
		return planPage{}, fmt.Errorf("%w: no %s", errDialogChanged, name)
	}
	return p, nil
}

// await looks until the screen shows what a key should lead to. The name is for the log.
func (d *planDialog) await(name string, is func(planPage) bool) error {
	return d.until("no "+name, dialogWait, func() (bool, error) {
		v, err := d.input.View(d.ctx, d.to.pane)
		if err != nil {
			return false, err
		}
		p, ok := readPlanPage(v)
		return ok && is(p), nil
	})
}

func (d *planDialog) until(otherwise string, wait time.Duration, is func() (bool, error)) error {
	for deadline := time.Now().Add(wait); ; time.Sleep(dialogPoll) {
		done, err := is()
		if err != nil || done {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: %s", errDialogChanged, otherwise)
		}
	}
}
