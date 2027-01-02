package supervisor

import (
	"context"
	"errors"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// DialogKeys are the keys that a person can press in a dialog from Chat. A letter is for a menu
// that names it.
var DialogKeys = append([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "Up", "Down", "Left", "Right", "Enter", "Escape", "Tab", "Space", "PageUp", "PageDown"},
	strings.Split("abcdefghijklmnopqrstuvwxyz", "")...)

// readyAfter is how long an agent is waited for, as long as its start is looked at.
const readyAfter = 10 * time.Minute

// A structured selector must still pass its screen checks when a person answers it.
const choiceReading = "choice:"

var (
	arrowKeys = []string{"Up", "Down", "Left", "Right"}
	// movingKeys choose nothing.
	movingKeys = append([]string{"Space", "Tab"}, arrowKeys...)
	// pageKeys do no more than walk through what the user opened, and leave it.
	pageKeys = append([]string{"Escape"}, arrowKeys...)
)

// AgentScreen is what the terminal shows of the agent, and what holds the agent there.
type AgentScreen struct {
	Hold Hold
	Text string
	// Reading names this one look at the screen. A key comes with it.
	Reading string
	// TimeLeft is how long the agent still waits before it answers by itself, empty without a
	// timer. Text has none, so that it stays the same while the time runs.
	TimeLeft string
	// Answered says that the dialog has just got its answer, and that the agent may not have
	// drawn yet what that did.
	Answered bool
	// Said is what the last command from Chat wrote on the screen, when that is nowhere else.
	Said *Said
	// Servers is what was read of a menu of MCP servers, or of an answer about them. Text or Said
	// then has no more than that: the rows can hold the secrets of a server.
	Servers *harness.ServersPage
	// Waits says that the agent asks something, which is out of sight behind that menu.
	Waits bool
	// Works says that the agent is busy with something that its conversation does not have yet, as
	// with a shell line.
	Works bool
	// Idle says that the last turn was stopped, which its conversation does not have.
	Idle bool
	// Line is a shell line of the user that waits until the agent is free.
	Line *WaitingLine
	// SetupShown is what the agent runs with, when its message box is there.
	harness.SetupShown
	// Start says that the agent asks it at its start, before it has a conversation, and that all of
	// it from its first line is here. Cut says that
	// such a question has lost its beginning, or that the agent left a part of any out for want of room.
	Start, Cut bool
	// StartupOptions names the visible choices on a structurally recognized startup screen.
	StartupOptions *harness.StartupOptions
	// Unread says that the agent asks something that is not recognised. It is answered in Terminal.
	Unread bool
	// ModelQuestion is what the agent asks about a model chosen in Chat. Only the list of models
	// shows it, so it is no dialog: nothing else here is set with it, and no key goes to it.
	ModelQuestion *AskedModel
}

// Seen is what a person saw of a dialog when they pressed a key: the end of the screen, in that
// reading of it.
type Seen struct{ Text, Reading string }

// AgentScreen reads what holds the session's agent now. Without a dialog there is no text. A plan
// has none either, nor has a screen on which nobody can tell the agent's own column.
func (s *Supervisor) AgentScreen(ctx context.Context, id string) (AgentScreen, error) {
	screen, err := s.agentScreen(ctx, id)
	screen.Line = s.lines.of(id)
	return screen, err
}

func (s *Supervisor) agentScreen(ctx context.Context, id string) (AgentScreen, error) {
	if _, choosing := s.choosing.Load(id); choosing {
		return AgentScreen{}, nil // the menu there is no question to anybody
	}
	to, refusal, err := s.dialogRecipient(ctx, id)
	if err != nil || refusal != "" {
		return AgentScreen{}, err
	}
	s.builtins.look(harness.RulesOf(to.row.Harness), func() (string, string, error) {
		spec, err := s.cfg.Resolve(context.WithoutCancel(ctx), to.row.Agent)
		if err != nil {
			return "", "", err
		}
		program, path := s.programOf(spec)
		return program, path, nil
	})
	shown, now, err := s.viewWithRoom(ctx, id, to)
	if err != nil {
		return AgentScreen{}, err
	}
	// A terminal that was left scrolled up only takes the keys. What the agent shows is all there,
	// and whoever presses a key leaves that mode first.
	asShown := shown // who reads there is not disturbed for a plan
	shown.Scrolled = false
	if asked := s.askedOnScreen(id, to, shown); asked != nil {
		return AgentScreen{ModelQuestion: asked}, nil
	}
	to = to.withScreenChoice(shown)
	rows, no := s.dialogOf(ctx, to, shown, now)
	if no != "" {
		if shown.Side == harness.SideUnsure {
			return AgentScreen{Hold: HoldUnknown}, nil // it may be a dialog
		}
		if boxShown(shown) {
			s.boxSeen.Store(id, to.pane.PID)
			s.menus.close(id)
		}
		if s.planOutOfSight(ctx, id, to, asShown) {
			return AgentScreen{Hold: HoldPlan}, nil
		}
		if page := pageIn(shown); page != nil && !s.isStarting(id, to.pane, now) && (len(to.talks) > 0 || s.openedInChat(to, shown)) {
			screen := AgentScreen{Hold: s.pageHold(ctx, to, page)}
			if screen.Hold == HoldPage || screen.Hold == HoldRequest {
				screen.Text, screen.Reading = strings.Join(page, "\n"), s.answered.name(now)
				screen.Unread = screen.Hold == HoldRequest
				screen.Cut = screen.Unread
			}
			return screen, nil
		}
		screen := setupShown(to.row.Harness, shown)
		if set := s.resumedWith(to); set.Model != "" && screen.SetupShown != (harness.SetupShown{}) {
			screen.Began = set
		}
		screen.Works, screen.Idle = s.untold(ctx, to)
		screen.Said, screen.Servers = to.answered(s.said.since(id, writtenSoFar(to.talks), shown, now))
		return screen, nil
	}
	start := to.screenChoice && len(to.talks) == 0 || asksAtStart(to, shown, rows)
	hold, servers, waits, hidden, err := s.heldBy(to, rows, now)
	if hold == HoldRequest && slices.ContainsFunc(rows, planFooter.MatchString) && s.planOutOfSight(ctx, id, to, asShown) {
		hold = HoldPlan
	}
	if len(to.talks) == 0 && hold != HoldMenu && !harness.ReadStart(shown).Wait.InChat() {
		return AgentScreen{}, err // it came since dialogRecipient looked, and is for the terminal
	}
	if hold == HoldPlan {
		return AgentScreen{Hold: hold}, err // it is not approved by what is in sight of it
	}
	if hidden {
		return AgentScreen{Hold: hold}, err
	}
	screen := AgentScreen{
		Hold: hold, Text: strings.Join(rows, "\n"), Reading: s.answered.name(now), Answered: s.answered.has(id, to.dialogBody(rows), now),
		TimeLeft: shown.TimeLeft(),
		Start:    start, Cut: len(to.talks) == 0 && !start && hold != HoldMenu && hold != HoldMessage || needsRoom(hold, rows, shown), Servers: servers, Waits: waits,
	}
	if to.screenChoice {
		options, _ := harness.ReadStartupOptions(rows)
		screen.StartupOptions = &options
		screen.Reading = choiceReading + screen.Reading
	}
	if servers != nil {
		screen.Text = servers.Text()
	}
	return screen, err
}

// viewWithRoom looks at the agent's screen once it has the room that Chat can give it, and says when
// it looked.
func (s *Supervisor) viewWithRoom(ctx context.Context, id string, to recipient) (harness.Screen, time.Time, error) {
	s.awaitDrawn(id)
	at := time.Now()
	shown, err := s.viewPrompt(ctx, to, false)
	if err == nil && !to.screenChoice && shown.Cramped && s.giveRoom(ctx, id, to.pane) {
		s.awaitDrawn(id)
		at = time.Now()
		shown, err = s.viewPrompt(ctx, to, false)
	}
	return shown, at, err
}

// roomDrawn is how long an agent takes to draw its screen again after its size has changed.
var roomDrawn = 400 * time.Millisecond

// needsRoom reports that the agent asks something and left out a part of it on a screen that is
// smaller than Chat could make it. That part may be in sight on a larger one, so nobody answers it
// from here before.
func needsRoom(hold Hold, rows []string, shown harness.Screen) bool {
	if shown.Roomy || hold == HoldMenu || hold == HoldPage {
		return false
	}
	part := dialogPart(rows)
	if hold == HoldMessage {
		// The sender's name above the words is always shortened.
		part = part[max(0, slices.IndexFunc(part, wordsRule.MatchString)):]
	}
	return slices.ContainsFunc(part, leftOutRow.MatchString)
}

// giveRoom has the agent draw all that it can, while nobody types into its session, and reports
// that it did. Without it Chat reads what there is. The keys are free again before the agent has
// drawn: see awaitDrawn.
func (s *Supervisor) giveRoom(ctx context.Context, id string, pane tmux.Pane) bool {
	release, ok := s.holdKeys(id)
	if !ok {
		return false
	}
	defer release()
	return s.resize(ctx, id, pane)
}

// makeRoom is giveRoom for whoever holds the keys of the session, and needs the new screen.
func (s *Supervisor) makeRoom(ctx context.Context, id string, pane tmux.Pane) {
	if s.resize(ctx, id, pane) {
		s.awaitDrawn(id)
	}
}

// awaitDrawn waits while the agent may still draw its screen anew.
func (s *Supervisor) awaitDrawn(id string) {
	if at, ok := s.resized.Load(id); ok {
		time.Sleep(roomDrawn - time.Since(at.(time.Time)))
	}
}

func (s *Supervisor) resize(ctx context.Context, id string, pane tmux.Pane) bool {
	changed, err := s.input.GiveRoom(ctx, pane)
	if err != nil {
		log.Printf("the screen of session %s keeps its size: %v", id, err)
	}
	if changed {
		s.resized.Store(id, time.Now())
	}
	return changed
}

// startingUp is how long an agent may take until its message box is there.
const startingUp = 20 * time.Second

// isStarting says that the agent has not shown its message box yet, since it was only just started.
// What it draws until then is no page.
func (s *Supervisor) isStarting(id string, pane tmux.Pane, now time.Time) bool {
	if seen, ok := s.boxSeen.Load(id); ok && seen == pane.PID {
		return false
	}
	run, err := s.cfg.Store.LatestRun(id)
	return err == nil && now.Sub(run.StartedAt) < startingUp
}

// setupShown is what the agent runs with, when its own message box is on the screen.
func setupShown(kind store.Harness, shown harness.Screen) AgentScreen {
	read := harness.ModelsOf(kind).Shown
	if read == nil || shown.Scrolled || elsewhere(shown) != "" || !boxShown(shown) {
		return AgentScreen{}
	}
	return AgentScreen{SetupShown: read(shown.Rows())}
}

// dialogRecipient is the agent whose dialog a person can see and act in from Chat: one that has a
// conversation. Before that it is one that asks what it may do, such as whether to trust the folder,
// that has its message box, that holds a message back, or whose menu was opened from Chat. A login and whatever else it asks
// there are answered in the terminal only.
func (s *Supervisor) dialogRecipient(ctx context.Context, id string) (recipient, store.MessageRefusal, error) {
	to, refusal, err := s.recipientOf(ctx, id)
	unnamed := errors.Is(err, errNoConversation)
	if !unnamed && (err != nil || refusal != "") {
		return to, refusal, err
	}
	if len(to.talks) > 0 {
		return s.withResumeStartup(to), "", nil
	}
	shown, err := s.input.View(ctx, to.pane)
	if err != nil {
		return recipient{}, "", err
	}
	wait := harness.ReadStart(shown).Wait
	if wait.Kind == harness.StartupChoiceKind {
		pid, ready := s.boxSeen.Load(id)
		_, _, framed, _ := harness.ReadScreenChoice(shown)
		to.screenChoice = framed || !ready || pid != to.pane.PID
	} else if wait.InChat() {
		return to, "", nil
	}
	if to.screenChoice || boxShown(shown) || s.openedInChat(to, shown) {
		return to, "", nil
	}
	return recipient{}, store.RefusedQuestion, nil
}

// openedInChat reports that the screen has the menu that a command from Chat opened, or the one of
// the MCP servers, which is known by itself.
func (s *Supervisor) openedInChat(to recipient, shown harness.Screen) bool {
	shown.Scrolled = false // what the agent shows is there all the same
	rows, no := to.dialogIn(shown)
	if no != "" {
		if rows = pageIn(shown); rows == nil {
			return false
		}
	}
	if s.menus.is(to.row.ID, writtenSoFar(to.talks), rows) || to.serversPage(rows) != nil {
		return true
	}
	return s.maybeServers(to)
}

// asksAtStart reports that the screen has a question of the start from its first line on. In a
// conversation any dialog can hold the words of one. An agent that was resumed is in one already, so
// there only the review of the hooks counts, which is known as a whole.
func asksAtStart(to recipient, shown harness.Screen, rows []string) bool {
	if len(to.talks) > 0 {
		return harness.IsHooksReview(shown.Rows())
	}
	return harness.ReadStart(shown).Wait.Begins(dialogPart(rows))
}

// AgentReady reports that the session's agent has started: its message box was on the screen with
// nothing asked and it says which conversation it is in, or it has written to its conversation in
// this run, or its keys are with a subagent or a side pane. Once seen it stays so for that run.
// After readyAfter nobody waits any more: a screen that is not understood must not hold a message
// for ever, and the screen is looked at again before anything is typed.
// What has no agent to wait for counts as ready, since other words explain that.
func (s *Supervisor) AgentReady(ctx context.Context, id string) (bool, error) {
	to, refusal, err := s.recipientOf(ctx, id)
	switch {
	case errors.Is(err, errNoConversation):
		return false, nil
	case err != nil:
		return false, err
	case refusal == store.RefusedBusy:
		return false, nil // it is being launched
	case refusal != "":
		return true, nil
	}
	if _, seen := s.ready.Load(to.runID); seen {
		return true, nil
	}
	run, err := s.cfg.Store.GetRun(to.runID)
	if err != nil {
		return false, err
	}
	written, err := wroteSince(to.talks, run.StartedAt)
	if err != nil {
		return false, err
	}
	if !written && time.Since(run.StartedAt) < readyAfter {
		shown, err := s.input.View(ctx, to.pane)
		if err != nil {
			return false, err
		}
		// A pane that was scrolled up has been in use.
		start, used := harness.ReadStart(shown), shown.Scrolled || elsewhere(shown) != ""
		if !used && (!start.Box || start.Wait != (harness.StartWait{})) {
			return false, nil
		}
	}
	s.ready.Store(to.runID, true)
	return true, nil
}

// wroteSince reports that the agent wrote to one of the conversations after that time.
func wroteSince(talks []conversation, since time.Time) (bool, error) {
	for _, talk := range talks {
		info, err := os.Stat(talk.path)
		if err != nil {
			return false, err
		}
		if info.ModTime().After(since) {
			return true, nil
		}
	}
	return false, nil
}

// inShownDialog lets a person press a key in the dialog that holds the agent, while nobody else
// types. seen is what they saw of it, the end of the screen: when that shows anything else by now,
// nothing is done, since it could mean something else there. Only a menu or page of the user's own
// may have drawn itself anew, for a key that does no more than walk through it. Nor is anything done
// when the dialog that they saw can have its answer already, from another tab or device. act gets
// the rows that were seen.
func (s *Supervisor) inShownDialog(ctx context.Context, id, key string, seen Seen, act func(d shownDialog) (store.MessageRefusal, error)) (store.MessageRefusal, error) {
	release, ok := s.holdKeys(id)
	if !ok {
		return store.RefusedBusy, nil
	}
	defer release()
	to, refusal, err := s.dialogRecipient(ctx, id)
	if err != nil || refusal != "" {
		return refusal, err
	}
	s.awaitDrawn(id)
	if key != "Escape" {
		if arrived, err := s.awaitStep(ctx, id, to, dialogWait); err != nil || !arrived {
			return store.RefusedUnseen, err
		}
	}
	now := time.Now()
	shown, err := s.viewPrompt(ctx, to, true)
	if err != nil {
		return "", err
	}
	to = to.withScreenChoice(shown)
	reading, sawChoice := strings.CutPrefix(seen.Reading, choiceReading)
	if sawChoice != to.screenChoice {
		return store.RefusedQuestion, nil
	}
	rows, refusal := s.dialogOf(ctx, to, shown, now)
	if page := pageIn(shown); page != nil && refusal != "" {
		if s.pageHold(ctx, to, page) != HoldPage || !slices.Contains(pageKeys, key) || endingWith(page, seen.Text) == nil && !sameTitle(page, seen.Text) {
			return store.RefusedQuestion, nil
		}
		return act(shownDialog{pane: to.pane, hold: HoldPage, rows: page, part: page})
	}
	if refusal != "" {
		return refusal, nil
	}
	hold, servers, _, hidden, err := s.heldBy(to, rows, now)
	if err != nil {
		return "", err
	}
	if hidden {
		return store.RefusedQuestion, nil
	}
	// Whether all of a held message is in sight is seen below.
	if len(to.talks) == 0 && hold != HoldMenu && hold != HoldMessage && !to.screenChoice && !asksAtStart(to, shown, rows) {
		return store.RefusedQuestion, nil
	}
	d := shownDialog{pane: to.pane, hold: hold, part: to.dialogBody(rows), to: to, servers: servers,
		asks: hold != HoldMenu || to.screenChoice || asksAtStart(to, shown, rows)}
	if to.screenChoice {
		// A suffix can omit the warning above a choice.
		if strings.TrimSpace(strings.Join(rows, "\n")) == strings.TrimSpace(seen.Text) {
			d.rows = rows
		}
	} else if servers == nil {
		d.rows = endingWith(rows, seen.Text)
		if d.rows == nil && hold == HoldMenu && slices.Contains(pageKeys, key) && sameTitle(rows, seen.Text) {
			d.rows = d.part
		}
	} else if servers.Text() == seen.Text {
		d.rows = harness.WithoutEdgeMarks(d.part)
	}
	if !slices.Contains(pageKeys, key) && needsRoom(hold, rows, shown) {
		return store.RefusedQuestion, nil
	}
	taken, known := s.answered.taken(reading)
	if d.rows == nil || !known || hold == HoldPlan {
		return store.RefusedQuestion, nil
	}
	d.choices = d.part
	if hold == HoldMessage {
		if d.choices = heldChoices(rows); d.choices == nil {
			return store.RefusedQuestion, nil
		}
	}
	if s.answered.has(id, d.part, taken) {
		return store.RefusedAnswered, nil
	}
	if hold == HoldMenu {
		s.menus.key(id)
	}
	return act(d)
}

// dialogOf is the dialog in that session, whose screen was read then. It keeps in mind whether the
// dialog that got the last answer is gone, and the menu of the servers too. While that can be there,
// any page counts as a dialog.
func (s *Supervisor) dialogOf(ctx context.Context, to recipient, shown harness.Screen, taken time.Time) ([]string, store.MessageRefusal) {
	id := to.row.ID
	rows, no := to.dialogIn(shown)
	if page := pageIn(shown); no != "" && page != nil {
		if s.maybeServers(to) {
			if hold := s.pageHold(ctx, to, page); hold != HoldPlan && hold != HoldLow {
				rows, no = page, "" // a request behind that menu is told apart by heldBy
			}
		}
	}
	if no == store.RefusedQuestion && !shown.Scrolled && boxShown(shown) {
		s.boxCame(id, taken)
	}
	if no == "" || no == store.RefusedQuestion && !shown.Scrolled && boxShown(shown) {
		s.answered.see(id, to.dialogBody(rows), taken)
		s.steps.see(id, to.dialogBody(rows), taken)
	}
	return rows, no
}

// A structured choice includes its opening rule, which may say what the choice affects.
func (to recipient) dialogBody(rows []string) []string {
	if to.screenChoice {
		return rows
	}
	return dialogPart(rows)
}

// shownDialog is the dialog that a person acts in.
type shownDialog struct {
	pane tmux.Pane
	hold Hold
	to   recipient
	// servers is the menu of MCP servers, nil for any other.
	servers *harness.ServersPage
	// asks says that the agent asks this, or may do so. A menu of the user's own asks nothing.
	asks bool
	// part is all of it that is on the screen, rows what the person saw, and choices where its
	// choices are.
	part, rows, choices []string
}

// look reads the dialog anew, as the person sees it.
func (d shownDialog) look(shown harness.Screen) ([]string, store.MessageRefusal) {
	rows, no := d.to.dialogIn(shown)
	if no == "" && d.to.screenChoice {
		was, _ := cursorRow(trimBlank(d.part))
		now, _ := cursorRow(trimBlank(rows))
		if !slices.Equal(was, now) {
			return nil, store.RefusedQuestion
		}
	}
	if d.servers != nil {
		rows = harness.WithoutEdgeMarks(rows)
	}
	return rows, no
}

// answer presses a key that can end the dialog.
func (s *Supervisor) answer(ctx context.Context, id string, d shownDialog, key string) error {
	err := s.input.Press(ctx, d.pane, key)
	s.answered.note(id, d.part, time.Now()) // also when it is not known whether the key came there
	return err
}

// endingWith returns the last rows that hold what was seen, nil when they end otherwise.
func endingWith(rows []string, seen string) []string {
	if harness.Bare(seen) == "" || !strings.HasSuffix(harness.Bare(strings.Join(rows, "\n")), harness.Bare(seen)) {
		return nil
	}
	for i := len(rows) - 1; ; i-- {
		if len(harness.Bare(strings.Join(rows[i:], "\n"))) >= len(harness.Bare(seen)) {
			return rows[i:]
		}
	}
}

// sameTitle reports that both have the same first row below what the agent said before. Its other
// rows can change by themselves, as while a page is still loading.
func sameTitle(rows []string, seen string) bool {
	title := titleOf(rows)
	return title != "" && title == titleBelow(strings.Split(seen, "\n"), slices.ContainsFunc(rows, acrossRow.MatchString))
}

// codexTop is the first row of a new conversation, see AGENT_TITLE in chatDialog.ts.
var codexTop = regexp.MustCompile(`^\s*>_ OpenAI Codex \(v[\d.]+\)$`)

// belowTop returns the rows below the title of a new conversation, all of them where there is none.
// With nothing said yet, that title is above a dialog.
func belowTop(rows []string) []string {
	blank := func(row string) bool { return harness.Bare(row) == "" }
	top := slices.IndexFunc(rows, func(row string) bool { return !blank(row) })
	if top < 0 || !codexTop.MatchString(rows[top]) {
		return rows
	}
	end := slices.IndexFunc(rows[top:], blank)
	if end < 0 {
		return nil
	}
	return rows[top+end:]
}

// titleOf is the first row of the dialog itself.
func titleOf(rows []string) string {
	return titleBelow(rows, slices.ContainsFunc(rows, acrossRow.MatchString))
}

// titleBelow is titleOf, where ruled says that a rule is above the dialog. Codex draws none: what a
// command wrote before can be above it, and two blank rows or more part them.
func titleBelow(rows []string, ruled bool) string {
	part := belowTop(dialogPart(rows))
	if !ruled {
		part = ownBlock(part)
	}
	for _, row := range part {
		if text := harness.Bare(row); text != "" {
			return text
		}
	}
	return ""
}

// ownBlock returns the rows below the last gap of two blank rows or more. A dialog can have such a
// gap itself, above its lines or its hints: that is none.
func ownBlock(part []string) []string {
	blank := func(i int) bool { return harness.Bare(part[i]) == "" }
	for i := len(part) - 1; i >= 2; i-- {
		if !blank(i) && blank(i-1) && blank(i-2) && !listRow.MatchString(part[i]) && !namesEsc.MatchString(part[i]) {
			return part[i:]
		}
	}
	return part
}

// listRow is a line to choose, with the cursor or a number.
var listRow = regexp.MustCompile(`^\s*(?:[❯›]|[1-9]\. )`)

// PressDialogKey presses a key in the dialog that holds the agent, such as a permission. Of one
// that is taller than the screen nobody has seen the whole: only its cursor can be moved, and it can
// be closed.
func (s *Supervisor) PressDialogKey(ctx context.Context, id, key string, seen Seen) (store.MessageRefusal, error) {
	ctx = context.WithoutCancel(ctx)
	return s.inShownDialog(ctx, id, key, seen, func(d shownDialog) (store.MessageRefusal, error) {
		if d.to.screenChoice && !d.screenChoiceKey(key) {
			return store.RefusedQuestion, nil
		}
		if d.hold == HoldPage && key == "Escape" {
			return s.closePage(ctx, d)
		}
		// The lines of a message are chosen by their words, and no key hint there is the agent's.
		if key != "Escape" && d.hold == HoldMessage || !slices.Contains(pageKeys, key) && slices.ContainsFunc(d.rows, clippedRow.MatchString) {
			return store.RefusedQuestion, nil
		}
		// In the menu of the servers all else is chosen by its words, and no other one has pages here.
		if isPage := strings.HasPrefix(key, "Page"); d.servers != nil && isPage {
			return s.moveInServers(ctx, d, key)
		} else if isPage || d.servers != nil && key != "Escape" {
			return store.RefusedQuestion, nil
		}
		if slices.Contains(movingKeys, key) {
			if err := s.step(ctx, id, d, key); err != nil {
				return "", err
			}
			_, err := s.awaitStep(ctx, id, d.to, stepDrawn)
			return "", err
		}
		if d.asks && key >= "1" && key <= "9" {
			return s.chooseNumber(ctx, id, d, key)
		}
		if d.hold == HoldMenu && key == "Escape" && endsWithHint(d.part, escGoesBack) {
			return "", s.closeSearch(ctx, id, d)
		}
		return "", s.answer(ctx, id, d, key)
	})
}

func (d shownDialog) screenChoiceKey(key string) bool {
	switch key {
	case "Escape":
		options, ok := harness.ReadStartupOptions(d.part)
		return ok && options.Cancel
	case "Enter":
		options, ok := harness.ReadStartupOptions(d.part)
		return ok && !strings.HasSuffix(options.Caption, "…")
	case "Up", "Down":
		return true
	default:
		return key >= "1" && key <= "9"
	}
}

// What the last lines of a menu say about its keys, without white space.
const (
	escGoesBack = "esctogoback"
	escCloses   = "esctoclose"
	// tabsHaveKeys is in the menu's hints while the keys are for its tabs, not for its list.
	tabsHaveKeys = "↑toswitchtabs"
)

func endsWithHint(part []string, hint string) bool {
	_, hints := splitHints(part)
	return strings.Contains(strings.ToLower(harness.Bare(strings.Join(hints, "\n"))), hint)
}

// splitHints parts a dialog above its last lines, which say what its keys do.
func splitHints(part []string) (above, hints []string) {
	part = trimBlank(part)
	for i := len(part) - 1; i >= 0; i-- {
		if harness.Bare(part[i]) == "" {
			return part[:i], part[i+1:]
		}
	}
	return nil, part
}

// closeSearch presses Escape, and once more when that only left the search field of the menu, as in
// /config of Claude: all else there is as it was, and only now Escape closes it. A menu that a part
// of it goes back to has other lines, and stays.
func (s *Supervisor) closeSearch(ctx context.Context, id string, d shownDialog) error {
	if err := s.answer(ctx, id, d, "Escape"); err != nil {
		return err
	}
	above, _ := splitHints(d.part)
	was, _ := cursorRow(above)
	for deadline := time.Now().Add(dialogWait); time.Now().Before(deadline); time.Sleep(dialogPoll) {
		shown, err := s.input.View(ctx, d.pane)
		if err != nil {
			return err
		}
		rows, no := d.look(shown)
		if no != "" {
			return nil
		}
		part := dialogPart(rows)
		above, _ := splitHints(part)
		if now, _ := cursorRow(above); !slices.Equal(now, was) {
			return nil
		}
		if endsWithHint(part, escCloses) {
			return s.input.Press(ctx, d.pane, "Escape")
		}
	}
	return nil
}

// closePage presses Escape, and says whether the page is gone. An editor keeps it.
func (s *Supervisor) closePage(ctx context.Context, d shownDialog) (store.MessageRefusal, error) {
	if err := s.input.Press(ctx, d.pane, "Escape"); err != nil {
		return "", err
	}
	for deadline := time.Now().Add(dialogWait); ; time.Sleep(dialogPoll) {
		shown, err := s.input.View(ctx, d.pane)
		if err != nil {
			return "", err
		}
		if boxShown(shown) {
			return "", nil
		}
		if time.Now().After(deadline) {
			return store.RefusedStays, nil
		}
	}
}

// maxDialogSteps bounds the way of the cursor to a line.
const maxDialogSteps = 60

// ChooseDialogLine goes to a line that has no number, and presses Enter there. The cursor is
// looked at after every step: Enter comes only on that very line, in a dialog that is otherwise
// as it was.
func (s *Supervisor) ChooseDialogLine(ctx context.Context, id, line string, seen Seen) (store.MessageRefusal, error) {
	ctx = context.WithoutCancel(ctx)
	return s.inShownDialog(ctx, id, "Enter", seen, func(d shownDialog) (store.MessageRefusal, error) {
		if d.servers != nil && !d.servers.Has(line) {
			return store.RefusedQuestion, nil
		}
		return s.chooseLine(ctx, id, d, line)
	})
}

// chooseLine is ChooseDialogLine for whoever holds the keys.
func (s *Supervisor) chooseLine(ctx context.Context, id string, d shownDialog, line string) (store.MessageRefusal, error) {
	asked, at := cursorRow(d.withoutHints(d.rows))
	from := max(0, len(asked)-len(d.withoutHints(d.choices)))
	end := len(asked)
	if d.to.screenChoice {
		menu, ok := harness.ReadStartupOptions(d.part)
		if !ok {
			return store.RefusedQuestion, nil
		}
		from, end = menu.First, menu.End
	}
	target := from + rowOf(asked[from:end], line)
	if at < from || target < from || slices.ContainsFunc(d.rows, clippedRow.MatchString) {
		return store.RefusedQuestion, nil
	}
	if d.hold == HoldMenu && endsWithHint(d.part, tabsHaveKeys) {
		// The cursor is drawn in the list, but the first key only goes there.
		if err := s.input.Press(ctx, d.pane, "Down"); err != nil {
			return "", err
		}
		next, err := s.awaitCursor(ctx, d, asked, func(rows []string, now int) bool { return now == at && !endsWithHint(rows, tabsHaveKeys) })
		if err != nil || next < 0 {
			return store.RefusedQuestion, err
		}
	}
	for range maxDialogSteps {
		if at == target {
			return "", s.answer(ctx, id, d, "Enter")
		}
		key := "Down"
		if target < at {
			key = "Up"
		}
		if err := s.step(ctx, id, d, key); err != nil {
			return "", err
		}
		next, err := s.awaitCursor(ctx, d, asked, func(_ []string, now int) bool { return now != at })
		if err != nil {
			return "", err
		}
		if next >= 0 {
			s.steps.arrived(id)
		}
		// It went the other way, or past the line, which then is none to choose.
		if nearer := at < next && next <= target || target <= next && next < at; !nearer {
			return store.RefusedQuestion, nil
		}
		at = next
	}
	return store.RefusedQuestion, nil
}

// withoutHints leaves out the last rows of a menu, which say what its keys do, and the blank ones. Those
// can be others for each line that the cursor is on. Of anything else all rows count.
func (d shownDialog) withoutHints(rows []string) []string {
	if d.hold != HoldMenu || d.to.screenChoice {
		return rows
	}
	above, hints := splitHints(rows)
	if above == nil || !slices.ContainsFunc(hints, namesEsc.MatchString) || slices.ContainsFunc(hints, listRow.MatchString) {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(above), func(row string) bool { return harness.Bare(row) == "" })
}

// awaitCursor waits until the cursor of the dialog is where a key should lead, and returns its row:
// -1 when that does not come, or the dialog stays another one.
func (s *Supervisor) awaitCursor(ctx context.Context, d shownDialog, asked []string, is func(rows []string, at int) bool) (int, error) {
	for deadline := time.Now().Add(dialogWait); ; time.Sleep(dialogPoll) {
		shown, err := s.input.View(ctx, d.pane)
		if err != nil {
			return -1, err
		}
		if rows, no := d.look(shown); no == "" {
			// Any other rows can be the same dialog, half drawn.
			if body := d.withoutHints(rows); len(body) >= len(asked) {
				if now, at := cursorRow(body[len(body)-len(asked):]); slices.Equal(now, asked) && at >= 0 && is(rows, at) {
					return at, nil
				}
			}
		}
		if time.Now().After(deadline) {
			return -1, nil
		}
	}
}

// markedValue is the value in a row that has the cursor, where the arrows change it.
var markedValue = regexp.MustCompile(`‹ (.+) ›$`)

func withoutValueMarks(row string) string {
	return markedValue.ReplaceAllString(strings.TrimRight(row, " "), "$1")
}

// cursorRow returns the rows without the marks of the cursor, and the last one that had it, -1
// for none.
func cursorRow(rows []string) (unmarked []string, at int) {
	at = -1
	for i, row := range rows {
		if text := strings.TrimLeft(row, " "); strings.HasPrefix(text, "❯ ") || strings.HasPrefix(text, "› ") {
			at = i
			row = strings.Repeat(" ", len(row)-len(text)+1) + withoutValueMarks(strings.TrimLeft(text, "❯›"))
		}
		unmarked = append(unmarked, strings.TrimRight(row, " "))
	}
	return unmarked, at
}

// rowOf finds the row with that text, -1 when there is none or more than one.
func rowOf(rows []string, line string) int {
	line = withoutValueMarks(line)
	is := func(row string) bool { return harness.Bare(row) == harness.Bare(line) }
	at := slices.IndexFunc(rows, is)
	if harness.Bare(line) == "" || at < 0 || slices.ContainsFunc(rows[at+1:], is) {
		return -1
	}
	return at
}

// DialogScreen tells whether something holds the agent in place of its message box. It is
// unknown unless the session has its agent in that conversation.
func (s *Supervisor) DialogScreen(ctx context.Context, id, conversationID string) (harness.Held, error) {
	if _, choosing := s.choosing.Load(id); choosing {
		return harness.HeldUnknown, nil
	}
	to, refusal, err := s.recipientOf(ctx, id)
	if err != nil || refusal != "" || !slices.ContainsFunc(to.talks, func(c conversation) bool { return c.id == conversationID }) {
		return harness.HeldUnknown, err
	}
	now := time.Now()
	shown, err := s.input.View(ctx, to.pane)
	if err != nil || shown.Scrolled || strings.TrimSpace(shown.Styled) == "" || harness.SubagentShown(shown) {
		return harness.HeldUnknown, err // behind a subagent the main agent's dialog can be out of sight
	}
	if _, no := s.dialogOf(ctx, s.withResumeStartup(to).withScreenChoice(shown), shown, now); no == "" {
		return harness.HeldTaken, nil
	}
	if boxShown(shown) {
		return harness.HeldMessageBox, nil
	}
	return harness.HeldUnknown, nil // such as the transcript view, with anything behind it
}
