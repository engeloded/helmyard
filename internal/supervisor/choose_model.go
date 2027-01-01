package supervisor

import (
	"cmp"
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/tmux"
)

// ModelOutcome is what came of choosing a model.
type ModelOutcome string

const (
	// ModelChanged means that the agent says it runs with it, in this session only.
	ModelChanged ModelOutcome = "changed"
	// ModelKept means that its menu was not as expected, so it was closed without a choice.
	ModelKept ModelOutcome = "kept"
	// ModelUnconfirmed means that the choice was made, but the agent was not seen to confirm it.
	ModelUnconfirmed ModelOutcome = "unconfirmed"
	// ModelOpen means that the menu can still be there, and that the choice is not certain.
	ModelOpen ModelOutcome = "open"
	// ModelRefused means that nothing was typed, for the given reason.
	ModelRefused ModelOutcome = "refused"
	// ModelAsks means that the agent asks before it takes the choice. Its question stays open for
	// AnswerModelQuestion, and nothing is changed until then.
	ModelAsks ModelOutcome = "asks"
	// ModelGone means that the question to answer is not on the screen any more: nothing was typed.
	ModelGone ModelOutcome = "gone"
)

type ModelResult struct {
	Outcome ModelOutcome
	Reason  store.MessageRefusal // "" unless refused
	// Effort is what the agent has after the change, "" when that is not known.
	Effort string
	// Question is what the agent asked, nil unless it asks.
	Question *harness.ModelQuestion
}

const (
	// maxMenuSteps bounds the way through the menu.
	maxMenuSteps = 60
	// maxMenuEscapes closes a menu that is on its second page.
	maxMenuEscapes = 4
)

// modelProofWait is how long the agent may take to say what it runs with after the choice.
var modelProofWait = 5 * time.Second

// ChooseModel changes the model of the session, and of no other: it goes through the menu of the
// agent, where alone that can be said. Every key follows a look at the screen that proves what it
// does there. When one does not, the menu is closed again. A model that the menu is without is
// ModeUnsure: the user has to confirm RestartWithModel. What the agent asks about the choice is
// left to the user too, see AnswerModelQuestion.
func (s *Supervisor) ChooseModel(ctx context.Context, id, modelID, effort string) (ModelResult, error) {
	// Someone who hangs up must not leave the menu open.
	ctx = context.WithoutCancel(ctx)
	models, err := s.Models(ctx, id)
	if err != nil {
		return ModelResult{}, err
	}
	at := slices.IndexFunc(models, func(m harness.Model) bool { return m.ID == modelID })
	if at < 0 || effort != "" && !slices.Contains(models[at].Efforts, effort) {
		return ModelResult{}, ErrNoModel
	}
	if models[at].Restart {
		return ModelResult{Outcome: ModeUnsure}, nil
	}
	release, ok := s.holdKeys(id)
	if !ok {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedBusy}, nil
	}
	defer release()
	e := settingsErrand(harness.ModelMenuCommand)
	to, refusal, err := s.idleRecipient(ctx, id, e)
	if err != nil {
		log.Printf("choose model: session=%s check failed: %v", id, err)
		refusal = store.RefusedUnchecked
	}
	if refusal != "" {
		return ModelResult{Outcome: ModelRefused, Reason: refusal}, nil
	}
	before, err := s.input.View(ctx, to.pane)
	if err != nil {
		return ModelResult{Outcome: ModelRefused, Reason: store.RefusedUnchecked}, nil
	}
	// Chat shows no dialog that opens and closes by itself.
	s.choosing.Store(id, true)
	s.said.forget(id)
	s.asked.Delete(id)
	defer s.choosing.Delete(id)
	menu := modelMenu{s: s, to: to, before: before.Rows(), models: harness.ModelsOf(to.row.Harness), want: harness.ModelChoice{Model: models[at], Effort: effort}}
	if outcome := s.openSettings(ctx, to, e); outcome != "" {
		return ModelResult{Outcome: outcome}, nil
	}
	outcome, taken, question := menu.walk(ctx)
	if outcome == ModelAsks {
		s.asked.Store(id, &askedChoice{menu: menu, question: *question, taken: taken})
		return ModelResult{Outcome: outcome, Question: question}, nil
	}
	return s.choiceMade(to.row, menu.want, outcome, taken), nil
}

// choiceMade is what came of a walk through the menu, once nothing is asked any more.
func (s *Supervisor) choiceMade(row store.Session, want harness.ModelChoice, outcome ModelOutcome, taken string) ModelResult {
	if outcome != ModelChanged {
		return ModelResult{Outcome: outcome}
	}
	s.keepChoice(row, want.Model.ID, want.Effort)
	return ModelResult{Outcome: outcome, Effort: cmp.Or(want.Effort, taken)}
}

func settingsErrand(command string) errand {
	return errand{text: command, over: atAnyTime, byUser: true, atOnce: true, settingsMenu: command != ""}
}

func (s *Supervisor) openSettings(ctx context.Context, to recipient, e errand) ModelOutcome {
	if err := s.submit(ctx, to, e); err != nil {
		log.Printf("choose settings: session=%s: menu not opened: %v", to.row.ID, err)
		if errors.Is(err, tmux.ErrNotSubmitted) && s.discardSettingsCommand(ctx, to, e.text) {
			return ModelKept
		}
		return ModelUnconfirmed
	}
	return ""
}

// discardSettingsCommand erases only the command at the cursor. If another
// screen appears after that key, it receives no cleanup input.
func (s *Supervisor) discardSettingsCommand(ctx context.Context, to recipient, command string) bool {
	shown, err := s.input.View(ctx, to.pane)
	if err != nil || harness.BoxLabel(shown) != to.boxLabel || !harness.ComposerHasCommand(shown, command) {
		return false
	}
	if err := s.input.Press(ctx, to.pane, "C-u"); err != nil {
		return false
	}
	for deadline := time.Now().Add(dialogWait); time.Now().Before(deadline); time.Sleep(dialogPoll) {
		shown, err = s.input.View(ctx, to.pane)
		if err != nil || harness.BoxLabel(shown) != to.boxLabel {
			return false
		}
		if harness.ReadComposer(shown) == harness.ComposerEmpty {
			return true
		}
		if !harness.ComposerHasCommand(shown, command) {
			return false
		}
	}
	return false
}

// defaultModel is what Claude calls no choice of a model.
const defaultModel = "default"

// keepChoice has a session that was started with a model or an effort resume with this one instead.
// Of another session the agent keeps what it keeps.
func (s *Supervisor) keepChoice(row store.Session, model, effort string) {
	if row.Model == "" && row.Effort == "" {
		return
	}
	if model == defaultModel {
		model = ""
	}
	if _, err := s.cfg.Store.SetModel(row.ID, model, effort); err != nil {
		log.Printf("choose model: session=%s: a resume will not have it: %v", row.ID, err)
	}
}

// modelMenu is the way through the menu of one agent.
type modelMenu struct {
	s      *Supervisor
	to     recipient
	models harness.Models
	want   harness.ModelChoice
	before []string
	// part is what the screen has of a menu that can stand over the message box, nil for a menu that
	// takes its place.
	part func(rows []string) []string
}

// walk makes the choice. effort is the one that the menu had for it, "" when it did not tell.
// question is set when the outcome is ModelAsks, and is then still on the screen.
func (m modelMenu) walk(ctx context.Context) (outcome ModelOutcome, effort string, question *harness.ModelQuestion) {
	return m.walkFrom(ctx, "", false)
}

// walkFrom goes on in a menu that is open. last is the part of it that was there before the latest
// key, and chosen says that the choice was made with an earlier one.
func (m modelMenu) walkFrom(ctx context.Context, last string, chosen bool) (outcome ModelOutcome, effort string, question *harness.ModelQuestion) {
	for range maxMenuSteps {
		at, ok := m.settled(ctx, last)
		if !ok || at.place != placeMenu {
			break
		}
		if m.models.Asked != nil && !m.want.Confirmed {
			if question = m.models.Asked(at.rows); question != nil {
				// Going back and choosing again would have the agent note that in the conversation,
				// which it sends with the next message.
				return ModelAsks, effort, question
			}
		}
		key, chooses := m.models.NextKey(at.rows, m.want)
		if key == "" {
			if m.want.Model.Name != "" {
				log.Printf("choose model: session=%s: the menu has no way to %s %s", m.to.row.ID, m.want.Model.Name, m.want.Effort)
			}
			break
		}
		if err := m.s.input.Press(ctx, m.to.pane, key); err != nil {
			log.Printf("choose model: session=%s: %v", m.to.row.ID, err)
			break
		}
		last, chosen = at.part, chosen || chooses
		if chooses && m.models.MenuEffort != nil {
			effort = m.models.MenuEffort(at.rows, m.want.Model)
		}
	}
	switch left, closed := m.close(ctx); {
	case !closed:
		log.Printf("choose model: session=%s: the menu can still be open", m.to.row.ID)
		return ModelOpen, "", nil
	case left || !chosen:
		return ModelKept, "", nil
	case m.confirmed(ctx):
		return ModelChanged, effort, nil
	}
	return ModelUnconfirmed, "", nil
}

// menuPlace is what the screen shows while someone goes through the menu.
type menuPlace int

const (
	// placeUnclear can be the menu: half drawn, or too small to tell.
	placeUnclear menuPlace = iota
	placeMenu
	placeBox
	// placeOther is certainly something else, where Escape is not ours to press.
	placeOther
)

// menuScreen is what counts of a screen: all of it, and the part that is the menu, which is empty
// anywhere else.
type menuScreen struct {
	place menuPlace
	rows  []string
	part  string
}

func (m modelMenu) look(ctx context.Context) (menuScreen, error) {
	shown, err := m.s.input.View(ctx, m.to.pane)
	if err != nil {
		return menuScreen{}, err
	}
	rows := shown.Rows()
	at := menuScreen{rows: rows}
	if m.part != nil {
		// The box can be in sight below such a menu, but only an empty one with the cursor takes keys:
		// a message above the menu can look like one that holds text.
		switch box, part := harness.ReadComposer(shown), m.part(rows); {
		case shown.Scrolled || elsewhere(shown) != "":
			at.place = placeOther
		case box == harness.ComposerEmpty:
			at.place = placeBox
		case part != nil:
			at.place, at.part = placeMenu, strings.Join(part, "\n")
		case box != harness.ComposerMissing:
			at.place = placeBox
		default:
			if _, noDialog := dialogIn(shown); noDialog == "" {
				at.place = placeOther
			}
		}
		return at, nil
	}
	_, noDialog := dialogIn(shown)
	isMenu := m.models.MenuShown(rows)
	switch {
	case shown.Scrolled || elsewhere(shown) != "":
		at.place = placeOther
	case boxShown(shown):
		at.place = placeBox
	case isMenu: // also where a small screen leaves out how to leave it
		at.place, at.part = placeMenu, strings.Join(dialogPart(rows), "\n")
	case noDialog == "":
		at.place = placeOther
	}
	return at, nil
}

// settled waits until the screen has the menu or the message box, with something else than before,
// twice in a row: what is half drawn proves nothing. What moves above the menu does not count.
// Before the first menu, when before is empty, neither does the message box. ok is false when
// nothing of that comes.
func (m modelMenu) settled(ctx context.Context, before string) (at menuScreen, ok bool) {
	last := menuScreen{}
	for deadline := time.Now().Add(dialogWait); time.Now().Before(deadline); time.Sleep(dialogPoll) {
		at, err := m.look(ctx)
		if err != nil {
			return menuScreen{}, false
		}
		known := at.place == placeBox && before != "" || at.place == placeMenu && at.part != before
		if known && at.place == last.place && at.part == last.part {
			return at, true
		}
		if last = (menuScreen{}); known {
			last = at
		}
	}
	return menuScreen{}, false
}

// close sends Escape only while the settings menu visibly owns the keys. On
// any other screen it can interrupt a turn or answer an unrelated dialog.
func (m modelMenu) close(ctx context.Context) (left, closed bool) {
	last := "any"
	for range maxMenuEscapes {
		at, ok := m.settled(ctx, last)
		if !ok {
			var err error
			if at, err = m.look(ctx); err != nil {
				return left, false
			}
		}
		if at.place == placeBox {
			return left, true
		}
		if at.place != placeMenu {
			return left, false
		}
		if err := m.s.input.Press(ctx, m.to.pane, "Escape"); err != nil {
			return left, false
		}
		left, last = true, at.part
	}
	at, ok := m.settled(ctx, last)
	return left, ok && at.place == placeBox
}

// confirmed waits until the agent says that it runs with the choice.
func (m modelMenu) confirmed(ctx context.Context) bool {
	for deadline := time.Now().Add(modelProofWait); time.Now().Before(deadline); time.Sleep(dialogPoll) {
		if at, err := m.look(ctx); err == nil && at.place == placeBox && m.models.Chosen(m.before, at.rows, m.want) {
			return true
		}
	}
	return false
}
