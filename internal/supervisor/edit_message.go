package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// MessageRef names a message of the user as the page of its conversation does.
type MessageRef struct {
	Conversation string
	Entry        string
}

// Edited is what came of sending an earlier message again in other words.
type Edited struct {
	Sent
	// WentBack says that the agent no longer knows the earlier message and what came after it.
	WentBack bool
}

// How long the agent may take to show the next step, and how often to look.
var (
	rewindWait = 3 * time.Second
	rewindPoll = 50 * time.Millisecond
	// rewindOpenWait is for the list itself, which a busy host can take long to show.
	rewindOpenWait = 15 * time.Second
)

const (
	// maxRewindSteps bounds how far back a message can be.
	maxRewindSteps = 200
	// maxRewindScrolls bounds how many rows of a message can be above the screen.
	maxRewindScrolls = 500
	// rewindChoices is more than the agent has lines to choose from.
	rewindChoices = 10
)

var (
	// errStepUnseen means that the screen did not show what the last key was for.
	errStepUnseen = errors.New("supervisor: going back: the screen did not follow")
	// errChosen is a fault after the message was chosen, so the agent can have gone back.
	errChosen = errors.New("supervisor: going back: after the message was chosen")
	// errUnproven means that nobody knows whether the agent went back.
	errUnproven = errors.New("supervisor: going back: the screen does not tell")
)

// EditFromChat takes the conversation back to before an earlier message, and then sends the new one
// as SendFromChat does. It goes back only when the screen shows the very message, and never
// restores files. Without that it leaves the agent's list again, and nothing has changed. When the
// screen does not tell whether the last key was taken, the outcome is unconfirmed.
func (s *Supervisor) EditFromChat(ctx context.Context, sessionID, messageID string, ref MessageRef, message UserMessage) (Edited, error) {
	ctx = context.WithoutCancel(ctx)
	// Whoever asks again with the same id gets what became of the message, and goes back no further.
	known, err := s.SentFromChat(sessionID, messageID)
	if !errors.Is(err, store.ErrNotFound) {
		return Edited{Sent: Sent{SessionMessage: known}, WentBack: err == nil}, err
	}
	message.Shell = false // what takes the place of a message is one
	// Nobody else types into the session until the new message is sent: it would come in between.
	to, release, refusal, err := s.takeQueue(ctx, sessionID) // its box is empty
	wentBack := false
	if err == nil && refusal == "" {
		defer release()
		s.said.forget(sessionID)
		// Known before anything is given up. An edit is never one that the user has confirmed.
		if refusal = commandRefusal(to.row.Harness, UserMessage{Text: message.Text}); refusal == "" {
			wentBack, refusal, err = s.goBack(ctx, to, ref)
		}
	}
	if errors.Is(err, errUnproven) {
		m := store.SessionMessage{ID: messageID, SessionID: sessionID, Outcome: store.MessageUnconfirmed}
		return Edited{Sent: Sent{SessionMessage: m}}, nil
	}
	if err != nil {
		return Edited{WentBack: wentBack}, err
	}
	if refusal != "" {
		m := store.SessionMessage{ID: messageID, SessionID: sessionID, Outcome: store.MessageRefused, Reason: refusal}
		return Edited{Sent: Sent{SessionMessage: m}, WentBack: wentBack}, nil
	}
	sent, err := s.sendAsUser(ctx, sessionID, messageID, message, func(ctx context.Context, id string, e errand) delivery {
		return s.deliverHeld(ctx, id, e, func() {})
	})
	return Edited{Sent: sent, WentBack: true}, err
}

func (s *Supervisor) goBack(ctx context.Context, to recipient, ref MessageRef) (wentBack bool, refusal store.MessageRefusal, err error) {
	how := harness.RewindOf(to.row.Harness)
	if how.Marked == nil {
		return false, store.RefusedUnfound, nil
	}
	messages, refusal, err := messagesToTakeBack(to, harness.FormatOf(to.row.Harness), ref)
	if err != nil || refusal != "" {
		return false, refusal, err
	}
	// Last, since a turn can start at any time, and the first key would stop it.
	if refusal, err := s.worksOrAsks(ctx, to); err != nil || refusal != "" {
		return false, refusal, err
	}
	r := rewinding{s: s, to: to, Rewind: how}
	err = r.goTo(ctx, messages)
	if err != nil {
		log.Printf("edit: session=%s: %v", to.row.ID, err)
	}
	if err != nil && !errors.Is(err, errChosen) {
		r.leave(ctx)
		return false, store.RefusedUnfound, nil
	}
	room := s.roomForBox(to)
	defer room.closeDrawn() // the new message follows
	if r.awaitText(ctx, room, messages[0]) {
		if !s.clearBox(ctx, to) {
			return true, store.RefusedDraft, nil
		}
		return true, "", nil
	}
	if shown, err := s.input.View(ctx, to.pane); err != nil || r.stageOf(shown) == stageNone {
		return false, "", errUnproven
	}
	r.leave(ctx)
	return false, store.RefusedUnfound, nil // it did not take the last key
}

// messagesToTakeBack are the message to go back to and those after it.
func messagesToTakeBack(to recipient, format harness.TranscriptFormat, ref MessageRef) ([]chat.Entry, store.MessageRefusal, error) {
	if len(to.talks) == 0 {
		return nil, store.RefusedUnfound, nil
	}
	talk, err := lastWritten(to.talks)
	if err != nil {
		return nil, "", err
	}
	messages, err := chat.MessagesFrom(chat.File{ID: talk.id, Path: talk.path, Format: format}, ref.Conversation, ref.Entry)
	if errors.Is(err, chat.ErrStartAgain) || errors.Is(err, chat.ErrNoEntry) {
		return nil, store.RefusedUnfound, nil // it was taken back meanwhile
	}
	if err != nil {
		return nil, "", err
	}
	if len(messages) == 0 || messages[0].Photos > 0 || runsByItself(messages[0].Text) {
		return nil, store.RefusedUnfound, nil
	}
	return messages, "", nil
}

func (s *Supervisor) worksOrAsks(ctx context.Context, to recipient) (store.MessageRefusal, error) {
	if waits, err := s.asksAnything(to.talks, true); err != nil {
		return "", err
	} else if waits {
		return store.RefusedQuestion, nil
	}
	if queued, err := s.queueOf(ctx, to); err != nil || len(queued) > 0 {
		return store.RefusedQueue, err
	}
	if busy, err := s.works(ctx, to); err != nil || busy {
		return store.RefusedBusy, err
	}
	return "", nil
}

// runsByItself is a command, or a line for the shell. An agent has them among the messages, and
// the conversation need not.
func runsByItself(text string) bool {
	return strings.HasPrefix(text, "/") || strings.HasPrefix(text, "!")
}

// rewinding is an agent that is asked to go back.
type rewinding struct {
	s  *Supervisor
	to recipient
	harness.Rewind
}

func (r rewinding) press(ctx context.Context, key string) error {
	return r.s.input.Press(ctx, r.to.pane, key)
}

func (r rewinding) marked(shown harness.Screen) (harness.Marked, bool) {
	if shown.Scrolled {
		return harness.Marked{}, false
	}
	rows := shown.PlacedRows() // as the styled ones are
	return r.Marked(rows, harness.InverseOnly(shown.Styled))
}

func (r rewinding) choice(shown harness.Screen) (harness.RewindChoice, bool) {
	if r.Choice == nil || shown.Scrolled {
		return harness.RewindChoice{}, false
	}
	rows := shown.Rows()
	return r.Choice(rows)
}

// await looks at the screen until it is as wanted.
func (r rewinding) await(ctx context.Context, wanted func(harness.Screen) bool) error {
	return r.awaitFor(ctx, rewindWait, wanted)
}

func (r rewinding) awaitFor(ctx context.Context, wait time.Duration, wanted func(harness.Screen) bool) error {
	for deadline := time.Now().Add(wait); ; time.Sleep(rewindPoll) {
		shown, err := r.s.input.View(ctx, r.to.pane)
		if err != nil {
			return err
		}
		if wanted(shown) {
			return nil
		}
		if time.Now().After(deadline) {
			return errStepUnseen
		}
	}
}

// goTo goes back to before the first of the messages. Nothing has changed after an error
// other than errChosen.
func (r rewinding) goTo(ctx context.Context, messages []chat.Entry) error {
	mark, err := r.open(ctx)
	if err != nil {
		return err
	}
	list := reading{shows: r.Shows, messages: messages, at: []int{len(messages) - 1}}
	for steps := 0; ; steps++ {
		if mark, err = r.toStart(ctx, mark); err != nil {
			return err
		}
		if mark.Later >= 0 && mark.Later != steps {
			return errors.New("supervisor: going back: the list moved by itself")
		}
		if mark.Later != 0 { // 0 is the end of the conversation
			if found, err := list.next(mark.Text); err != nil {
				return err
			} else if found {
				return r.confirm(ctx, mark, messages[0])
			}
		}
		if steps == maxRewindSteps {
			return errors.New("supervisor: going back: the message is too far back")
		}
		if err := r.press(ctx, r.BackKey); err != nil {
			return err
		}
		if mark, err = r.awaitMark(ctx, mark); err != nil {
			return err
		}
	}
}

// toStart scrolls until the marked message is on the screen from its first row.
func (r rewinding) toStart(ctx context.Context, mark harness.Marked) (harness.Marked, error) {
	for range maxRewindScrolls {
		if !mark.Cut {
			return mark, nil
		}
		if err := r.press(ctx, r.ScrollKey); err != nil {
			return mark, err
		}
		var err error
		if mark, err = r.awaitMark(ctx, mark); err != nil {
			return mark, err
		}
	}
	return mark, errors.New("supervisor: going back: a message is too long")
}

// awaitMark waits until the screen has another mark than before.
func (r rewinding) awaitMark(ctx context.Context, before harness.Marked) (mark harness.Marked, err error) {
	err = r.await(ctx, func(shown harness.Screen) (ok bool) {
		mark, ok = r.marked(shown)
		return ok && mark != before
	})
	return mark, err
}

func (r rewinding) open(ctx context.Context) (mark harness.Marked, err error) {
	if r.Command != "" {
		command := UserMessage{Text: r.Command}.typed()
		err = r.s.input.Submit(ctx, r.to.pane, nil, command, func() string {
			if shown, err := r.s.input.View(ctx, r.to.pane); err != nil || !harness.ComposerHolds(shown, command, 0) {
				return ""
			}
			return "Enter"
		})
	} else if err = r.press(ctx, "Escape"); err == nil {
		// Without the hint the first one was for something else, and so would be the second.
		if err = r.await(ctx, func(shown harness.Screen) bool {
			rows := shown.Rows()
			return strings.Contains(strings.Join(rows, "\n"), r.Hint)
		}); err == nil {
			err = r.press(ctx, "Escape")
		}
	}
	if err != nil {
		return harness.Marked{}, err
	}
	err = r.awaitFor(ctx, rewindOpenWait, func(shown harness.Screen) (ok bool) {
		mark, ok = r.marked(shown)
		return ok
	})
	return mark, err
}

// confirm chooses the marked message, when that is still the one. Any error once Enter was pressed
// is errChosen.
func (r rewinding) confirm(ctx context.Context, mark harness.Marked, message chat.Entry) error {
	shown, err := r.s.input.View(ctx, r.to.pane)
	if err != nil {
		return err
	}
	if now, ok := r.marked(shown); !ok || now != mark {
		return errStepUnseen
	}
	if err := r.press(ctx, "Enter"); err != nil {
		return fmt.Errorf("%w: %w", errChosen, err)
	}
	if r.Choice == nil {
		return nil
	}
	if err := r.restore(ctx, message); err != nil {
		return fmt.Errorf("%w: %w", errChosen, err)
	}
	return nil
}

// restore has the agent restore the conversation only, when it asks what of the message to restore.
func (r rewinding) restore(ctx context.Context, message chat.Entry) error {
	var at harness.RewindChoice
	see := func(wanted func(harness.RewindChoice) bool) error {
		return r.await(ctx, func(shown harness.Screen) (ok bool) {
			at, ok = r.choice(shown)
			return ok && wanted(at)
		})
	}
	if err := see(func(harness.RewindChoice) bool { return true }); err != nil {
		return err
	}
	for range rewindChoices {
		if !r.Shows(withoutPhotoMarks(at.Text), message.Text) {
			return errors.New("supervisor: going back: the agent asks about another message")
		}
		if at.Conversation {
			return r.press(ctx, "Enter")
		}
		before := at.Line
		if err := r.press(ctx, "Down"); err != nil {
			return err
		}
		if err := see(func(c harness.RewindChoice) bool { return c.Line != before }); err != nil {
			return err
		}
	}
	return errors.New("supervisor: going back: the agent does not offer to restore only the conversation")
}

// awaitText waits until the agent has gone back: then its message box has the text of the message. A box
// that is cut off gets room, since the message is given up by now.
func (r rewinding) awaitText(ctx context.Context, room *boxRoom, message chat.Entry) bool {
	var asked time.Time
	return r.await(ctx, func(shown harness.Screen) bool {
		if r.isOpen(shown) {
			return false
		}
		if harness.BoxCut(shown) && time.Since(asked) >= keepPoll {
			room.grow(ctx)
			asked = time.Now()
			return false // the next look has it
		}
		return harness.ComposerHolds(shown, message.Text, 0)
	}) == nil
}

// isOpen reports that the agent shows its messages, or asks what to restore. Codex can look then
// as if the marked message were in its message box.
func (r rewinding) isOpen(shown harness.Screen) bool {
	_, marked := r.marked(shown)
	_, asks := r.choice(shown)
	return marked || asks
}

// stage is what the agent shows of going back.
type stage int

const (
	stageNone stage = iota
	stageList
	stageChoice
	stageUnread // it is open, and nobody can read it
)

func (r rewinding) stageOf(shown harness.Screen) stage {
	if _, asks := r.choice(shown); asks {
		return stageChoice
	}
	if _, marked := r.marked(shown); marked {
		return stageList
	}
	if r.Titled != nil && r.Titled(shown.Rows()) {
		return stageUnread
	}
	return stageNone
}

// leave closes what is open, also a list that comes only now: the agent can have taken the command
// and be slow to show it.
func (r rewinding) leave(ctx context.Context) {
	// Keys go nowhere else while the terminal is scrolled up.
	if err := r.s.input.LeaveCopyMode(ctx, r.to.pane); err != nil {
		log.Printf("edit: session=%s: leave the list: %v", r.to.row.ID, err)
	}
	closed := r.close(ctx)
	if shown, err := r.s.input.View(ctx, r.to.pane); err == nil && r.Command != "" && harness.ComposerHolds(shown, r.Command, 0) {
		r.s.clearBox(ctx, r.to)
	}
	if !closed && r.await(ctx, func(now harness.Screen) bool { return r.stageOf(now) != stageNone }) == nil {
		r.close(ctx)
	}
}

// close presses Escape for each step that is open, and reports whether there was one. It waits for
// what each key does: Escape with a message box on the screen would open the list again.
func (r rewinding) close(ctx context.Context) (wasOpen bool) {
	for range 3 { // the choices, then the list
		shown, err := r.s.input.View(ctx, r.to.pane)
		if err != nil {
			return wasOpen
		}
		at := r.stageOf(shown)
		if at == stageNone {
			return wasOpen
		}
		wasOpen = true
		if err := r.press(ctx, "Escape"); err != nil {
			return wasOpen
		}
		if r.await(ctx, func(now harness.Screen) bool { return r.stageOf(now) != at }) != nil {
			return wasOpen
		}
	}
	return wasOpen
}
