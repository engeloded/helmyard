package api

import (
	"log"
	"time"

	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

// Session is a session as the API gives it. The command line of its agent is left out: it
// holds the prompt.
type Session struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	// Agent is "shell" for a session without one, and so is Harness, which tells it for sure.
	Agent   string        `json:"agent"`
	Harness store.Harness `json:"harness"`
	Model   string        `json:"model"`
	// Effort is the reasoning effort that it was started with, absent for the agent's own.
	Effort         string               `json:"effort,omitempty"`
	PermissionMode store.PermissionMode `json:"permission_mode"`
	Cwd            string               `json:"cwd"`
	TmuxSession    string               `json:"tmux_session"`
	AttachCommand  string               `json:"attach_command"`
	// SessionID is the agent's own conversation.
	SessionID   string      `json:"session_id"`
	State       store.State `json:"state"`
	AgentExited bool        `json:"agent_exited"`
	// ExitCode is the status that agent ended with, absent where it is not known.
	ExitCode  *int `json:"exit_code,omitempty"`
	Resumable bool `json:"resumable"`
	// RestartRunID is the running agent's run, when its conversation can be restarted.
	RestartRunID string         `json:"restart_run_id,omitempty"`
	TicketKey    string         `json:"ticket_key,omitempty"`
	GroupName    string         `json:"group_name,omitempty"`
	GroupKey     string         `json:"group_key"`
	ParentID     string         `json:"parent_id,omitempty"`
	Action       string         `json:"action,omitempty"`
	Recovery     store.Recovery `json:"recovery,omitempty"`
	// Temporary says that it is stopped by itself once its work is finished.
	Temporary bool      `json:"temporary,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Server) toSession(row store.Session, view *overview.View) Session {
	var exited bool
	var restartRunID string
	if row.State == store.StateRunning {
		var err error
		if restartRunID, exited, err = s.cfg.Supervisor.AgentRun(row.ID); err != nil {
			log.Printf("api: session %s: %v", row.ID, err)
		}
	}
	if row.Harness.IsShell() || row.ConversationID == "" || row.TmuxSession == "" {
		restartRunID = ""
	}
	var code *int
	if exited {
		runs, err := s.cfg.Store.LastRuns([]string{row.ID})
		if err != nil {
			log.Printf("api: session %s: %v", row.ID, err)
		} else if end := runs[row.ID].End; end != nil {
			code = end.ExitCode
		}
	}
	return Session{
		ID: row.ID, Name: overview.Name(row), Label: row.Label, Agent: row.Agent, Harness: row.Harness, Model: row.Model, Effort: row.Effort,
		PermissionMode: row.PermissionMode, Cwd: row.Cwd, TmuxSession: row.TmuxSession,
		AttachCommand: s.cfg.Supervisor.AttachCommand(row), SessionID: row.ConversationID, State: row.State,
		AgentExited: exited, ExitCode: code, Resumable: (row.ConversationID != "" || row.Harness.IsShell()) && (row.State == store.StateDead || exited),
		RestartRunID: restartRunID,
		TicketKey:    view.Ticket(row), GroupName: overview.ChosenName(row.GroupName), GroupKey: view.GroupOf(row.ID).Key,
		ParentID: row.ParentSessionID, Action: row.Action, Recovery: row.Recovery,
		Temporary: row.Temporary,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// session arranges one row among all others.
func (s *Server) session(row store.Session) (Session, error) {
	_, view, err := s.view()
	if err != nil {
		return Session{}, err
	}
	return s.toSession(row, view), nil
}
