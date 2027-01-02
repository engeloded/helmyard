// Package supervisor starts, resumes, stops and watches agent sessions. Each session is a
// row of the ledger and, while it lives, one tmux session.
//
// Two rules keep a conversation from being opened twice or lost. The ledger is written
// before anything is started, so a crash leaves a row that says what may be running. And
// every start is a run with an id of its own, which its pane and its processes carry, so
// what an old run left behind is never taken for the current one.
package supervisor

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/conversations"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

var (
	// ErrInvalid means the request asks for something that cannot be: a bad folder, label,
	// model or setting.
	ErrInvalid = errors.New("supervisor: invalid request")
	// ErrStopping means the session is being stopped.
	ErrStopping = errors.New("supervisor: the session is being stopped")
	// ErrStopped means the session was stopped on request.
	ErrStopped = errors.New("supervisor: the session was stopped")
	// ErrStarting means the session is being started.
	ErrStarting = errors.New("supervisor: the session is being started")
	// ErrStartQuestion means the agent waits at its start for an answer in its terminal.
	ErrStartQuestion = errors.New("supervisor: the agent asks something at its start")
	// ErrNotDead means the session has to be stopped first.
	ErrNotDead = errors.New("supervisor: the session has not ended")
	// ErrNoConversation means the agent never told which conversation it had.
	ErrNoConversation = errors.New("supervisor: the session has no known conversation to resume")
	// ErrConversationOpen refuses to run a conversation that a process has open already. Two
	// agents in one conversation would write over each other.
	ErrConversationOpen = errors.New("supervisor: the conversation is still open in another terminal: close it there first")
	// ErrForeignTerminal means a tmux session the app did not start has the session's name.
	ErrForeignTerminal = errors.New("supervisor: an unknown tmux session has this session's name")
	// ErrNoTerminal means there is no live terminal to show.
	ErrNoTerminal = errors.New("supervisor: the session has no live terminal")
	// ErrTooManyViewers means no more browsers can watch the session.
	ErrTooManyViewers = errors.New("supervisor: too many viewers of this session")
	ErrNoStream       = errors.New("supervisor: this tmux cannot stream a terminal")
)

// invalid marks an error as the request's own fault, so that a caller can tell it from a
// failure. The message stays that of the cause.
type invalid struct{ cause error }

func (e invalid) Error() string   { return e.cause.Error() }
func (e invalid) Unwrap() []error { return []error{ErrInvalid, e.cause} }

// ConfigDir is the folder that the session's agent keeps its own files in.
func (s *Supervisor) ConfigDir(row store.Session) string { return s.configDir(row) }

// TranscriptPath is the file of the session's conversation, "" while there is none. It looks
// in the folder the session's agent was started with.
func (s *Supervisor) TranscriptPath(row store.Session) (string, error) {
	return harness.Transcript(row.Harness, s.configDir(row), row.ConversationID)
}

// AgentSpec is one configured agent, resolved. The supervisor gives its name no meaning.
type AgentSpec struct {
	Name    string
	Harness store.Harness
	// Command is the program and its first arguments; the harness adds its own options after
	// them. Empty means the harness's program. It is never run through a shell. It can be a
	// wrapper that starts the agent as a child.
	Command []string
	// Env and Secrets are added to the agent's environment. Neither is stored, logged or put
	// in a command line.
	Env, Secrets map[string]string
	// Unset are variables of the login shell that this agent must not get.
	Unset []string
	// OtherProvider says that it is configured with another provider than its program's maker.
	OtherProvider bool
	// UpdateCheck leaves a Codex to check for new versions of itself at its start.
	UpdateCheck bool
}

// Resolver returns the agent of that name as it is configured now. Resume asks it, since
// secrets are not kept.
type Resolver func(ctx context.Context, agent string) (AgentSpec, error)

// Config is what a Supervisor needs.
type Config struct {
	Store *store.Store
	Tmux  *tmux.Server
	// DataDir is the app's private folder.
	DataDir string
	// Addr is where the daemon takes what an agent writes, on this computer; "" for nowhere.
	Addr string
	// DraftKey makes the secret that goes with it.
	DraftKey chat.DraftKey
	Resolve  Resolver
	// NormalScreen starts the agents on the normal screen, where the user chose no other.
	NormalScreen bool
	// Shell is what a session without an agent runs, as it is configured; by default the user's own.
	Shell func() AgentSpec
	// Executable is the program whose ExecCommand is envelope.Exec; by default this one.
	Executable string
	// Home holds the agents' usual folders; by default it is the user's home. An agent's Env,
	// Env below or the user's login shell can name another folder for its files.
	Home string
	// Env is added to every session, such as the address of the daemon. It holds no secrets.
	Env map[string]string
	// SessionPath is the PATH for agents; by default that of the user's login shell.
	SessionPath string
	// Login is the login shell whose environment this process has already, with none in it when that one hung.
	// nil means that nobody asked yet.
	Login *loginshell.Shell
	// HostStopping reports that the host is shutting down; by default systemd is asked,
	// and on macOS the daemon's own signal to end tells.
	HostStopping func(ctx context.Context) (bool, error)
	// Questions is asked before anything is typed; without it nothing is.
	Questions Questions
	// TasksProject names the board of SessionBay Tasks for a run whose folder does not say it, "" for
	// none; nil where there are no tickets. It is waited for only a short while.
	TasksProject func(ctx context.Context, row store.Session) string
}

// Supervisor acts on sessions. It is safe for concurrent use.
type Supervisor struct {
	cfg     Config
	login   atomic.Pointer[loginState]
	exits   string // the folder of the exit records
	launch  string // the folder of the launch envelopes
	runs    sessionLocks
	sending sessionLocks
	// noting is held while the settings in the ledger are read and written anew.
	noting sessionLocks
	// heard is when the plugin in the agent of a session last reported, by its ID.
	heard     sync.Map
	startedAt time.Time
	// answered keeps a second key from a dialog that has its answer.
	answered answeredDialogs
	steps    dialogSteps
	// ready holds the runs whose agent has been seen to have started.
	ready    sync.Map
	viewers  viewers
	screens  terminals
	streams  streamer
	input    input
	commands commandLists
	// builtins, models and limits are what the agents' programs told about themselves, and said what a
	// command wrote on a screen.
	builtins builtinCommands
	models   modelLists
	limits   contextLimits
	said     commandAnswers
	menus    openedMenus // that commands from Chat opened
	lines    heldLines   // that wait until the agent is free
	doubts   doubts      // messages that may still turn out to have arrived
	// inServers has a serversOpen for each session whose menu of MCP servers may be open.
	inServers sync.Map
	// markKey is for pageMark.
	markKey []byte
	// sideFiles, subagents and running follow the conversations.
	sideFiles chat.SideFiles
	subagents chat.Subagents
	running   chat.Running
	// leftPanes and leftPaths are what LeftRunning remembers.
	leftPanes, leftPaths sync.Map
	// boxSeen has, for each session, the PID of the pane in which its message box was, and choosing
	// the sessions whose model menu is open for a choice from Chat.
	boxSeen, choosing sync.Map
	// asked has, for each session, the choice that its agent asks about.
	asked sync.Map
	// resized is when each session was last given room.
	resized sync.Map
	// plansRead has, for each session, the borrowedPlan that was last read in borrowed room.
	plansRead sync.Map
	// kin knows the processes of the runs that their environment does not tell.
	kin      *procfs.Kin
	past     *conversations.Index
	names    sessionNames
	versions harness.Versions
	// liveLog is findLiveLog, but for a test.
	liveLog func(h store.Harness, dir string, panePID int, path string) (*chat.LiveLog, error)
}

// New returns a Supervisor. It starts and changes nothing.
func New(cfg Config) (*Supervisor, error) {
	if cfg.Store == nil || cfg.Tmux == nil || cfg.Resolve == nil || !filepath.IsAbs(cfg.DataDir) {
		return nil, errors.New("supervisor: incomplete configuration")
	}
	var err error
	if cfg.Executable == "" {
		if cfg.Executable, err = os.Executable(); err != nil {
			return nil, fmt.Errorf("supervisor: %w", err)
		}
	}
	if cfg.Home == "" {
		if cfg.Home, err = os.UserHomeDir(); err != nil {
			return nil, fmt.Errorf("supervisor: %w", err)
		}
	}
	if cfg.HostStopping == nil {
		cfg.HostStopping = hostStopping()
	}
	if cfg.Questions == nil {
		cfg.Questions = func(string, time.Time) (bool, error) {
			return false, errors.New("supervisor: nobody tells what the agents ask")
		}
	}
	if cfg.Shell == nil {
		cfg.Shell = func() AgentSpec {
			return AgentSpec{Name: string(store.HarnessShell), Harness: store.HarnessShell, Command: []string{loginshell.Find(os.Getenv("SHELL"))}}
		}
	}
	var login map[string]string
	var shell loginshell.Shell
	if cfg.Login != nil {
		login, shell = pinned(ownEnv()), *cfg.Login
	} else if login, shell, err = askLogin(context.Background()); err != nil {
		log.Printf("supervisor: the login shell did not answer, using the daemon's environment: %v", err)
	}
	s := &Supervisor{liveLog: findLiveLog, markKey: []byte(rand.Text()),
		cfg:       cfg,
		startedAt: time.Now(),
		exits:     filepath.Join(cfg.DataDir, "exits"),
		launch:    LaunchDir(cfg.Tmux.Dir()),
		kin:       procfs.NewKin(tmux.RunEnv, filepath.Join(cfg.DataDir, "processes.json")),
		screens:   tmuxTerminals{cfg.Tmux},
		streams:   tmuxStreams{cfg.Tmux},
		input:     cfg.Tmux,
		past:      conversations.New(),
		names:     sessionNames{wake: make(chan struct{}, 1), sent: map[string]string{}, retries: map[string]nameRetry{}},
	}
	s.login.Store(&loginState{login, shell})
	s.versions.Env = s.ProgramEnv
	if err := os.MkdirAll(s.exits, 0o700); err != nil {
		return nil, fmt.Errorf("supervisor: %w", err)
	}
	return s, nil
}

// LaunchDir is where launches wait for their pane. It is beside the socket and not with the
// data: on Linux that folder is in memory, so a secret in an unused launch never reaches the
// disk. macOS has no such folder. There a launch is on the disk until its pane takes it, which
// is a moment, and the daemon removes what a crash or a power loss left when it starts.
func LaunchDir(tmuxDir string) string { return filepath.Join(tmuxDir, "launch") }

// AttachCommand is a shell command that opens the session's terminal.
func (s *Supervisor) AttachCommand(row store.Session) string {
	return s.cfg.Tmux.AttachCommand(row.TmuxSession)
}

// FindProgram returns the absolute path of a program, looked up in the sessions' PATH and
// not in the daemon's.
func FindProgram(name, path string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		if !filepath.IsAbs(name) {
			return "", fmt.Errorf("supervisor: program %q needs an absolute path or a plain name", name)
		}
		if !isExecutable(name) {
			return "", fmt.Errorf("supervisor: %w", &exec.Error{Name: name, Err: exec.ErrNotFound})
		}
		return name, nil
	}
	dirs := filepath.SplitList(path)
	i := slices.IndexFunc(dirs, func(dir string) bool { return filepath.IsAbs(dir) && isExecutable(filepath.Join(dir, name)) })
	if name == "" || i < 0 {
		return "", fmt.Errorf("supervisor: %w", &exec.Error{Name: name, Err: exec.ErrNotFound})
	}
	return filepath.Join(dirs[i], name), nil
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}
