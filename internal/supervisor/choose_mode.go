package supervisor

import (
	"cmp"
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	// ModeUnsure means that the agent would ask less than now, which the user has not confirmed.
	// Nothing was changed.
	ModeUnsure ModelOutcome = "unsure"
	// ModeMissing means that the agent went through all of its modes, and this one is not among them.
	ModeMissing ModelOutcome = "missing"
	// ModeAfterTurn means the live key cycle would pass through a more permissive mode.
	ModeAfterTurn ModelOutcome = "after-turn"
	// ModeLooser means that the agent was last seen in a mode on the way, which asks less than both
	// the one before and the wanted one.
	ModeLooser ModelOutcome = "looser"
)

// modeRetryWait is how long a change that has begun goes on trying when something is in the way.
var modeRetryWait = 8 * time.Second

// maxModeKeys is more than any agent has modes.
const maxModeKeys = 12

// ErrNoMode says that the session's agent does not offer that permission mode.
var ErrNoMode = errors.New("supervisor: the agent offers no such permission mode")

// ModeResult is what came of choosing a permission mode. The outcomes are those of a model, and
// the three above.
type ModeResult struct {
	Outcome ModelOutcome
	Reason  store.MessageRefusal // "" unless refused
	// Mode is the one that the agent was last seen to have, "" when it did not tell.
	Mode store.PermissionMode
}

// SessionModes are the permission modes that a session can have.
type SessionModes struct {
	Offered []store.PermissionMode
	// Began is the one it was started with.
	Began store.PermissionMode
	// Now is what the agent's screen tells, "" when it does not.
	Now     store.PermissionMode
	Harness store.Harness
}

// Modes are those that the session's agent can change to while it runs, none when it has no choice.
func (s *Supervisor) Modes(ctx context.Context, id string) (SessionModes, error) {
	row, modes, err := s.modesOf(id)
	out := SessionModes{Offered: modes.Offered, Began: row.PermissionMode, Harness: row.Harness}
	if err != nil || modes.Now == nil {
		return out, err
	}
	to, refusal, err := s.recipientOf(ctx, id)
	if err != nil && !errors.Is(err, errNoConversation) || refusal != "" {
		return out, nil // then nobody can change it either
	}
	if shown, err := s.input.View(ctx, to.pane); err == nil && harness.ReadComposer(shown) != harness.ComposerMissing && elsewhere(shown) == "" {
		out.Now = modes.Now(shown.Rows())
	}
	return out, nil
}

func (s *Supervisor) modesOf(id string) (store.Session, harness.Modes, error) {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil || row.Harness.IsShell() {
		return row, harness.Modes{}, err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return row, harness.Modes{}, err
	}
	row.PermissionMode = cmp.Or(harness.ModeBegun(row.Harness, run.Argv), row.PermissionMode)
	return row, harness.ModesOf(row.Harness, run.Argv), nil
}

// ChooseMode changes what the session's agent may do without asking, now and when it is resumed. It
// presses only what the agent itself has for that, each key after a look at the screen, and says
// what the screen showed afterwards. sure says that the user confirmed a mode that asks less.
func (s *Supervisor) ChooseMode(ctx context.Context, id string, want store.PermissionMode, sure bool) (ModeResult, error) {
	// Someone who hangs up must not leave it halfway.
	ctx = context.WithoutCancel(ctx)
	_, modes, err := s.modesOf(id)
	if err != nil {
		return ModeResult{}, err
	}
	return s.changeMode(ctx, id, modes, want, sure)
}

func (s *Supervisor) changeMode(ctx context.Context, id string, modes harness.Modes, want store.PermissionMode, sure bool) (ModeResult, error) {
	if !slices.Contains(modes.Offered, want) {
		return ModeResult{}, ErrNoMode
	}
	release, ok := s.holdKeys(id)
	if !ok {
		return ModeResult{Outcome: ModelRefused, Reason: store.RefusedBusy}, nil
	}
	defer release()
	c := modeChange{s: s, modes: modes, id: id, want: want, sure: sure, errand: settingsErrand(modes.Command)}
	c.errand.overDraft = modes.Command == "" // the key types nothing
	if refusal := c.ready(ctx); refusal != "" {
		return ModeResult{Outcome: ModelRefused, Reason: refusal}, nil
	}
	s.choosing.Store(id, true)
	defer s.choosing.Delete(id)
	s.said.forget(id)
	change := c.byKey
	if modes.Command != "" {
		change = c.byMenu
	}
	result := change(ctx)
	if result.Mode != "" { // also of a change that went wrong: it is what the agent has
		s.noteSettings(ctx, c.to.row, func(seen settingsSeen) settingsSeen {
			seen.PermissionMode = result.Mode
			return seen
		})
	}
	return result, nil
}

// modeChange is one change of the mode of one session.
type modeChange struct {
	s      *Supervisor
	to     recipient
	modes  harness.Modes
	id     string
	want   store.PermissionMode
	sure   bool
	errand errand
}

// ready finds the agent at its message box, or says why nothing can be pressed.
func (c *modeChange) ready(ctx context.Context) store.MessageRefusal {
	to, refusal, err := c.s.idleRecipient(ctx, c.id, c.errand)
	if err != nil {
		log.Printf("choose mode: session=%s check failed: %v", c.id, err)
		return store.RefusedUnchecked
	}
	if refusal == "" { // else it is nobody, and the mode so far is still to be noted
		c.to = to
	}
	return refusal
}

// unsure reports that the user has to confirm first.
func (c *modeChange) unsure(now store.PermissionMode) bool {
	return !c.sure && harness.AsksLess(now, c.want)
}

// byKey goes from one mode to the next until the wanted one is there.
func (c *modeChange) byKey(ctx context.Context) ModeResult {
	now := c.shownMode(ctx, "")
	switch {
	case now == "":
		return ModeResult{Outcome: ModelKept}
	case now == c.want:
		return ModeResult{Outcome: ModelChanged, Mode: now}
	case c.unsure(now):
		return ModeResult{Outcome: ModeUnsure, Mode: now}
	}
	start, isKnown := now, true
	passed := []store.PermissionMode{now}
	var until time.Time // of trying again, since the first thing that went wrong
	mayRetry := func() bool {
		if until.IsZero() {
			until = time.Now().Add(modeRetryWait)
		}
		time.Sleep(min(busyPoll, modeRetryWait/10))
		return time.Now().Before(until)
	}
	for pressed := 0; pressed < maxModeKeys; {
		// In a dialog the same key could allow what the agent asks for.
		if refusal := c.ready(ctx); refusal != "" {
			if pressed == 0 {
				return ModeResult{Outcome: ModelRefused, Reason: refusal, Mode: now}
			}
			if mayRetry() {
				continue
			}
			break
		}
		if !isKnown {
			seen := c.shownMode(ctx, "")
			if seen == c.want {
				return ModeResult{Outcome: ModelChanged, Mode: seen}
			}
			if seen == "" {
				if mayRetry() {
					continue
				}
				break
			}
			now, isKnown = seen, true
		}
		live, blocked := c.checkModeKey(ctx, start, now)
		if blocked.Outcome != "" {
			return blocked
		}
		if err := c.s.input.Press(ctx, c.to.pane, c.modes.Key); err != nil {
			log.Printf("choose mode: session=%s: %v", c.id, err)
		}
		pressed++
		next := c.shownMode(ctx, now)
		switch {
		case next == "":
			if isKnown = false; mayRetry() {
				continue
			}
			return c.halfway(start, now, false)
		case next == c.want:
			return ModeResult{Outcome: ModelChanged, Mode: next}
		case live && c.morePermissive(start, next):
			return c.halfway(start, next, true)
		case slices.Contains(passed, next):
			if got := c.halfway(start, next, true); got.Outcome == ModeLooser {
				return got
			}
			return ModeResult{Outcome: ModeMissing, Mode: next}
		}
		now, passed = next, append(passed, next)
	}
	return c.halfway(start, now, isKnown)
}

// checkModeKey makes sure cycling during work cannot pass a looser mode.
func (c *modeChange) checkModeKey(ctx context.Context, start, now store.PermissionMode) (live bool, blocked ModeResult) {
	busy, err := c.s.hasWork(ctx, c.to)
	if !busy && err == nil {
		return false, ModeResult{}
	}
	if !c.modes.CanCycleWhileWorking(start, now, c.want) {
		return true, ModeResult{Outcome: ModeAfterTurn, Mode: now}
	}
	shown, err := c.s.input.View(ctx, c.to.pane)
	if err != nil || !boxTakesKeys(shown, c.errand.overDraft) || c.modes.Now(shown.Rows()) != now {
		return true, c.halfway(start, now, false)
	}
	return true, ModeResult{}
}

func (c *modeChange) morePermissive(start, now store.PermissionMode) bool {
	return harness.AsksLess(start, now) && harness.AsksLess(c.want, now)
}

// halfway is the end of a change that did not reach the wanted mode. now is the mode that was seen
// last, and isKnown says that no key was pressed since.
func (c *modeChange) halfway(start, now store.PermissionMode, isKnown bool) ModeResult {
	switch {
	case c.morePermissive(start, now):
		log.Printf("choose mode: session=%s: left in %s, on the way from %s to %s", c.id, now, start, c.want)
		return ModeResult{Outcome: ModeLooser, Mode: now}
	case !isKnown:
		return ModeResult{Outcome: ModelUnconfirmed}
	}
	return ModeResult{Outcome: ModelUnconfirmed, Mode: now}
}

// shownMode waits until the screen tells another mode than before, twice in a row, "" when it does not.
func (c *modeChange) shownMode(ctx context.Context, before store.PermissionMode) store.PermissionMode {
	last := store.PermissionMode("")
	for deadline := time.Now().Add(dialogWait); time.Now().Before(deadline); time.Sleep(dialogPoll) {
		shown, err := c.s.input.View(ctx, c.to.pane)
		if err != nil {
			return ""
		}
		now := store.PermissionMode("")
		if boxTakesKeys(shown, c.errand.overDraft) {
			now = c.modes.Now(shown.Rows())
		}
		if now != "" && now != before && now == last {
			return now
		}
		last = now
	}
	return ""
}

// byMenu makes the choice in the agent's menu, and opens it once more to see that it counts.
func (c *modeChange) byMenu(ctx context.Context) ModeResult {
	outcome, before := c.openMenu(ctx, true)
	switch {
	case outcome == ModelOpen, outcome == ModelUnopened, outcome == ModelTyped:
		return ModeResult{Outcome: outcome}
	case outcome == ModelKept && before == c.want:
		return ModeResult{Outcome: ModelChanged, Mode: before}
	case outcome == ModelKept && before != "" && c.unsure(before):
		return ModeResult{Outcome: ModeUnsure, Mode: before}
	case outcome == ModelKept:
		return ModeResult{Outcome: ModelKept, Mode: before}
	}
	if refusal := c.ready(ctx); refusal != "" {
		return ModeResult{Outcome: ModelUnconfirmed}
	}
	again, now := c.openMenu(ctx, false)
	switch {
	case again == ModelOpen:
		return ModeResult{Outcome: ModelOpen, Mode: now}
	case now == c.want:
		return ModeResult{Outcome: ModelChanged, Mode: now}
	}
	return ModeResult{Outcome: ModelUnconfirmed, Mode: now}
}

// openMenu opens the menu and reads the mode that counts. It goes on to the wanted one only when it
// is to choose, that is another one, and the user need not confirm it first.
func (c *modeChange) openMenu(ctx context.Context, choose bool) (outcome ModelOutcome, now store.PermissionMode) {
	isRead := false
	menu := modelMenu{s: c.s, to: c.to, part: c.modes.Menu, models: harness.Models{
		NextKey: func(rows []string, _ harness.ModelChoice) (string, bool) {
			if !isRead {
				now, isRead = c.modes.Current(rows), true
			}
			if !choose || now == c.want || c.unsure(now) {
				return "", false
			}
			return c.modes.NextKey(rows, c.want)
		},
		Chosen: func(_, rows []string, _ harness.ModelChoice) bool { return c.modes.Chosen(rows, c.want) },
	}}
	if outcome := c.s.openSettings(ctx, c.to, c.errand); outcome != "" {
		return outcome, ""
	}
	outcome, _, _ = menu.walk(ctx)
	return outcome, now
}
