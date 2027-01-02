package api

import (
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// chatFileAge is how long a page that follows a conversation may take the answer from before.
// Finding it asks tmux and looks at processes, which is too much for every second.
const chatFileAge = 4 * time.Second

// chatFiles remembers which conversation a session was in lately.
type chatFiles struct {
	mu    sync.Mutex
	files map[string]foundChat
}

type foundChat struct {
	file chat.File
	at   time.Time
}

func (c *chatFiles) recent(id string, now time.Time) (chat.File, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	found, ok := c.files[id]
	return found.file, ok && now.Sub(found.at) < chatFileAge
}

func (c *chatFiles) keep(id string, file chat.File, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	files := map[string]foundChat{id: {file, now}}
	for other, found := range c.files {
		if other != id && now.Sub(found.at) < chatFileAge {
			files[other] = found
		}
	}
	c.files = files
}

// chatTable is the routes of Chat. What they answer is as private as the terminal, so it is
// never stored by a browser and never logged.
func (s *Server) chatTable() map[string]http.HandlerFunc {
	table := s.chatRoutes()
	for route, handler := range table {
		table[route] = s.notForShells(handler)
	}
	return table
}

// notForShells refuses a session that has no agent. What is typed there would be run.
func (s *Server) notForShells(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		row, err := s.cfg.Store.GetSession(r.PathValue("id"))
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeError(w, r, err)
			return
		}
		if row.Harness.IsShell() {
			writeJSON(w, http.StatusConflict, apiError{Error: "This session is a shell and has no Chat.", Reason: "shell"})
			return
		}
		next(w, r) // which answers for a session that does not exist
	}
}

func (s *Server) chatRoutes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/sessions/{id}/chat":                       s.chat,
		"POST /api/sessions/{id}/chat/draft":                s.chatDraft,
		"POST /api/sessions/{id}/chat/reported":             s.chatReported,
		"GET /api/sessions/{id}/chat/entry":                 s.chatEntry,
		"GET /api/sessions/{id}/chat/photo":                 s.chatPhoto,
		"POST /api/sessions/{id}/chat/messages":             s.chatSend,
		"POST /api/sessions/{id}/chat/edits":                s.chatEdit,
		"GET /api/sessions/{id}/chat/messages/{message}":    s.chatSent,
		"DELETE /api/sessions/{id}/chat/messages/{message}": s.chatCancel,
		"POST /api/sessions/{id}/chat/answers":              s.chatAnswer,
		"GET /api/sessions/{id}/chat/screen":                s.chatScreen,
		"GET /api/sessions/{id}/chat/ready":                 s.chatReady,
		"POST /api/sessions/{id}/chat/keys":                 s.chatKey,
		"POST /api/sessions/{id}/chat/stop":                 s.chatStop,
		"POST /api/sessions/{id}/chat/queue":                s.chatQueue,
		"GET /api/sessions/{id}/chat/results/{request}":     s.chatResult,
		"DELETE /api/sessions/{id}/chat/results/{request}":  s.chatResultSeen,
		"GET /api/sessions/{id}/chat/commands":              s.chatCommands,
		"GET /api/sessions/{id}/chat/models":                s.chatModels,
		"GET /api/sessions/{id}/chat/context-limit":         s.chatContextLimit,
		"POST /api/sessions/{id}/chat/model":                s.chatModel,
		"GET /api/sessions/{id}/chat/modes":                 s.chatModes,
		"POST /api/sessions/{id}/chat/mode":                 s.chatMode,
		"GET /api/sessions/{id}/chat/agents":                s.chatSubagents,
		"GET /api/sessions/{id}/chat/running":               s.chatRunning,
		"GET /api/sessions/{id}/chat/beside":                s.chatBeside,
		"GET /api/sessions/{id}/chat/plan":                  s.chatPlan,
		"POST /api/sessions/{id}/chat/plan":                 s.chatPlanAnswer,
		"POST /api/sessions/{id}/chat/photos":               s.chatUpload,
		"GET /api/sessions/{id}/chat/photos/{photo}":        s.chatUploaded,
	}
}

// chatFile is the conversation of the session in the request, or with ?agent= that of one of its
// subagents.
func (s *Server) chatFile(r *http.Request, fresh bool) (chat.File, error) {
	file, err := s.mainChatFile(r, fresh)
	if agent := r.URL.Query().Get("agent"); err == nil && agent != "" {
		return chat.SubagentFile(file, agent)
	}
	return file, err
}

func (s *Server) mainChatFile(r *http.Request, fresh bool) (chat.File, error) {
	id, now := r.PathValue("id"), s.now()
	if !fresh {
		if file, ok := s.chats.recent(id, now); ok {
			return file, nil
		}
	}
	file, err := s.cfg.Supervisor.Conversation(r.Context(), id)
	if err == nil {
		s.chats.keep(id, file, now)
	}
	return file, err
}

// chat answers GET /sessions/{id}/chat with one page of the conversation: its end, what
// is ?before= the older cursor of a page, or what came ?after= the newer one.
// With ?queue= it also holds the messages that the agent has yet to read.
func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	before, after := query.Get("before"), query.Get("after")
	file, err := s.chatFile(r, before == "" && after == "")
	if err != nil {
		writeChatError(w, err)
		return
	}
	var queued *[]harness.Queued
	isMain := query.Get("agent") == ""
	if isMain && query.Has("queue") {
		// First, so that a message the agent reads now is in the page at least.
		if waiting, known := s.cfg.Supervisor.Queued(r.Context(), r.PathValue("id"), file); known {
			queued = &waiting
		}
	}
	// Looked at first: what it has by then and is complete, the file has too.
	if before == "" {
		if err := s.drafts.Follow(r.PathValue("id"), file, s.now()); err != nil {
			log.Printf("chat: session %s shows complete messages only: %v", r.PathValue("id"), err)
		}
	}
	draft := s.drafts.Of(r.PathValue("id"), file.ID, s.now())
	var page chat.Page
	switch {
	case before != "":
		page, err = chat.Before(file, before)
	case after != "":
		page, err = chat.After(file, after)
	default:
		page, err = chat.Latest(file)
	}
	if err != nil {
		writeChatError(w, err)
		return
	}
	if after == "" {
		if page.Prompt, err = chat.PromptBefore(file, page.Older); err != nil {
			log.Printf("chat: session %s has no earlier message to show: %v", r.PathValue("id"), err)
		}
	}
	page.Queued = queued
	if before == "" && !page.More {
		page.Draft = draft
	}
	if isMain && before == "" {
		page.Reported = s.cfg.Supervisor.SetupReported(r.PathValue("id"), file)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, page)
}

// maxBatch bounds what an agent can report at once, with all that comes around its text.
const maxBatch = 1 << 20

// chatDraft takes from an agent's hook what it writes now: POST /sessions/{id}/chat/draft.
// The hook has no token but the secret of its session, and is taken from this computer only, never
// from a web page. It is kept in memory, and answered with nothing: what a hook answers can change the agent's screen.
// The page shows it only until the conversation has the message.
func (s *Server) chatDraft(w http.ResponseWriter, r *http.Request) {
	if !isOwnDraft(s.cfg.DraftKey, r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	format, ok := s.cfg.Supervisor.Reports(r.PathValue("id"))
	if !ok {
		http.Error(w, "No such session runs.", http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBatch))
	if err != nil {
		http.Error(w, "The text could not be read.", http.StatusBadRequest)
		return
	}
	batch, err := chat.ReadBatch(format, body)
	if err != nil {
		http.Error(w, "This is no piece of a message.", http.StatusBadRequest)
		return
	}
	batch.Session = r.PathValue("id")
	s.drafts.Add(batch, s.now())
	w.WriteHeader(http.StatusNoContent)
}

// chatEntry answers GET /sessions/{id}/chat/entry?conversation=&entry= with the whole of
// an entry that a page has only in part.
func (s *Server) chatEntry(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	file, err := s.chatFile(r, false)
	if err != nil {
		writeChatError(w, err)
		return
	}
	entry, err := chat.ReadEntry(file, query.Get("conversation"), query.Get("entry"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, entry)
}

// chatPhoto answers GET /sessions/{id}/chat/photo?conversation=&entry=&n= with one photo.
func (s *Server) chatPhoto(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	n, err := strconv.Atoi(query.Get("n"))
	if err != nil {
		writeChatError(w, chat.ErrNoEntry)
		return
	}
	file, err := s.chatFile(r, false)
	if err != nil {
		writeChatError(w, err)
		return
	}
	mediaType, data, err := chat.ReadPhoto(file, query.Get("conversation"), query.Get("entry"), n)
	if err != nil {
		writeChatError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err := w.Write(data); err != nil {
		log.Printf("chat: photo not sent: %v", err)
	}
}

// writeChatError says why there is nothing to read. The log gets the reason of a failure, which
// never holds anything of the conversation.
func writeChatError(w http.ResponseWriter, err error) {
	var none chat.NoConversation
	switch {
	case errors.As(err, &none):
		writeJSON(w, http.StatusConflict, apiError{Error: none.Error(), Reason: "no_conversation"})
	case errors.Is(err, chat.ErrStartAgain), errors.Is(err, fs.ErrNotExist):
		writeJSON(w, http.StatusConflict, apiError{Error: "The conversation changed.", Reason: "start_again"})
	case errors.Is(err, chat.ErrNoEntry), errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, apiError{Error: "There is no such thing in this conversation."})
	default:
		log.Printf("chat: %v", err)
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "The conversation could not be read."})
	}
}

// chatSubagents answers GET /sessions/{id}/chat/agents with the subagents that run and those
// that ended since the user's last message.
func (s *Server) chatSubagents(w http.ResponseWriter, r *http.Request) {
	file, err := s.mainChatFile(r, false)
	if err != nil {
		writeChatError(w, err)
		return
	}
	agents, err := s.cfg.Supervisor.Subagents(r.Context(), r.PathValue("id"), file)
	if err != nil {
		writeChatError(w, err)
		return
	}
	if agents == nil {
		agents = []chat.Subagent{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": agents})
}

// chatRunning answers GET /sessions/{id}/chat/running with the commands that the agent has left
// running, and with ?output=1 also the last part of what each wrote.
func (s *Server) chatRunning(w http.ResponseWriter, r *http.Request) {
	file, err := s.mainChatFile(r, false)
	if err != nil {
		writeChatError(w, err)
		return
	}
	commands, err := s.cfg.Supervisor.Running(r.Context(), r.PathValue("id"), file, r.URL.Query().Get("output") == "1")
	if err != nil {
		writeChatError(w, err)
		return
	}
	if commands == nil {
		commands = []chat.RunningCommand{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": commands})
}

// chatBeside answers GET /sessions/{id}/chat/beside with the text file that the agent has put
// beside the conversation, empty when there is none. Without the text when that is the version
// which the page ?has=.
func (s *Server) chatBeside(w http.ResponseWriter, r *http.Request) {
	file, err := s.mainChatFile(r, false)
	if err != nil {
		writeChatError(w, err)
		return
	}
	beside, err := s.cfg.Supervisor.Beside(file)
	if err != nil {
		writeChatError(w, err)
		return
	}
	if beside.Version == r.URL.Query().Get("has") {
		beside.Text = ""
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, beside)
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
	response := map[string]any{"hold": screen.Hold, "text": screen.Text, "reading": screen.Reading, "answered": screen.Answered, "now": screen.Now, "began": screen.Began, "fresh": screen.Fresh, "said": screen.Said, "servers": screen.Servers, "waits": screen.Waits, "works": screen.Works, "idle": screen.Idle, "start": screen.Start, "cut": screen.Cut, "unread": screen.Unread, "line": screen.Line, "time_left": screen.TimeLeft}
	if screen.ModelQuestion != nil {
		response["model_question"] = screen.ModelQuestion
	}
	if screen.StartupOptions != nil {
		response["startup_options"] = screen.StartupOptions
	}
	writeJSON(w, http.StatusOK, response)
}
