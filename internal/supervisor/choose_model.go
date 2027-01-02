package supervisor

import (
	"cmp"
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// ModelOutcome is what came of choosing a model.
type ModelOutcome string

const (
	// ModelChanged means that the agent says it runs with it, in this session only.
	ModelChanged ModelOutcome = "changed"
	// ModelKept means that its menu was not as expected, so it was closed without a choice.
	ModelKept ModelOutcome = "kept"
	// ModelUnopened means that the agent did not open its menu, and that its message box is as before.
	ModelUnopened ModelOutcome = "unopened"
	// ModelTyped means that the command for the menu was not sent, and can still be in the message box.
	ModelTyped ModelOutcome = "typed"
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
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return ModelResult{}, err
	}
	agent, menuKey := harness.ModelsOf(row.Harness), ""
	if agent.Key != nil {
		menuKey = agent.Key(s.configDir(row))
	}
	e.overDraft = menuKey != ""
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
	menu := modelMenu{s: s, to: to, key: menuKey, before: before.Rows(), models: agent, want: harness.ModelChoice{Model: models[at], Effort: effort}}
	open := func() ModelOutcome { return s.openSettings(ctx, to, e) }
	if to.hasDraft {
		open = func() ModelOutcome { return s.openOverDraft(ctx, to, e, menuKey) }
	}
	if outcome := open(); outcome != "" {
		return ModelResult{Outcome: outcome}, nil
	}
	outcome, taken, question := menu.walk(ctx)
	if outcome == ModelAsks {
		s.asked.Store(id, &askedChoice{menu: menu, question: *question, taken: taken})
		return ModelResult{Outcome: outcome, Question: question}, nil
	}
	return s.choiceMade(ctx, to.row, menu.want, outcome, taken), nil
}

// choiceMade is what came of a walk through the menu, once nothing is asked any more.
func (s *Supervisor) choiceMade(ctx context.Context, row store.Session, want harness.ModelChoice, outcome ModelOutcome, taken string) ModelResult {
	if outcome != ModelChanged {
		return ModelResult{Outcome: outcome}
	}
	effort := cmp.Or(want.Effort, taken)
	s.keepChoice(ctx, row, want.Model.ID, effort)
	return ModelResult{Outcome: outcome, Effort: effort}
}

func settingsErrand(command string) errand {
	return errand{text: command, over: atAnyTime, byUser: true, atOnce: true, settingsMenu: command != ""}
}

func (s *Supervisor) openSettings(ctx context.Context, to recipient, e errand) ModelOutcome {
	if err := s.submit(ctx, to, e); err != nil {
		log.Printf("choose settings: session=%s: menu not opened: %v", to.row.ID, err)
		switch {
		case !errors.Is(err, tmux.ErrNotSubmitted):
			return ModelUnconfirmed
		case s.discardSettingsCommand(ctx, to, e.text):
			return ModelUnopened
		}
		return ModelTyped
	}
	return ""
}

// openOverDraft opens the menu with a key that leaves the text in the message box alone.
func (s *Supervisor) openOverDraft(ctx context.Context, to recipient, e errand, key string) ModelOutcome {
	shown, err := s.input.View(ctx, to.pane)
	if err != nil || harness.BoxLabel(shown) != to.boxLabel || !boxTakesKeys(shown, true) || !s.unchanged(to, e) {
		log.Printf("choose settings: session=%s: menu not opened over a draft: the screen changed: %v", to.row.ID, err)
		return ModelUnopened
	}
	if err := s.input.Press(ctx, to.pane, key); err != nil {
		log.Printf("choose settings: session=%s: menu not opened over a draft: %v", to.row.ID, err)
		return ModelUnconfirmed
	}
	return ""
}

// boxTakesKeys reports that the agent's own message box has the keys, and is empty unless a text in it
// is no matter. Shell mode is another thing than a text.
func boxTakesKeys(shown harness.Screen, overDraft bool) bool {
	box := harness.ReadComposer(shown)
	return box == harness.ComposerEmpty || overDraft && box == harness.ComposerDraft && !harness.InShellMode(shown)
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

// keepChoice has the session resume with this model and effort.
func (s *Supervisor) keepChoice(ctx context.Context, row store.Session, model, effort string) {
	if model == defaultModel {
		model = ""
	}
	s.noteSettings(ctx, row, func(seen settingsSeen) settingsSeen {
		seen.Model, seen.Effort, seen.modelAt = model, effort, time.Now()
		return seen
	})
}

// modelMenu is the way through the menu of one agent.
type modelMenu struct {
	s      *Supervisor
	to     recipient
	models harness.Models
	want   harness.ModelChoice
	before []string
	// key opens the menu without a command, "" when nothing does.
	key string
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
	case !left && !chosen && last == "":
		log.Printf("choose settings: session=%s: the agent showed no menu", m.to.row.ID)
		return ModelUnopened, "", nil
	case left || !chosen:
		return ModelKept, "", nil
	}
	if outcome := m.confirmed(ctx); outcome != ModelChanged {
		return outcome, "", nil
	}
	return ModelChanged, effort, nil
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

// confirmed waits until the agent says that it runs with the choice. Where that is out of sight, such as
// behind another notice or cut off, its menu tells.
func (m modelMenu) confirmed(ctx context.Context) ModelOutcome {
	began, hasLooked := time.Now(), m.key == "" || m.models.MenuHas == nil
	for deadline := began.Add(modelProofWait); time.Now().Before(deadline); time.Sleep(dialogPoll) {
		if at, err := m.look(ctx); err == nil && at.place == placeBox && m.models.Chosen(m.before, at.rows, m.want) {
			return ModelChanged
		}
		if hasLooked || time.Since(began) < modelProofWait/4 {
			continue
		}
		hasLooked = true
		if outcome := m.lookInMenu(ctx); outcome != ModelUnconfirmed {
			return outcome
		}
	}
	return ModelUnconfirmed
}

// lookInMenu opens the menu once more, sees whether it has the choice, and closes it.
func (m modelMenu) lookInMenu(ctx context.Context) ModelOutcome {
	shown, err := m.s.input.View(ctx, m.to.pane)
	if err != nil || !boxTakesKeys(shown, true) || harness.BoxLabel(shown) != m.to.boxLabel || !m.s.unchanged(m.to, settingsErrand("")) {
		return ModelUnconfirmed
	}
	if err := m.s.input.Press(ctx, m.to.pane, m.key); err != nil {
		return ModelUnconfirmed
	}
	at, ok := m.settled(ctx, "")
	_, closed := m.close(ctx)
	switch {
	case !closed:
		return ModelOpen
	case ok && at.place == placeMenu && m.models.MenuHas(at.rows, m.want):
		return ModelChanged
	}
	return ModelUnconfirmed
}
