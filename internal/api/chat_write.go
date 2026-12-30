package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/photos"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/supervisor"
)

// ChatInput is what a person sends from Chat.
type ChatInput struct {
	// ID is made by the page. A message with an ID that is on record is not typed again.
	ID   string `json:"id"`
	Text string `json:"text"`
	// Photos are the names of stored ones, in their order.
	Photos []string `json:"photos"`
	// Start is the version of the plan beside the conversation that the agent is to begin with, in
	// place of a text.
	Start string `json:"start"`
	// Sure confirms a command that was refused as "unsure".
	Sure bool `json:"sure"`
	// Shell runs the text, which begins with "!", as a shell line of the user. The page sets it only
	// for what stands in its message box, with a sign that this will run.
	Shell bool `json:"shell"`
}

// Chats reads the conversations of sessions, and types into one for a person.
type Chats interface {
	// Conversation is the one a session is in now, or a chat.NoConversation.
	Conversation(ctx context.Context, sessionID string) (chat.File, error)
	SendFromChat(ctx context.Context, sessionID, messageID string, m supervisor.UserMessage) (supervisor.Sent, error)
	// Beside is the file that its agent has put beside the conversation.
	Beside(file chat.File) (chat.SideFile, error)
	// Subagents are those that its agent started within itself.
	Subagents(ctx context.Context, sessionID string, file chat.File) ([]chat.Subagent, error)
	// Running are the commands that its agent has left running, with the end of their output or without.
	Running(ctx context.Context, sessionID string, file chat.File, withOutput bool) ([]chat.RunningCommand, error)
	// EditFromChat has the agent forget an earlier message and all after it, and sends this instead.
	EditFromChat(ctx context.Context, sessionID, messageID string, ref supervisor.MessageRef, m supervisor.UserMessage) (supervisor.Edited, error)
	// SentFromChat is what became of a message, or store.ErrNotFound when it never came.
	SentFromChat(sessionID, messageID string) (store.SessionMessage, error)
	// CancelLine takes a shell line back that still waits for the agent.
	CancelLine(sessionID, messageID string) (bool, error)
	// StopAgent stops it. known is what the page sent, for the messages that come back. Unless they
	// are kept it takes none back.
	StopAgent(ctx context.Context, sessionID string, known []supervisor.UserMessage, kept bool) (supervisor.StopResult, error)
	// SendQueuedNow has the agent read at once what it has queued.
	SendQueuedNow(ctx context.Context, sessionID string, known []supervisor.UserMessage) (supervisor.QueueResult, error)
	// TakeBackQueued returns that instead.
	TakeBackQueued(ctx context.Context, sessionID string, known []supervisor.UserMessage) (supervisor.QueueResult, error)
	// Queued are the messages that its agent has yet to read.
	Queued(ctx context.Context, sessionID string, file chat.File) (queued []harness.Queued, known bool)
	// AnswerFromChat gives the agent a person's answers to what it asked.
	AnswerFromChat(ctx context.Context, sessionID, messageID string, ref supervisor.QuestionRef, answers []supervisor.QuestionAnswer) (store.SessionMessage, error)
	// DeclineFromChat closes the question without one.
	DeclineFromChat(ctx context.Context, sessionID string, ref supervisor.QuestionRef) (store.SessionMessage, error)
	// PressDialogKey presses a key in the agent's dialog while that still ends with what was seen.
	PressDialogKey(ctx context.Context, sessionID, key string, seen supervisor.Seen) (store.MessageRefusal, error)
	// ChooseDialogLine chooses a line there that has no number.
	ChooseDialogLine(ctx context.Context, sessionID, line string, seen supervisor.Seen) (store.MessageRefusal, error)
	// EnterSignInAddress gives the agent the address where the sign-in to an MCP server ended.
	EnterSignInAddress(ctx context.Context, sessionID, address string, seen supervisor.Seen) (store.MessageRefusal, error)
	// AgentScreen is what holds the agent on its screen.
	AgentScreen(ctx context.Context, sessionID string) (supervisor.AgentScreen, error)
	AgentReady(ctx context.Context, sessionID string) (bool, error)
	// PlanToApprove is the plan that the agent asks about, with its choices.
	PlanToApprove(ctx context.Context, sessionID string) (supervisor.Plan, error)
	// AnswerPlan makes a person's choice about it.
	AnswerPlan(ctx context.Context, sessionID string, answer supervisor.PlanAnswer) (store.SessionMessage, error)
	// Commands are what a message can call by name.
	Commands(ctx context.Context, sessionID string) (supervisor.Offer, error)
	// Models are those that the agent offers, and ContextLimit how long a conversation with one
	// can be.
	Models(ctx context.Context, sessionID string) ([]harness.Model, error)
	AgentModels(ctx context.Context, agent string) ([]harness.Model, error)
	ContextLimit(ctx context.Context, sessionID, modelID string, window harness.Window) (harness.ContextLimit, error)
	// ChooseModel changes the model of this session alone.
	ChooseModel(ctx context.Context, sessionID, modelID, effort string) (supervisor.ModelResult, error)
	// RestartWithModel starts the agent again in its conversation, for a model that its menu is without.
	RestartWithModel(ctx context.Context, sessionID, modelID, effort string) (supervisor.ModelResult, error)
	// Modes are the permission modes that the session can change to.
	Modes(ctx context.Context, sessionID string) (supervisor.SessionModes, error)
	// ChooseMode changes the permission mode of this session until its agent is started again.
	ChooseMode(ctx context.Context, sessionID string, mode store.PermissionMode, sure bool) (supervisor.ModeResult, error)
}

// maxChatPhotos bounds the photos of one message: each is pasted by itself, while the session
// can be neither ended nor resumed.
const maxChatPhotos = 6

var chatMessageID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// chatSend answers POST /sessions/{id}/chat/messages. The answer says what became of the
// message: a refusal is one too, and no error.
func (s *Server) chatSend(w http.ResponseWriter, r *http.Request) {
	var in ChatInput
	m, ok := s.readMessage(w, r, &in, &in)
	if !ok {
		return
	}
	m.Start, m.Sure, m.Shell = in.Start, in.Sure, in.Shell
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	sent, err := s.cfg.Supervisor.SendFromChat(ctx, r.PathValue("id"), in.ID, m)
	if err != nil {
		writeWriterError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sentBody(sent))
}

// ChatEditInput is an earlier message in other words.
type ChatEditInput struct {
	ChatInput
	// Conversation and Entry name the earlier one, as GET /sessions/{id}/chat does.
	Conversation string `json:"conversation"`
	Entry        string `json:"entry"`
}

// chatEdit answers POST /sessions/{id}/chat/edits. Its result is kept until the page has it:
// a page that lost the answer must not go back twice.
func (s *Server) chatEdit(w http.ResponseWriter, r *http.Request) {
	var in ChatEditInput
	m, ok := s.readMessage(w, r, &in, &in.ChatInput)
	if !ok {
		return
	}
	if in.Start != "" || in.Shell {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "a message cannot become the start of a plan, or a shell line"})
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.answerOnce(w, r, in.ID, func(kept bool) (map[string]any, error) {
		if !kept {
			return map[string]any{"outcome": store.MessageRefused, "reason": store.RefusedUnkept}, nil
		}
		edited, err := s.cfg.Supervisor.EditFromChat(ctx, r.PathValue("id"), in.ID, supervisor.MessageRef{Conversation: in.Conversation, Entry: in.Entry}, m)
		if err != nil && !edited.WentBack {
			return nil, err
		}
		if err != nil {
			log.Printf("chat: edit: %v", err)
			edited.Outcome = store.MessageUnconfirmed
		}
		body := sentBody(edited.Sent)
		if edited.WentBack {
			body["went_back"] = true
		}
		return body, nil
	})
}

// readMessage reads a request that has a message in it.
func (s *Server) readMessage(w http.ResponseWriter, r *http.Request, request any, in *ChatInput) (m supervisor.UserMessage, ok bool) {
	if !readBody(w, r, request) {
		return m, false
	}
	text := strings.TrimSpace(harness.PlainText(in.Text))
	m.Text = harness.AsCleaned(in.Text, text)
	if problem := chatProblem(*in, text); problem != "" {
		writeJSON(w, http.StatusBadRequest, apiError{Error: problem})
		return m, false
	}
	for _, name := range in.Photos {
		path, err := s.photoPath(name)
		if errors.Is(err, photos.ErrNoPhoto) {
			writeJSON(w, http.StatusGone, map[string]any{"error": "A photo is no longer stored. Remove it and add it again.", "photo": name})
			return m, false
		}
		if err != nil {
			log.Printf("chat: photo of a message: %v", err)
			writeJSON(w, http.StatusInternalServerError, apiError{Error: "A photo could not be read."})
			return m, false
		}
		m.Photos = append(m.Photos, path)
	}
	return m, true
}

func chatProblem(in ChatInput, text string) string {
	switch {
	case !chatMessageID.MatchString(in.ID):
		return "the message needs an id of its own"
	case in.Shell && (in.Start != "" || len(in.Photos) > 0):
		return "a shell line takes no photos"
	case in.Shell && (!strings.HasPrefix(in.Text, "!") || strings.TrimSpace(text[1:]) == ""):
		return "a shell line is a ! and a command"
	case in.Start != "" && (text != "" || len(in.Photos) > 0):
		return "to begin with a plan takes no message"
	case in.Start != "":
		return ""
	case text == "" && len(in.Photos) == 0:
		return "the message is empty"
	case len(in.Photos) > maxChatPhotos:
		return "a message can have 6 photos at most"
	}
	return textProblem(text)
}

// maxMessageBytes bounds a message: more is a file's work.
const maxMessageBytes = 32 << 10

// textProblem says why a text cannot be typed into a session, "" when it can. The text is
// cleaned with harness.PlainText first.
func textProblem(text string) string {
	if len(text) > maxMessageBytes {
		return "the message is longer than 32 KiB; send the path of a file instead"
	}
	return ""
}

func sentBody(sent supervisor.Sent) map[string]any {
	body := map[string]any{"id": sent.ID, "outcome": sent.Outcome}
	if sent.Reason != "" {
		body["reason"] = sent.Reason
	}
	if sent.OpenedMenu {
		body["opened_menu"] = true
	}
	if sent.Queued {
		body["queued"] = true
	}
	return body
}

// chatSent answers GET /sessions/{id}/chat/messages/{message}, for a page that lost the
// answer to a send.
func (s *Server) chatSent(w http.ResponseWriter, r *http.Request) {
	m, err := s.cfg.Supervisor.SentFromChat(r.PathValue("id"), r.PathValue("message"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, sentBody(supervisor.Sent{SessionMessage: m}))
}

// chatCancel answers DELETE /sessions/{id}/chat/messages/{message}, for a shell line that waits.
func (s *Server) chatCancel(w http.ResponseWriter, r *http.Request) {
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	cancelled, err := s.cfg.Supervisor.CancelLine(r.PathValue("id"), r.PathValue("message"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"cancelled": cancelled})
}

// ChatAnswerInput is a person's answer to a question of the agent.
type ChatAnswerInput struct {
	// ID is made by the page, as that of a message.
	ID string `json:"id"`
	// Conversation and Entry name the question, as GET /sessions/{id}/chat does.
	Conversation string                      `json:"conversation"`
	Entry        string                      `json:"entry"`
	Answers      []supervisor.QuestionAnswer `json:"answers"`
	// Decline closes the question without an answer.
	Decline bool `json:"decline"`
}

// chatAnswer answers POST /sessions/{id}/chat/answers.
func (s *Server) chatAnswer(w http.ResponseWriter, r *http.Request) {
	var in ChatAnswerInput
	if !readBody(w, r, &in) {
		return
	}
	if !chatMessageID.MatchString(in.ID) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "the answer needs an id of its own"})
		return
	}
	for i, a := range in.Answers {
		in.Answers[i].Own = harness.PlainText(a.Own)
		if problem := textProblem(in.Answers[i].Own); problem != "" {
			writeJSON(w, http.StatusBadRequest, apiError{Error: problem})
			return
		}
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	ref := supervisor.QuestionRef{Conversation: in.Conversation, Entry: in.Entry}
	var m store.SessionMessage
	var err error
	if in.Decline {
		m, err = s.cfg.Supervisor.DeclineFromChat(ctx, r.PathValue("id"), ref)
	} else {
		m, err = s.cfg.Supervisor.AnswerFromChat(ctx, r.PathValue("id"), in.ID, ref, in.Answers)
	}
	if errors.Is(err, supervisor.ErrMarkedAnswer) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "Your own answer cannot end in ✔. Nothing was sent."})
		return
	}
	if errors.Is(err, supervisor.ErrBadAnswer) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "The answers do not fit the question."})
		return
	}
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sentBody(supervisor.Sent{SessionMessage: m}))
}

// chatScreen answers GET /sessions/{id}/chat/screen: what holds the agent in place of its
// message box, if anything does. The page asks while Chat is in sight.
func (s *Server) chatScreen(w http.ResponseWriter, r *http.Request) {
	screen, err := s.cfg.Supervisor.AgentScreen(r.Context(), r.PathValue("id"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response := map[string]any{"hold": screen.Hold, "text": screen.Text, "reading": screen.Reading, "answered": screen.Answered, "now": screen.Now, "began": screen.Began, "fresh": screen.Fresh, "said": screen.Said, "servers": screen.Servers, "waits": screen.Waits, "works": screen.Works, "idle": screen.Idle, "start": screen.Start, "cut": screen.Cut, "unread": screen.Unread, "line": screen.Line}
	if screen.StartupOptions != nil {
		response["startup_options"] = screen.StartupOptions
	}
	writeJSON(w, http.StatusOK, response)
}

// chatReady answers GET /sessions/{id}/chat/ready: whether the agent has started, so that it
// can take a first message.
func (s *Server) chatReady(w http.ResponseWriter, r *http.Request) {
	ready, err := s.cfg.Supervisor.AgentReady(r.Context(), r.PathValue("id"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]bool{"ready": ready})
}

// maxAddress is more than any sign-in makes.
const maxAddress = 4096

// ChatKeyInput is a key for the agent's dialog, a line of it to choose, or the address that the
// sign-in to a server ended at, and what the person saw of that dialog.
type ChatKeyInput struct {
	Key  string `json:"key"`
	Line string `json:"line"`
	// Address has the code of the sign-in, so no answer or log repeats it.
	Address string `json:"address"`
	Seen    string `json:"seen"`
	// Reading names the look at the screen that this was.
	Reading string `json:"reading"`
}

// chatKey answers POST /sessions/{id}/chat/keys.
func (s *Server) chatKey(w http.ResponseWriter, r *http.Request) {
	var in ChatKeyInput
	if !readBody(w, r, &in) {
		return
	}
	given := 0
	for _, what := range []string{in.Key, in.Line, in.Address} {
		if what != "" {
			given++
		}
	}
	if len(in.Address) > maxAddress {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "the address is too long"})
		return
	}
	if given != 1 || in.Key != "" && !slices.Contains(supervisor.DialogKeys, in.Key) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "there is no such key"})
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	act, what := s.cfg.Supervisor.PressDialogKey, in.Key
	if in.Line != "" {
		act, what = s.cfg.Supervisor.ChooseDialogLine, in.Line
	}
	if in.Address != "" {
		act, what = s.cfg.Supervisor.EnterSignInAddress, in.Address
	}
	refusal, err := act(ctx, r.PathValue("id"), what, supervisor.Seen{Text: in.Seen, Reading: in.Reading})
	if err != nil {
		writeWriterError(w, err)
		return
	}
	body := map[string]any{"pressed": refusal == ""}
	if refusal != "" {
		body["reason"] = refusal
	}
	writeJSON(w, http.StatusOK, body)
}

// chatPlan answers GET /sessions/{id}/chat/plan. Without an id the plan can only be read.
func (s *Server) chatPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := s.cfg.Supervisor.PlanToApprove(r.Context(), r.PathValue("id"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, plan)
}

// chatPlanAnswer answers POST /sessions/{id}/chat/plan.
func (s *Server) chatPlanAnswer(w http.ResponseWriter, r *http.Request) {
	var in supervisor.PlanAnswer
	if !readBody(w, r, &in) {
		return
	}
	in.Own = harness.PlainText(in.Own)
	problem := textProblem(in.Own)
	if in.Plan == "" || in.Number < 0 || in.Number > 9 {
		problem = "the answer names no plan or no choice"
	}
	if problem != "" {
		writeJSON(w, http.StatusBadRequest, apiError{Error: problem})
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	m, err := s.cfg.Supervisor.AnswerPlan(ctx, r.PathValue("id"), in)
	if errors.Is(err, supervisor.ErrBadAnswer) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "The answer does not fit the plan. Nothing was sent."})
		return
	}
	if err != nil {
		writeWriterError(w, err)
		return
	}
	body := map[string]any{"outcome": m.Outcome}
	if m.Reason != "" {
		body["reason"] = m.Reason
	}
	writeJSON(w, http.StatusOK, body)
}

// chatCommands answers GET /sessions/{id}/chat/commands.
func (s *Server) chatCommands(w http.ResponseWriter, r *http.Request) {
	offer, err := s.cfg.Supervisor.Commands(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, supervisor.ErrStarting) || errors.Is(err, supervisor.ErrStartQuestion) {
			writeError(w, r, err)
			return
		}
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"commands": append([]harness.Command{}, offer.Commands...), "loading": offer.Loading})
}

// chatUpload answers POST /sessions/{id}/chat/photos, whose body is one picture. Nothing
// is typed: the message names it later.
func (s *Server) chatUpload(w http.ResponseWriter, r *http.Request) {
	if path, ok := s.savePhoto(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]string{"name": filepath.Base(path)})
	}
}

// chatUploaded answers GET /sessions/{id}/chat/photos/{photo}, for the preview of a draft
// after the page was loaded again.
func (s *Server) chatUploaded(w http.ResponseWriter, r *http.Request) {
	path, err := s.photoPath(r.PathValue("photo"))
	if err != nil {
		writeWriterError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, path)
}

func writeWriterError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, photos.ErrNoPhoto) {
		writeJSON(w, http.StatusNotFound, apiError{Error: "There is no such thing."})
		return
	}
	log.Printf("chat: %v", err)
	writeJSON(w, http.StatusInternalServerError, apiError{Error: "The daemon could not do that."})
}
