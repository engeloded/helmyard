package supervisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/envelope"
	"github.com/engeloded/helmyard/internal/guard"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/tmux"
)

const (
	namePrefix = "helmyard-"
	maxLabel   = 200
	maxModel   = 200
	// minSecret is the shortest secret looked for in a command line. A shorter one would
	// match by chance.
	minSecret = 8
	// captureTries and capturePause bound the wait for the id of a new Codex conversation.
	captureTries = 10
	capturePause = 200 * time.Millisecond
)

// LaunchRequest asks for a new session.
type LaunchRequest struct {
	Agent AgentSpec
	Model string
	// Effort is the reasoning effort, "" for the agent's own. A session that ResumeConversation goes on
	// with changes to it.
	Effort         string
	PermissionMode store.PermissionMode // ask when empty
	Cwd            string
	Prompt         string
	Label          string

	TicketKey       string
	GroupName       string
	ParentSessionID string
	Action          string
	Recovery        store.Recovery
	// Temporary asks that the session be stopped by itself once its work is finished.
	Temporary bool
	// ByUser says that a person started it in the app, and not another session or a script.
	ByUser bool

	// KeptModel is what a session that ResumeConversation goes on with changes to, "" to keep its own.
	KeptModel string

	// conversation is one to go on with, "" for a new one, and titled says that the label is the
	// name it has already. Only ResumeConversation sets them.
	conversation string
	titled       bool
}

// Launch starts a new session. When it returns an error along with a session, the session is
// in the ledger, and its state tells what became of it; the caller must not launch again
// before looking there.
func (s *Supervisor) Launch(ctx context.Context, req LaunchRequest) (store.Session, error) {
	row, argv, err := s.prepare(ctx, req)
	if err != nil {
		return store.Session{}, err
	}
	run := store.Run{ID: uuid.NewString(), SessionID: row.ID, Kind: store.RunLaunch, Argv: argv, ConversationID: row.ConversationID}
	release, err := s.runs.acquire(ctx, row.ID)
	if err != nil {
		return store.Session{}, err
	}
	defer release()
	if row, err = s.cfg.Store.CreateLaunch(row, run, nameToGet(req, row)); err != nil {
		return store.Session{}, err
	}
	if row, err = s.start(ctx, row, run, req.Agent); err != nil {
		return row, err
	}
	if req.Prompt == "" {
		return row, nil // Codex names a conversation only when it begins
	}
	return s.awaitConversation(ctx, row, run.ID), nil
}

// prepare is the session as it would be, with its command line. It changes nothing.
func (s *Supervisor) prepare(ctx context.Context, req LaunchRequest) (row store.Session, argv []string, err error) {
	row, err = newRow(req)
	if err != nil {
		return store.Session{}, nil, err
	}
	if row.ConfigDir, err = s.chosenConfigDir(req.Agent); err != nil {
		return store.Session{}, nil, err
	}
	build := harness.LaunchArgv
	if req.conversation != "" {
		build = harness.ResumeArgv
		if err := s.canReopen(row); err != nil {
			return store.Session{}, nil, err
		}
		if row, err = s.withLastModel(row); err != nil {
			return store.Session{}, nil, err
		}
	}
	name := ""
	if nameToGet(req, row) != nil {
		name = row.Label
	}
	argv, err = s.argv(ctx, build, req.Agent, row, req.Prompt, name)
	if err != nil && row.Harness.IsShell() {
		return store.Session{}, nil, invalid{err} // it names the configured command, which is no secret
	}
	if err != nil {
		return store.Session{}, nil, err
	}
	return row, argv, nil
}

// checkRequest looks at what the caller chose, and returns the label as it is kept.
func checkRequest(req LaunchRequest) (label string, err error) {
	if label, err = cleanLabel(req.Label); err != nil {
		return "", err
	}
	switch {
	case req.Agent.Name == "":
		return "", errors.New("supervisor: the agent needs a name")
	case !req.Recovery.Valid():
		return "", fmt.Errorf("supervisor: unknown recovery setting %q", req.Recovery)
	case !slices.Contains(permissionModes, req.PermissionMode):
		return "", fmt.Errorf("supervisor: unknown permission mode %q", req.PermissionMode)
	case !validModel(req.Model):
		return "", errors.New("supervisor: invalid model name")
	case !effortPattern.MatchString(req.Effort):
		return "", errors.New("supervisor: invalid effort")
	}
	if req.Agent.Harness.IsShell() && (req.Prompt != "" || req.Model != "" || req.Effort != "" || req.PermissionMode != "") {
		return "", errors.New("supervisor: a shell takes no prompt, model, effort or permission mode")
	}
	if req.Agent.Harness.IsShell() && req.Temporary {
		return "", errors.New("supervisor: a shell cannot be temporary")
	}
	return label, checkFolder(req.Cwd)
}

func validModel(name string) bool {
	return len(name) <= maxModel && !strings.HasPrefix(name, "-") && !strings.ContainsFunc(name, unicode.IsControl)
}

var permissionModes = []store.PermissionMode{"", store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionPlan, store.PermissionAuto, store.PermissionYolo}

func newRow(req LaunchRequest) (store.Session, error) {
	label, err := checkRequest(req)
	if err != nil {
		return store.Session{}, invalid{err}
	}
	// The agents name the folder without links in their own files.
	cwd, err := filepath.EvalSymlinks(req.Cwd)
	if err != nil {
		return store.Session{}, invalid{folderError(req.Cwd, err)}
	}
	id := uuid.New()
	row := store.Session{
		ID: id.String(), TmuxSession: fmt.Sprintf("%s%x", namePrefix, id[:6]),
		Agent: req.Agent.Name, Harness: req.Agent.Harness, Model: req.Model, Effort: req.Effort, PermissionMode: harness.ModeFor(req.Agent.Harness, req.PermissionMode),
		Cwd: cwd, Label: label, TicketKey: req.TicketKey, GroupName: req.GroupName,
		ParentSessionID: req.ParentSessionID, Action: req.Action, Recovery: req.Recovery,
		Temporary: req.Temporary,
	}
	if row.Harness.IsShell() {
		return row, nil
	}
	row.OwnSubagents = ownSubagents(req)
	if row.PermissionMode == "" {
		row.PermissionMode = store.PermissionAsk
	}
	if row.ConversationID = req.conversation; row.ConversationID == "" && !harness.ChoosesOwnID(row.Harness) {
		row.ConversationID = uuid.NewString()
	}
	return row, nil
}

func checkFolder(cwd string) error {
	if !filepath.IsAbs(cwd) {
		return fmt.Errorf("the folder %q does not start with /", cwd)
	}
	info, err := os.Stat(cwd)
	if err != nil {
		return folderError(cwd, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", cwd)
	}
	return nil
}

// folderError says for the user why a session cannot run in a folder.
func folderError(cwd string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("there is no folder %s", cwd)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("the folder %s may not be read", cwd)
	}
	return fmt.Errorf("the folder %s cannot be used: %w", cwd, err)
}

func cleanLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if len([]rune(label)) > maxLabel {
		return "", fmt.Errorf("supervisor: a label has at most %d characters", maxLabel)
	}
	if strings.ContainsFunc(label, unicode.IsControl) {
		return "", errors.New("supervisor: a label cannot hold control characters")
	}
	return label, nil
}

// ownSubagents reports that the session is a user's own one, whose Codex keeps its subagents. Work
// that belongs to a session, an action or a ticket is to be seen as sessions.
func ownSubagents(req LaunchRequest) bool {
	return req.ByUser && req.Agent.Harness == store.HarnessCodex && req.ParentSessionID == "" && req.Action == "" && req.TicketKey == ""
}

// argv builds the full command line, with the program's absolute path.
func (s *Supervisor) argv(ctx context.Context, build func(store.Harness, harness.Options) ([]string, error), spec AgentSpec, row store.Session, prompt, name string) ([]string, error) {
	options := harness.Options{
		Command: spec.Command, Model: row.Model, Effort: row.Effort, PermissionMode: row.PermissionMode, Prompt: prompt, ConversationID: row.ConversationID,
		OwnSubagents: row.OwnSubagents, UpdateCheck: spec.UpdateCheck, NormalScreen: s.normalScreen(spec, row),
		DraftURL: s.draftURL(row.ID), DraftHeaders: map[string]string{chat.DraftHeader: s.cfg.DraftKey.Secret(row.ID)},
	}
	if err := argvSecrets(spec.Command, spec.Secrets); err != nil {
		return nil, err
	}
	if row.Harness == store.HarnessClaude && s.claudeCanName(ctx, spec, row) {
		options.Name, options.NameHook = name, s.cfg.Executable
	}
	argv, err := build(row.Harness, options)
	if err != nil {
		return nil, err
	}
	if argv[0], err = FindProgram(argv[0], s.pathOf(spec)); err != nil {
		return nil, err
	}
	if err := argvSecrets(argv, spec.Secrets); err != nil {
		return nil, err
	}
	return argv, nil
}

// claudeCanName leaves launch and prompt submission alone when the program does not support
// naming. In particular, older Claude versions exit if started with an unknown option.
func (s *Supervisor) claudeCanName(ctx context.Context, spec AgentSpec, row store.Session) bool {
	command := slices.Clone(spec.Command)
	if len(command) == 0 {
		command = []string{"claude"}
	}
	program, err := FindProgram(command[0], s.pathOf(spec))
	if err != nil {
		return false
	}
	command[0] = program
	return harness.ClaudeNaming(harness.ClaudeVersion(ctx, command, row.Cwd, s.askingEnv(spec, row)))
}

// startName sends a pending label or repeats a current title that Claude can forget on resume.
// A title of unknown age never replaces what the agent has.
func (s *Supervisor) startName(row store.Session, found agentReading) (string, error) {
	if row.Harness != store.HarnessClaude || row.Label == "" {
		return "", nil
	}
	known, _, err := s.cfg.Store.AgentName(row.ID)
	if err != nil {
		return "", err
	}
	if known.Wanted != "" || found.conversation == row.ConversationID && harness.SameName(found.name.Text, row.Label) {
		return row.Label, nil
	}
	return "", nil
}

func argvSecrets(argv []string, secrets map[string]string) error {
	for key, secret := range secrets {
		if len(secret) >= minSecret && slices.ContainsFunc(argv, func(arg string) bool { return strings.Contains(arg, secret) }) {
			return fmt.Errorf("supervisor: the command line holds the secret %s: pass it in the environment only", key)
		}
	}
	return nil
}

func (s *Supervisor) pathOf(spec AgentSpec) string {
	if path := spec.Env["PATH"]; path != "" {
		return path
	}
	return s.cfg.SessionPath
}

// chosenConfigDir is the folder the agent is told to keep its files in, "" for its usual one.
func (s *Supervisor) chosenConfigDir(spec AgentSpec) (string, error) {
	if spec.Harness.IsShell() {
		return "", nil
	}
	key := harness.ConfigDirEnv(spec.Harness)
	dir := cmp.Or(spec.Env[key], s.cfg.Env[key], s.login[key])
	if dir != "" && !filepath.IsAbs(dir) {
		return "", fmt.Errorf("supervisor: %s=%q is not an absolute path", key, dir)
	}
	return dir, nil
}

// configDir is the folder in which the session's agent keeps its files.
func (s *Supervisor) configDir(row store.Session) string {
	return cmp.Or(row.ConfigDir, harness.DefaultConfigDir(row.Harness, s.cfg.Home))
}

// env is what the agent gets on top of the login shell's variables, and what it must not get
// from there.
func (s *Supervisor) env(spec AgentSpec, row store.Session, runID string) (env map[string]string, unset []string) {
	env = map[string]string{}
	maps.Copy(env, s.cfg.Env)
	maps.Copy(env, spec.Env)
	maps.Copy(env, spec.Secrets)
	env["PATH"] = s.pathOf(spec)
	if !row.Harness.IsShell() { // a shell keeps the folders of the user's own login shell
		// The conversation is where the session began, whatever the configuration says now.
		key := harness.ConfigDirEnv(row.Harness)
		if delete(env, key); row.ConfigDir != "" {
			env[key] = row.ConfigDir
		} else {
			unset = []string{key}
		}
	}
	unset = append(unset, spec.Unset...)
	if row.Harness == store.HarnessClaude && s.normalScreen(spec, row) {
		env[harness.ClaudeNormalScreen] = "1"
	}
	env[tmux.SessionEnv], env[tmux.RunEnv] = row.ID, runID
	return env, unset
}

// start brings up a run that the ledger already has as pending. The caller holds the
// session's lock. Afterwards the session is running, dead when it is certain that nothing
// came up, or still pending when it is not.
func (s *Supervisor) start(ctx context.Context, row store.Session, run store.Run, spec AgentSpec) (store.Session, error) {
	startErr := s.withLease(ctx, func() error { return s.cfg.Store.RenewStart(row.ID, run.ID) }, func(ctx context.Context) error {
		env, unset := s.env(spec, row, run.ID)
		command, err := envelope.Write(s.launch, envelope.Launch{RunID: run.ID, Argv: run.Argv, Cwd: row.Cwd, Env: env, Unset: unset})
		if err != nil {
			return err
		}
		return s.cfg.Tmux.Start(ctx, tmux.NewSession{
			Name: row.TmuxSession, RunID: run.ID, Cwd: row.Cwd, Title: row.Label,
			Argv: paneArgv(row.Harness, s.exitFile(run.ID), run.ID, append([]string{s.cfg.Executable}, command...)),
		})
	})
	if startErr == nil {
		started, err := s.cfg.Store.FinishStart(row.ID, run.ID)
		if err == nil {
			if s.kin.Needed() { // Reconcile would come too late for the first commands
				if terminal, found, err := s.cfg.Tmux.Session(ctx, row.TmuxSession); err == nil && found {
					s.follow(terminal)
				}
			}
			return started, nil
		}
		startErr = err // the ledger does not have it as running, so it must not run
	}
	return s.undoStart(row, run.ID, startErr)
}

// undoStart ends whatever a failed start left. tmux may have started the session although
// the answer was lost.
func (s *Supervisor) undoStart(row store.Session, runID string, cause error) (store.Session, error) {
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	settle := s.cfg.Store.FailStart
	if err := s.endRun(ctx, row, runID); err != nil {
		cause = errors.Join(cause, err)
		settle = s.cfg.Store.ReleaseStart
	}
	settled, err := settle(row.ID, runID)
	if err != nil {
		return row, errors.Join(cause, err)
	}
	return settled, cause
}

// withLease runs do while it keeps a lease alive, and cancels it when the lease is lost.
func (s *Supervisor) withLease(ctx context.Context, renew func() error, do func(context.Context) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(store.LeaseDuration / 3)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if err := renew(); err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	err := do(ctx)
	if cause := context.Cause(ctx); err != nil && cause != nil {
		err = errors.Join(err, cause)
	}
	cancel(nil)
	<-done
	return err
}

// awaitConversation gives a new Codex conversation a moment to show its id. Reconcile looks
// again later, so nothing is wrong when it does not.
func (s *Supervisor) awaitConversation(ctx context.Context, row store.Session, runID string) store.Session {
	for range captureTries {
		if row.ConversationID != "" {
			return row
		}
		select {
		case <-ctx.Done():
			return row
		case <-time.After(capturePause):
		}
		learned, err := s.learnConversation(ctx, row, runID)
		if err != nil {
			log.Printf("session %s: its conversation is not known yet: %v", row.ID, err)
			continue
		}
		row = learned
	}
	return row
}

// learnConversation brings the ledger up to date with the conversation the agent is in: the
// id a new Codex chose, or the one the user moved to. An agent that the user runs in a shell is
// not the session's. The caller holds the lock.
func (s *Supervisor) learnConversation(ctx context.Context, row store.Session, runID string) (store.Session, error) {
	if row.State != store.StateRunning || row.Harness.IsShell() {
		return row, nil
	}
	terminal, found, err := s.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil || !found || terminal.RunID != runID {
		return row, err
	}
	pane, there, err := s.agentIn(row, terminal)
	if err != nil || !there {
		return row, err
	}
	var id string
	// Whether the session runs, and can be stopped, does not depend on what the agent writes.
	err = guard.Do("finding a session's conversation", func() (err error) { id, err = s.conversationBelow(row, pane.PID); return err })
	if err != nil || id == "" || id == row.ConversationID {
		return row, err
	}
	if row.ConversationID == "" {
		learned, err := s.cfg.Store.CaptureConversation(row.ID, runID, id)
		if err != nil {
			return row, err
		}
		s.wakeNames() // it may have a name to get
		return learned, nil
	}
	s.followSettings(ctx, row, runID)
	if _, err := s.cfg.Store.FollowConversation(row.ID, runID, row.ConversationID, id); err != nil {
		return row, err
	}
	return s.cfg.Store.GetSession(row.ID)
}

// conversationBelow is the conversation the agent in the pane is in, "" when nothing says so.
func (s *Supervisor) conversationBelow(row store.Session, panePID int) (string, error) {
	if row.Harness == store.HarnessCodex {
		return harness.CodexConversation(s.configDir(row), panePID, row.Cwd, row.ConversationID)
	}
	id, err := harness.ClaudeConversation(s.configDir(row), panePID)
	if err != nil || id == "" {
		return "", err
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", fmt.Errorf("supervisor: Claude names an invalid conversation %q", id)
	}
	return id, nil
}
