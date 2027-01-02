package doctor

import "github.com/engeloded/sessionbay/internal/store"

// Running is what a daemon says of itself in healthz.
type Running struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Diagnostics is what only the daemon can tell: it has another environment than a terminal.
type Diagnostics struct {
	// Env are the names, of those that Names looks for, that the daemon has.
	Env    []string     `json:"env"`
	Agents []AgentState `json:"agents"`
	// DefaultMissing names the default agent when it cannot be started.
	DefaultMissing string `json:"default_missing,omitempty"`
	// Versions are those of the agents' programs.
	Versions []AgentVersion `json:"versions,omitempty"`
	// WaitsFor is the address to listen at while the machine does not have it.
	WaitsFor string `json:"waits_for,omitempty"`
}

// AgentVersion is one program of Claude Code or Codex, and the newest version of it that
// SessionBay was tested with.
type AgentVersion struct {
	Harness store.Harness `json:"harness"`
	Program string        `json:"program"`
	Version string        `json:"version"`
	Tested  string        `json:"tested"`
	Newer   bool          `json:"newer"`
	// Agents are the configured ones that run it.
	Agents []string `json:"agents"`
}

// AgentState is one configured agent as the daemon sees it.
type AgentState struct {
	Name    string        `json:"name"`
	Harness store.Harness `json:"harness"`
	// ProgramError is why the program is not found, KeyError why its key cannot be read.
	ProgramError string `json:"program_error,omitempty"`
	KeyError     string `json:"key_error,omitempty"`
	// Pending means that the file has it and the daemon has not loaded it yet.
	Pending bool `json:"pending,omitempty"`
}

// JiraState is what the daemon learned from the Jira of one project.
type JiraState struct {
	Project  string   `json:"project"`
	Problem  string   `json:"problem,omitempty"`
	Types    []string `json:"types,omitempty"`
	Statuses []string `json:"statuses,omitempty"`
}

// Transcript says of a conversation's file only whether it is there and has an answer.
type Transcript struct {
	Found    bool `json:"found"`
	Answered bool `json:"answered"`
}

// ScreenText is the end of what an agent's terminal shows, without keys.
type ScreenText struct {
	Lines []string `json:"lines"`
}
