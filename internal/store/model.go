// Package store is the ledger of sessions: what was launched, which run is current, and
// who may start, stop or delete it at this moment.
package store

import (
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("store: not found")
	// ErrInUse means another process has the ledger open. Only one daemon may write it.
	ErrInUse = errors.New("store: the ledger is in use by another process")
	// ErrStateChanged means the session is no longer in the state the caller acted on.
	ErrStateChanged = errors.New("store: session state changed")
	// ErrLeaseLost means another operation took the session over from this one.
	ErrLeaseLost = errors.New("store: lifecycle lease lost")
	// ErrBusy means another start, stop or delete of the session is under way.
	ErrBusy = errors.New("store: another lifecycle operation is in flight")
	// ErrConversationClaimed means another session already holds the conversation.
	ErrConversationClaimed = errors.New("store: conversation belongs to another session")
	// ErrRunChanged means the session was started again since the caller looked.
	ErrRunChanged = errors.New("store: session has a newer run")
)

// Harness is the program family a session runs. It decides options and file formats.
type Harness string

const (
	HarnessClaude Harness = "claude"
	HarnessCodex  Harness = "codex"
	// HarnessShell is a session that is only a shell. It has no agent and no conversation.
	HarnessShell Harness = "shell"
)

// IsShell tells a plain shell from an agent.
func (h Harness) IsShell() bool { return h == HarnessShell }

// State is where a session is in its life: pending, running, stopping, dead. A dead
// session can become pending again through a resume.
type State string

const (
	StatePending  State = "pending"
	StateRunning  State = "running"
	StateStopping State = "stopping"
	StateDead     State = "dead"
)

// PermissionMode is how much the agent may do without asking. A shell has none.
type PermissionMode string

const (
	PermissionAsk         PermissionMode = "ask"
	PermissionAcceptEdits PermissionMode = "accept_edits"
	// PermissionPlan reads and plans, and changes nothing. Codex has it only as PermissionAsk.
	PermissionPlan PermissionMode = "plan"
	// PermissionAuto has actions reviewed by the agent's own provider instead of the user.
	PermissionAuto PermissionMode = "auto"
	PermissionYolo PermissionMode = "yolo"
)

// Recovery is what happens to a session after a reboot. Empty means the configured default.
type Recovery string

const (
	RecoveryResume   Recovery = "resume"
	RecoveryContinue Recovery = "continue"
	RecoveryAsk      Recovery = "ask"
	RecoveryOff      Recovery = "off"
)

// Valid reports whether r is unset or one of the known settings.
func (r Recovery) Valid() bool {
	switch r {
	case "", RecoveryResume, RecoveryContinue, RecoveryAsk, RecoveryOff:
		return true
	}
	return false
}

// Session is one row of the ledger. Empty optional fields are stored as NULL.
type Session struct {
	ID string
	// Agent is the configured name; the core gives it no meaning.
	Agent   string
	Harness Harness
	Model   string
	// Effort is the reasoning effort that it was given, "" for the agent's own.
	Effort         string
	PermissionMode PermissionMode
	Cwd            string
	// ConfigDir is the folder the agent keeps its files in, when that is not its usual one. A
	// conversation stays where it began, so it is kept with the session.
	ConfigDir   string
	TmuxSession string
	// ConversationID is the agent's own session id. Codex reports it only after it started.
	ConversationID string
	State          State
	Label          string
	// OwnSubagents says that a Codex has its subagents as the user configured them. Without it they are
	// switched off.
	OwnSubagents bool

	// TicketKey is the ticket it was started for or linked to, or NoTicket.
	TicketKey string
	// TicketProject is the project that TicketKey was looked up in, "" where nobody said one.
	TicketProject   string
	GroupName       string
	ParentSessionID string
	Action          string
	Recovery        Recovery
	// Temporary says that the daemon stops the session once its work is finished and it was idle for a
	// while. Its row stays, and it can be resumed.
	Temporary bool

	CreatedAt time.Time
	UpdatedAt time.Time
}

// LinkedElsewhere reports that the session was linked to a ticket of another project than that.
func (s Session) LinkedElsewhere(project string) bool {
	return s.TicketKey != "" && s.TicketProject != "" && s.TicketProject != project
}

// Settings is what of a session can change while it runs, and what its next run begins with. Model and
// Effort are "" for the agent's own.
type Settings struct {
	Model, Effort  string
	PermissionMode PermissionMode
}

// Settings are those that the ledger has.
func (s Session) Settings() Settings {
	return Settings{Model: s.Model, Effort: s.Effort, PermissionMode: s.PermissionMode}
}

// With is the session with other settings.
func (s Session) With(set Settings) Session {
	s.Model, s.Effort, s.PermissionMode = set.Model, set.Effort, set.PermissionMode
	return s
}

// RunKind tells a first launch from a resume.
type RunKind string

const (
	RunLaunch RunKind = "launch"
	RunResume RunKind = "resume"
)

// Run is one start of a session's agent. Its id is the producer identity: it is put on the
// pane and in the agent's environment, so an old pane is never taken for a new run.
type Run struct {
	ID             string
	SessionID      string
	Kind           RunKind
	Argv           []string
	ConversationID string
	StartedAt      time.Time
}

// EventKind names something that happened to a run.
type EventKind string

const (
	EventAgentExit    EventKind = "agent_exit"
	EventLaunchFailed EventKind = "launch_failed"
	EventKilled       EventKind = "killed"
	EventMissing      EventKind = "server_missing"
	// EventAgentAgain is that the user started an agent in the shell which the run's own one left, and
	// EventAgainEnded that the last such one ended. How it ended nobody knows.
	EventAgentAgain EventKind = "agent_again"
	EventAgainEnded EventKind = "again_ended"
	// EventSettings is that the ledger was last told what the run has now. See NoteSettings.
	EventSettings EventKind = "settings"
	// EventModel is that the user last chose a model for the run. See NoteSettings.
	EventModel EventKind = "model"
)

// Event is a lifecycle event. ExitCode is nil when none was observed.
type Event struct {
	ID        string
	SessionID string
	RunID     string
	Kind      EventKind
	ExitCode  *int
	Signal    string
	CreatedAt time.Time
}

// EventID is the id of the one event of this kind that a run can have.
func EventID(sessionID string, kind EventKind, runID string) string {
	return sessionID + ":" + string(kind) + ":" + runID
}
