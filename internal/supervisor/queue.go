package supervisor

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/letter"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/tmux"
)

// QueueOutcome is what came of sending what an agent has queued, or of taking it back.
type QueueOutcome string

const (
	// QueueDone means the agent's queue is empty.
	QueueDone QueueOutcome = "done"
	// QueueRefused means that no key was pressed, for the given reason.
	QueueRefused QueueOutcome = "refused"
	// QueueUnconfirmed means that keys were pressed, but the queue was not seen to be empty.
	QueueUnconfirmed QueueOutcome = "unconfirmed"
)

type QueueResult struct {
	Outcome QueueOutcome
	Reason  store.MessageRefusal // "" unless refused
	Returned
}

// Returned is what an agent gave back unread. It is no longer in the agent's message box, unless
// Left says that some text is.
type Returned struct {
	Messages []UserMessage
	Left     bool
}

// queueTail is how much of the end of a conversation is read for what is queued. An agent keeps
// nothing queued for longer than one step or one answer.
const queueTail = 2 << 20

var errQueueUnseen = errors.New("supervisor: the agent's queue is not on its screen")

// Queued are the messages that the session's agent has yet to read. known is false when it does
// not tell now, such as behind a dialog.
func (s *Supervisor) Queued(ctx context.Context, id string, file chat.File) (queued []harness.Queued, known bool) {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return nil, false
	}
	switch queue := harness.QueueOf(row.Harness); {
	case queue.FromLine != nil:
		queued, err = queuedInFile(file.Path, queue, file.IdleSince)
	case queue.FromScreen != nil:
		to, refusal, toErr := s.recipientOf(ctx, id)
		if toErr != nil || refusal != "" {
			return nil, false
		}
		queued, err = s.queuedOnScreen(ctx, to.pane, queue)
	default:
		return nil, false
	}
	return queued, err == nil
}

// queueOf is what the agent of the recipient has queued.
func (s *Supervisor) queueOf(ctx context.Context, to recipient) ([]harness.Queued, error) {
	if to.queue.FromScreen != nil {
		return s.queuedOnScreen(ctx, to.pane, to.queue)
	}
	if to.queue.FromLine == nil || len(to.talks) == 0 {
		return nil, nil
	}
	talk, err := lastWritten(s.withNewTalks(to))
	if err != nil {
		return nil, err
	}
	idle, err := idleSince(talk)
	if err != nil {
		return nil, err
	}
	return queuedInFile(talk.path, to.queue, idle)
}

func (s *Supervisor) queuedOnScreen(ctx context.Context, pane tmux.Pane, queue harness.Queue) ([]harness.Queued, error) {
	shown, err := s.input.View(ctx, pane)
	if err != nil {
		return nil, err
	}
	if box := harness.ReadComposer(shown); box == harness.ComposerMissing || box == harness.ComposerElsewhere {
		return nil, errQueueUnseen
	}
	rows := shown.Rows()
	return append([]harness.Queued{}, queue.FromScreen(rows)...), nil
}

// queuedInFile reads the end of a conversation. An agent that is idle since after a message was
// queued has none: it reads them all before that.
func queuedInFile(path string, queue harness.Queue, idle time.Time) ([]harness.Queued, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	lines, err := linesAfter(path, max(0, info.Size()-queueTail))
	if err != nil {
		return nil, err
	}
	var queued []harness.Queued
	for _, line := range lines {
		if bytes.Contains(line, []byte(`"queue-operation"`)) || bytes.Contains(line, []byte(`"promptSource"`)) {
			queued = queue.FromLine(queued, line)
		}
	}
	return slices.DeleteFunc(append([]harness.Queued{}, harness.Messages(queued)...), func(q harness.Queued) bool {
		return !idle.IsZero() && q.At.Before(idle)
	}), nil
}

var photoMarks = regexp.MustCompile(`\[Image#\d+\]`)

// sameMessage reports that what is queued is the message, as far as it is shown.
func sameMessage(q harness.Queued, m UserMessage) bool {
	shown := harness.Bare(q.Text)
	if len(photoMarks.FindAllString(shown, -1)) != len(m.Photos) {
		return false
	}
	shown, text := photoMarks.ReplaceAllString(shown, ""), harness.Bare(m.Text)
	if start, cut := strings.CutSuffix(shown, "…"); cut && !q.Whole {
		return strings.HasPrefix(text, start)
	}
	return shown == text
}

// inFull finds the whole of each message that is queued: the page knows what it sent, with the
// photos, and the agent can tell the rest itself. Two can start the same, so each that the page
// knows stands for one, the newest first. ok is false when neither has one of them.
func inFull(queued []harness.Queued, known []UserMessage) (messages []UserMessage, ok bool) {
	known = slices.Clone(known)
	for _, q := range slices.Backward(queued) {
		at := -1
		for i, m := range known {
			if sameMessage(q, m) {
				at = i
			}
		}
		switch {
		case at >= 0:
			messages, known = append(messages, known[at]), slices.Delete(known, at, at+1)
		case q.Whole && !photoMarks.MatchString(harness.Bare(q.Text)):
			messages = append(messages, UserMessage{Text: strings.TrimSpace(q.Text)})
		default:
			return nil, false
		}
	}
	slices.Reverse(messages)
	return messages, true
}

// boxHoldsAll reports that the message box holds just these, one after the other. In shell mode
// it can hold them too: that tells whose text it is, but nothing may be entered there.
func boxHoldsAll(shown harness.Screen, messages []UserMessage) bool {
	all := together(messages)
	if harness.GivenBack(shown, all.Text, len(all.Photos)) {
		return true
	}
	typed, ok := harness.BoxText(shown)
	if !ok || harness.InShellMode(shown) {
		return false
	}
	rest := harness.Bare(all.Text)
	parts := pastes.Split(photoMarks.ReplaceAllString(harness.Bare(typed), ""), -1)
	for i, part := range parts[:len(parts)-1] {
		at := strings.Index(rest, part)
		if at < 0 || i == 0 && at > 0 {
			return false
		}
		rest = rest[at+len(part):]
	}
	last := parts[len(parts)-1]
	return rest == last || len(parts) > 1 && strings.HasSuffix(rest, last)
}

// pastes stand for long parts of a text in a message box.
var pastes = regexp.MustCompile(`\[Pasted(?:text#\d+(?:\+\d+lines?)?|Content\d+chars)\]`)

func together(messages []UserMessage) (all UserMessage) {
	var texts []string
	for _, m := range messages {
		if m.Text != "" {
			texts = append(texts, m.Text)
		}
		all.Photos = append(all.Photos, m.Photos...)
	}
	all.Text = strings.Join(texts, "\n")
	return all
}

// TakeBackQueued empties the agent's queue and returns what was in it.
func (s *Supervisor) TakeBackQueued(ctx context.Context, id string, known []UserMessage) (QueueResult, error) {
	ctx = context.WithoutCancel(ctx)
	to, release, refusal, err := s.takeQueue(ctx, id)
	if err != nil || refusal != "" {
		return QueueResult{Outcome: QueueRefused, Reason: refusal}, err
	}
	defer release()
	back, refusal, err := s.emptyQueue(ctx, to, known)
	switch {
	case err != nil:
		return QueueResult{}, err
	case refusal != "":
		return QueueResult{Outcome: QueueRefused, Reason: refusal}, nil
	case back.Left:
		return QueueResult{Outcome: QueueUnconfirmed, Returned: back}, nil
	}
	return QueueResult{Outcome: QueueDone, Returned: back}, nil
}

// SendQueuedNow has the agent read at once all that it has queued, in its order.
func (s *Supervisor) SendQueuedNow(ctx context.Context, id string, known []UserMessage) (QueueResult, error) {
	ctx = context.WithoutCancel(ctx)
	to, release, refusal, err := s.takeQueue(ctx, id)
	if err != nil || refusal != "" {
		return QueueResult{Outcome: QueueRefused, Reason: refusal}, err
	}
	defer release()
	return s.sendQueued(ctx, to, known)
}

func (s *Supervisor) sendQueued(ctx context.Context, to recipient, known []UserMessage) (QueueResult, error) {
	queued, err := s.queueOf(ctx, to)
	if err != nil || len(queued) == 0 {
		return QueueResult{Outcome: QueueDone}, err
	}
	switch {
	case len(to.queue.SendNowKeys) > 0:
		for _, key := range to.queue.SendNowKeys {
			if err := s.input.Press(ctx, to.pane, key); err != nil {
				return QueueResult{}, err
			}
		}
	case len(queued) == 1:
		if result, err := s.sendOne(ctx, to, queued[0], known); err != nil || result.Outcome != "" {
			return result, err
		}
	case slices.ContainsFunc(queued, func(q harness.Queued) bool { return harness.IsCommand(q.Text) }):
		return QueueResult{Outcome: QueueRefused, Reason: store.RefusedQueue}, nil // it would be text among others
	default:
		back, refusal, err := s.emptyQueue(ctx, to, known)
		if err != nil {
			return QueueResult{}, err
		}
		if refusal != "" {
			return QueueResult{Outcome: QueueRefused, Reason: refusal}, nil
		}
		if back.Left {
			return QueueResult{Outcome: QueueUnconfirmed, Returned: back}, nil
		}
		all := together(back.Messages)
		room := s.roomForBox(to)
		defer room.close()
		err = s.input.Submit(ctx, to.pane, all.Photos, all.typed(), room.whole(ctx, func() string {
			if shown, err := s.input.View(ctx, to.pane); err != nil || harness.InShellMode(shown) || !boxHoldsAll(shown, back.Messages) {
				return ""
			}
			return "Enter"
		}))
		if err != nil {
			// The text is in the message box, or nowhere but here.
			if shown, err := s.input.View(ctx, to.pane); err == nil && (harness.ReadComposer(shown) == harness.ComposerEmpty || harness.InShellMode(shown) && s.clearBox(ctx, to)) {
				return QueueResult{Outcome: QueueUnconfirmed, Returned: back}, nil
			}
			return QueueResult{Outcome: QueueUnconfirmed, Returned: Returned{Left: true}}, nil
		}
	}
	for deadline := time.Now().Add(stopWait); time.Now().Before(deadline); time.Sleep(stopPoll) {
		shown, err := s.input.View(ctx, to.pane)
		if err != nil || harness.ReadComposer(shown) != harness.ComposerEmpty {
			continue
		}
		if queued, err := s.queueOf(ctx, to); err == nil && len(queued) == 0 {
			return QueueResult{Outcome: QueueDone}, nil
		}
	}
	return QueueResult{Outcome: QueueUnconfirmed}, nil
}

// sendOne has the agent read the one message that it has queued: it comes back into the message box
// and is entered there. Agents give a text back without the space that keeps one with a "!" from
// being a shell line, so the box is looked at right before the Enter. It has an outcome only when
// the message was not entered.
func (s *Supervisor) sendOne(ctx context.Context, to recipient, queued harness.Queued, known []UserMessage) (QueueResult, error) {
	message, whole := inFull([]harness.Queued{queued}, known)
	if !whole && strings.HasPrefix(strings.TrimSpace(queued.Text), harness.ShellMark) {
		return QueueResult{Outcome: QueueRefused, Reason: store.RefusedQueue}, nil // it could not be returned
	}
	talks, _, err := allEnded(to.talks, atAnyTime)
	if err != nil {
		return QueueResult{}, err
	}
	to.talks = talks
	if err := s.input.Press(ctx, to.pane, to.queue.TakeBackKey); err != nil {
		return QueueResult{}, err
	}
	if _, came := s.awaitBox(ctx, to); !came {
		return QueueResult{}, nil // the agent has read it
	}
	var itself bool // nothing but the message is in the box
	for deadline := time.Now().Add(boxWait); ; time.Sleep(stopPoll) {
		shown, err := s.input.View(ctx, to.pane)
		itself = err == nil && whole && boxHoldsAll(shown, message)
		// Enter sends whatever is there, so that has to be the message, and not in shell mode.
		if err == nil && !harness.InShellMode(shown) && (itself || !whole && boxBegins(shown, queued)) {
			return QueueResult{}, s.input.Press(ctx, to.pane, "Enter")
		}
		if time.Now().After(deadline) {
			break
		}
	}
	// The user's own text, a message that was queued since, or one of another session, which is not
	// the user's to get back.
	if !itself || isLetter(message[0].Text) {
		return QueueResult{Outcome: QueueUnconfirmed, Returned: Returned{Left: true}}, nil
	}
	back := Returned{Left: !s.clearBox(ctx, to)}
	if !back.Left && !s.wereRead(to, message[0]) {
		back.Messages = message
	}
	return QueueResult{Outcome: QueueRefused, Reason: store.RefusedQueue, Returned: back}, nil
}

// stopQueued empties the queue of an agent that is about to be stopped. What cannot be read whole
// goes into the message box in the terminal, by the key here or when the agent stops.
func (s *Supervisor) stopQueued(ctx context.Context, to recipient, known []UserMessage) (Returned, error) {
	back, refusal, err := s.emptyQueue(ctx, to, known)
	if err != nil || refusal == "" {
		return back, err
	}
	if to.queue.StopReturns {
		return Returned{Left: true}, nil
	}
	if to.talks, _, err = allEnded(to.talks, atAnyTime); err != nil {
		return Returned{}, err
	}
	if err := s.input.Press(ctx, to.pane, to.queue.TakeBackKey); err != nil {
		return Returned{}, err
	}
	_, came := s.awaitBox(ctx, to)
	if _, read := s.awaitRecord(to, UserMessage{}, func(texts []string) bool { return len(texts) > 0 }); read {
		return Returned{Left: came && !s.clearBox(ctx, to)}, nil // an earlier message came
	}
	return Returned{Left: true}, nil
}

// takeQueue finds the session's agent with an empty message box: a message that is taken back
// replaces what is in that.
func (s *Supervisor) takeQueue(ctx context.Context, id string) (recipient, func(), store.MessageRefusal, error) {
	to, release, refusal, err := s.takeKeys(ctx, id)
	if err != nil || refusal != "" {
		return recipient{}, nil, refusal, err
	}
	taken := false
	defer func() { // also after a panic
		if !taken {
			release()
		}
	}()
	shown, err := s.viewPrompt(ctx, to, true)
	if err == nil {
		switch harness.ReadComposer(shown) {
		case harness.ComposerEmpty:
			taken = true
			return to, release, "", nil
		case harness.ComposerDraft:
			refusal = store.RefusedDraft
		case harness.ComposerElsewhere:
			refusal = elsewhere(shown)
		default:
			refusal = store.RefusedBusy
		}
	}
	return recipient{}, nil, refusal, err
}

// emptyQueue takes back what the agent has queued, while its message box is empty. It takes
// nothing when it does not know the whole of a message. The agent can read some meanwhile:
// those do not come back.
func (s *Supervisor) emptyQueue(ctx context.Context, to recipient, known []UserMessage) (Returned, store.MessageRefusal, error) {
	var back Returned
	// First, so that what the agent reads from now on is on record past this.
	talks, _, err := allEnded(to.talks, atAnyTime)
	if err != nil {
		return back, "", err
	}
	to.talks = talks
	queued, err := s.queueOf(ctx, to)
	if err != nil {
		return back, "", err
	}
	messages, ok := inFull(queued, known)
	// What another session wrote is not the user's to get back: it stays where it is.
	if !ok || slices.ContainsFunc(messages, func(m UserMessage) bool { return isLetter(m.Text) }) {
		return back, store.RefusedQueue, nil
	}
	for len(messages) > 0 {
		if err := s.input.Press(ctx, to.pane, to.queue.TakeBackKey); err != nil {
			if len(back.Messages) == 0 {
				return back, "", err
			}
			back.Left = true // what came back so far is nowhere else
			return back, "", nil
		}
		last := messages[len(messages)-1]
		shown, came := s.awaitBox(ctx, to)
		if !came {
			// Without a record that the agent has read them, they can still come into the box.
			_, read := s.awaitRecord(to, last, func([]string) bool { return false })
			back.Left = !read
			return back, "", nil
		}
		if to.queue.TakenBack != nil {
			var read bool
			if messages, read = s.takenBack(to, queued, messages, shown); read {
				// The key brought an earlier message of the user.
				back.Left = !s.clearBox(ctx, to)
				return back, "", nil
			}
			if len(messages) == 0 {
				back.Left = true // nothing says what is in the box, so it stays there
				return back, "", nil
			}
		}
		from := len(messages) - 1
		if to.queue.TakesAllBack {
			from = 0
		}
		for from < len(messages) && !boxHoldsAll(shown, messages[from:]) {
			from++
		}
		if from == len(messages) && to.queue.TakenBack == nil && s.wereRead(to, last) {
			// The agent has read them, and the key brought an earlier message of the user.
			back.Left = !s.clearBox(ctx, to)
			return back, "", nil
		}
		if from == len(messages) {
			back.Left = true
			return back, "", nil
		}
		// They are in no queue any more, whether or not the box can be emptied.
		back.Messages = append(slices.Clone(messages[from:]), back.Messages...)
		if !s.clearBox(ctx, to) {
			back.Left = true
			return back, "", nil
		}
		if to.queue.TakesAllBack {
			break
		}
		messages = messages[:from]
	}
	return back, "", nil
}

// boxWait is how long the agent may take to put a message into its box.
var boxWait = time.Second

// queueRecordWait is how long the agent may take to write down what it did with its queue.
var queueRecordWait = 5 * time.Second

// takenBack are the messages that the agent wrote down as taken back, now that its box shows them.
// read says that it wrote down that it has read them all.
func (s *Supervisor) takenBack(to recipient, queued []harness.Queued, messages []UserMessage, shown harness.Screen) (back []UserMessage, read bool) {
	_, read = s.awaitRecord(to, messages[len(messages)-1], func(texts []string) bool {
		back = nil
		for i, q := range queued {
			if at := slices.Index(texts, q.Text); at >= 0 {
				back, texts = append(back, messages[i]), slices.Delete(texts, at, at+1)
			}
		}
		return len(back) > 0 && boxHoldsAll(shown, back)
	})
	return back, read
}

// awaitRecord looks at what the agent wrote down since allEnded, until what it took back is enough,
// or it has read all that was queued, last included. After queueRecordWait neither is known.
func (s *Supervisor) awaitRecord(to recipient, last UserMessage, enough func(takenBack []string) bool) (ok, read bool) {
	for deadline := time.Now().Add(queueRecordWait); ; time.Sleep(stopPoll) {
		// Taken back leaves nothing queued either, so that is looked for last.
		gone := s.wereRead(to, last)
		texts, err := textsTakenBack(to)
		switch {
		case err != nil: // the next look can succeed
		case enough(texts):
			return true, false
		case gone && len(texts) == 0:
			return false, true
		}
		if time.Now().After(deadline) {
			return false, false
		}
	}
}

func textsTakenBack(to recipient) (texts []string, err error) {
	if to.queue.TakenBack == nil {
		return nil, nil
	}
	for _, talk := range to.talks {
		lines, err := linesAfter(talk.path, talk.size)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			if text, ok := to.queue.TakenBack(line); ok {
				texts = append(texts, text)
			}
		}
	}
	return texts, nil
}

// wereRead reports a record that the agent has read what was queued. One that writes its queue
// down has nothing left there. That it waits for the user since is no record.
func (s *Supervisor) wereRead(to recipient, last UserMessage) bool {
	if to.queue.FromLine == nil {
		return received(s.withNewTalks(to), last.Text, len(last.Photos))
	}
	return len(to.talks) > 0 && !slices.ContainsFunc(to.talks, func(talk conversation) bool {
		queued, err := queuedInFile(talk.path, to.queue, time.Time{})
		return err != nil || len(queued) > 0
	})
}

// linesAfter are the whole lines of a file from an offset on.
func linesAfter(path string, offset int64) ([][]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	var lines [][]byte
	for reader := bufio.NewReaderSize(f, 1<<16); ; {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return lines, nil
		}
		if err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
}

// boxBegins reports that the message box holds what is queued, as far as that is known: how it
// starts.
func boxBegins(shown harness.Screen, queued harness.Queued) bool {
	typed, ok := harness.BoxText(shown)
	if !ok {
		return false
	}
	typed = harness.Bare(typed)
	photos := make([]string, len(photoMarks.FindAllString(typed, -1)))
	if sameMessage(queued, UserMessage{Text: photoMarks.ReplaceAllString(typed, ""), Photos: photos}) {
		return true
	}
	// A long one is there in short, or with its end only.
	return strings.HasSuffix(harness.Bare(queued.Text), "…") && (pastes.MatchString(typed) || harness.ShowsEnd(shown))
}

func isLetter(text string) bool {
	_, _, ok := letter.Read(text)
	return ok
}

// awaitBox waits for text in the message box.
func (s *Supervisor) awaitBox(ctx context.Context, to recipient) (shown harness.Screen, came bool) {
	for deadline := time.Now().Add(boxWait); ; time.Sleep(stopPoll) {
		shown, err := s.input.View(ctx, to.pane)
		if err == nil && harness.ReadComposer(shown) == harness.ComposerDraft {
			return shown, true
		}
		if time.Now().After(deadline) {
			return harness.Screen{}, false
		}
	}
}
