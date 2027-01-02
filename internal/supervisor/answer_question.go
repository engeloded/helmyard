package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/store"
)

// QuestionRef names a call in a conversation that asks the user something.
type QuestionRef struct{ Conversation, Entry string }

// QuestionAnswer is what the user chose for one question: options by their place, and an answer
// in their own words.
type QuestionAnswer struct {
	Choices []int  `json:"choices"`
	Own     string `json:"own"`
}

// ErrBadAnswer means that the answers do not fit the questions.
var ErrBadAnswer = errors.New("supervisor: the answers do not fit the questions")

// errDialogChanged means that the agent's screen did not show what a key should have led to, so
// no more were pressed.
var errDialogChanged = errors.New("supervisor: the question on the screen is not as expected")

// How long the agent may take to show what a key did and to write the answers down, and how
// often to look.
var (
	dialogWait = 5 * time.Second
	answerWait = 10 * time.Second
	dialogPoll = 60 * time.Millisecond
)

// AnswerFromChat gives the agent the user's answers to a call that asks something. A question
// that holds the agent is answered in its dialog. One that does not is answered with a message
// of the given id; one that is on record is not sent again.
func (s *Supervisor) AnswerFromChat(ctx context.Context, sessionID, messageID string, ref QuestionRef, answers []QuestionAnswer) (store.SessionMessage, error) {
	known, err := s.SentFromChat(sessionID, messageID)
	if !errors.Is(err, store.ErrNotFound) {
		return known, err
	}
	m := store.SessionMessage{ID: messageID, SessionID: sessionID}
	ctx = context.WithoutCancel(ctx)
	file, asked, err := s.askedIn(ctx, m.SessionID, ref)
	if err != nil {
		return store.SessionMessage{}, err
	}
	if answers, err = fitted(asked.Questions, answers); err != nil {
		return store.SessionMessage{}, err
	}
	if !asked.Open() {
		return refusedAnswer(m, store.RefusedQuestion), nil
	}
	if asked.Async {
		sent, err := s.SendFromChat(ctx, sessionID, messageID, UserMessage{Text: answerText(asked.Questions, answers), AtOnce: true})
		return sent.SessionMessage, err
	}
	if slices.ContainsFunc(answers, func(a QuestionAnswer) bool { return strings.HasSuffix(a.Own, "✔") }) {
		return store.SessionMessage{}, ErrMarkedAnswer
	}
	if !typeable(asked.Questions) {
		return store.SessionMessage{}, fmt.Errorf("%w: no digit chooses one of so many options", ErrBadAnswer)
	}
	return s.inDialog(ctx, m, file, ref, asked.Questions, answers, func(d *questionDialog) error { return d.answer(answers) })
}

// DeclineFromChat closes the dialog of a question without an answer, which ends the turn.
func (s *Supervisor) DeclineFromChat(ctx context.Context, sessionID string, ref QuestionRef) (store.SessionMessage, error) {
	m := store.SessionMessage{SessionID: sessionID}
	ctx = context.WithoutCancel(ctx)
	file, asked, err := s.askedIn(ctx, m.SessionID, ref)
	if err != nil {
		return store.SessionMessage{}, err
	}
	if asked.Async {
		return store.SessionMessage{}, fmt.Errorf("%w: nothing waits for this one", ErrBadAnswer)
	}
	return s.inDialog(ctx, m, file, ref, asked.Questions, nil, (*questionDialog).decline)
}

func refusedAnswer(m store.SessionMessage, why store.MessageRefusal) store.SessionMessage {
	m.Outcome, m.Reason = store.MessageRefused, why
	return m
}

func (s *Supervisor) askedIn(ctx context.Context, sessionID string, ref QuestionRef) (chat.File, chat.Asked, error) {
	file, err := s.Conversation(ctx, sessionID)
	if err != nil {
		return chat.File{}, chat.Asked{}, err
	}
	asked, err := chat.ReadAsked(file, ref.Conversation, ref.Entry)
	return file, asked, err
}

// typeable reports that each option has a digit, and the line for own words too.
func typeable(questions []chat.Question) bool {
	return !slices.ContainsFunc(questions, func(q chat.Question) bool { return len(q.Options)+1 > 9 })
}

// ErrMarkedAnswer refuses own words that end as an answer does that is chosen already: on the
// screen nobody could tell them apart.
var ErrMarkedAnswer = fmt.Errorf("%w: it ends in ✔", ErrBadAnswer)

// maxAnswerRunes bounds an answer in the user's own words, which has one line in the dialog.
const maxAnswerRunes = 2000

// fitted returns the answers as they are entered, or ErrBadAnswer.
func fitted(questions []chat.Question, answers []QuestionAnswer) ([]QuestionAnswer, error) {
	if len(answers) != len(questions) {
		return nil, fmt.Errorf("%w: %d for %d", ErrBadAnswer, len(answers), len(questions))
	}
	out := make([]QuestionAnswer, len(answers))
	for i, a := range answers {
		q := questions[i]
		own := strings.Join(strings.Fields(a.Own), " ")
		given := len(a.Choices)
		if own != "" {
			given++
		}
		switch {
		case given == 0, given > 1 && !q.Multi:
			return nil, fmt.Errorf("%w: question %d has %d", ErrBadAnswer, i+1, given)
		case len([]rune(own)) > maxAnswerRunes:
			return nil, fmt.Errorf("%w: answer %d is too long", ErrBadAnswer, i+1)
		case slices.ContainsFunc(a.Choices, func(c int) bool { return c < 0 || c >= len(q.Options) }):
			return nil, fmt.Errorf("%w: question %d has no such option", ErrBadAnswer, i+1)
		}
		out[i] = QuestionAnswer{Choices: slices.Compact(slices.Sorted(slices.Values(a.Choices))), Own: own}
	}
	return out, nil
}

// parts are the options and the words that make up an answer.
func (a QuestionAnswer) parts(q chat.Question) []string {
	var parts []string
	for _, c := range a.Choices {
		parts = append(parts, q.Options[c].Label)
	}
	if a.Own != "" {
		parts = append(parts, a.Own)
	}
	return parts
}

func answerText(questions []chat.Question, answers []QuestionAnswer) string {
	var parts []string
	for i, q := range questions {
		parts = append(parts, q.Text+"\n"+strings.Join(answers[i].parts(q), ", "))
	}
	return strings.Join(parts, "\n\n")
}

// inDialog works in the dialog of the questions while nobody else types. Before the first key
// it is a refusal that the dialog is not there. After it, only the conversation tells what came
// of it.
func (s *Supervisor) inDialog(ctx context.Context, m store.SessionMessage, file chat.File, ref QuestionRef, questions []chat.Question, answers []QuestionAnswer, work func(*questionDialog) error) (store.SessionMessage, error) {
	to, release, refusal, err := s.takeKeys(ctx, m.SessionID)
	if err != nil {
		return store.SessionMessage{}, err
	}
	if refusal != "" {
		return refusedAnswer(m, refusal), nil
	}
	defer release()
	s.makeRoom(ctx, m.SessionID, to.pane) // each step is checked on the screen
	shown, err := s.viewPrompt(ctx, to, true)
	if err != nil {
		return store.SessionMessage{}, err
	}
	if refusal = elsewhere(shown); refusal != "" {
		return refusedAnswer(m, refusal), nil
	}
	room := &questionRoom{ctx: ctx, id: m.SessionID, input: s.input, to: to, questions: questions, answers: answers}
	defer room.close()
	if !boxShown(shown) { // with that there is no dialog
		if err := room.open(); err != nil {
			return refusedAnswer(m, store.RefusedBusy), nil
		}
	}
	d := &questionDialog{ctx: ctx, input: s.input, to: to, questions: questions, room: room,
		asked:  func() (chat.Asked, error) { return chat.ReadAsked(file, ref.Conversation, ref.Entry) },
		exited: func() bool { return s.agentLeft(ctx, to) },
	}
	switch err := work(d); {
	case err == nil:
		m.Outcome = store.MessageDelivered
	case !d.touched && errors.Is(err, errDialogChanged):
		return refusedAnswer(m, store.RefusedQuestion), nil
	case !d.touched:
		return store.SessionMessage{}, err
	default:
		log.Printf("answer to a question of session %s: %v", m.SessionID, err)
		m.Outcome = store.MessageUnconfirmed
	}
	return m, nil
}
