package api

import (
	"cmp"
	"net/http"
	"os"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

const (
	conversationsShown = 30
	maxConversations   = 100
	maxQuery           = 200
)

// Conversation is one that an agent keeps on this machine, whoever started it.
type Conversation struct {
	// ID is the agent's own.
	ID string `json:"id"`
	// Title is the name the agent gave it, and First and Last are messages to the agent.
	Title string `json:"title,omitempty"`
	First string `json:"first,omitempty"`
	Last  string `json:"last,omitempty"`
	Cwd   string `json:"cwd"`
	// FolderGone says that it cannot be resumed, since its folder is not there any more.
	FolderGone bool      `json:"folder_gone,omitempty"`
	Branch     string    `json:"branch,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
	// Session is the app's own session that has it, or had it last.
	Session *ConversationSession `json:"session,omitempty"`
	// OpenElsewhere says that a process that is none of the app's live sessions has it open.
	OpenElsewhere bool `json:"open_elsewhere,omitempty"`
}

// ConversationSession is the session of a conversation.
type ConversationSession struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Live bool   `json:"live"`
	// KeepsMode is the permission mode that it is resumed with, whatever others are asked for. It is
	// absent when resuming makes a new session.
	KeepsMode store.PermissionMode `json:"keeps_mode,omitempty"`
}

// conversations searches those of one agent. The texts in the answer are the user's own, so nothing
// keeps it.
func (s *Server) conversations(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit := conversationsShown
	if query.Has("limit") {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil || n < 1 {
			writeError(w, r, invalidRequest("limit must be a positive number"))
			return
		}
		limit = min(n, maxConversations)
	}
	if utf8.RuneCountInString(query.Get("q")) > maxQuery {
		writeError(w, r, invalidRequest("q is too long"))
		return
	}
	agent, ok := s.cfg.Config.Agent(cmp.Or(query.Get("agent"), s.usualAgent("")))
	if !ok {
		writeError(w, r, invalidRequest("there is no such agent"))
		return
	}
	found, err := s.cfg.Supervisor.FindConversations(r.Context(), supervisor.AgentSpec{Name: agent.Name, Harness: agent.Harness}, query.Get("q"), limit)
	if err != nil {
		if r.Context().Err() == nil { // else the caller has left
			writeError(w, r, err)
		}
		return
	}
	items := make([]Conversation, 0, len(found.Items))
	for _, c := range found.Items {
		items = append(items, toConversation(c))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"agent": agent.Name, "items": items, "more": found.More, "unread": found.Unread})
}

func toConversation(c supervisor.PastConversation) Conversation {
	info, err := os.Stat(c.Cwd)
	out := Conversation{
		ID: c.ID, Title: c.Title, First: c.First, Last: c.Last, Cwd: c.Cwd, Branch: c.Branch, UpdatedAt: c.UpdatedAt.UTC(),
		FolderGone: err != nil || !info.IsDir(), OpenElsewhere: c.OpenIn != 0 && !c.Live,
	}
	if c.Session != nil {
		out.Session = &ConversationSession{ID: c.Session.ID, Name: overview.Name(*c.Session), Live: c.Live}
		if c.Keeps {
			out.Session.KeepsMode = c.Session.PermissionMode
		}
	}
	return out
}

// resumeConversation goes on with a conversation. Its folder is the one the agent noted, never the
// caller's.
func (s *Server) resumeConversation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Agent          string               `json:"agent"`
		Model          string               `json:"model"`
		Effort         string               `json:"effort"`
		PermissionMode store.PermissionMode `json:"permission_mode"`
		Label          string               `json:"label"`
		ByUser         bool                 `json:"by_user"`
	}
	if !readBody(w, r, &body) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	req := supervisor.LaunchRequest{Effort: body.Effort, PermissionMode: body.PermissionMode, Label: body.Label, ByUser: body.ByUser}
	var err error
	if req.Agent, req.Model, err = s.agentToRun(ctx, cmp.Or(body.Agent, s.usualAgent("")), body.Model); err != nil {
		writeError(w, r, err)
		return
	}
	// Without a choice the model can be the conversation's own.
	if err := s.checkEffort(ctx, req.Agent.Name, body.Model, req.Effort); err != nil {
		writeError(w, r, err)
		return
	}
	req.KeptModel = body.Model
	result, err := s.cfg.Supervisor.ResumeConversation(ctx, r.PathValue("id"), req, s.cfg.Config.Permissions)
	if err != nil {
		writeSessionError(w, r, result.Session, err)
		return
	}
	if result.Session, err = s.keepResumed(result.Session); err != nil {
		writeError(w, r, err)
		return
	}
	s.answerSession(w, r, http.StatusOK, result.Session, map[string]any{"already_running": result.AlreadyRunning})
}
