package supervisor

// The names of the sessions and of their agents' conversations are kept one here: the agent's is
// read, the rule in names_rule.go decides, and what follows is stored and handed over.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/helmyard/internal/agentname"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// endedNamesEvery is how often the conversations of ended sessions are looked at.
const endedNamesEvery = time.Minute

// maxRetryPause bounds the wait before an agent's program is asked again.
const maxRetryPause = 30 * time.Minute

// sessionNames is what the supervisor keeps for the names.
type sessionNames struct {
	// mu is held from the reading of an agent's name until what follows is stored, so that nothing
	// is decided on an older reading than another look had.
	mu sync.Mutex
	// ended is when the ended sessions were last looked at.
	ended time.Time
	// wake asks for a look before its time.
	wake chan struct{}
	// sent are the names that are on their way to an agent's program, by session, and retries
	// those that it did not take.
	sent    map[string]string
	retries map[string]nameRetry
}

type nameRetry struct {
	name   string
	failed int
	at     time.Time
}

// naming is a name that an agent's program is to be asked to give a conversation.
type naming struct {
	session      store.Session
	conversation string
	name         string
}

// nameToGet is what is kept of the name of a new session: a label that was asked for is for the
// agent too.
func nameToGet(req LaunchRequest, row store.Session) *store.AgentName {
	if row.Label == "" || req.titled || row.Harness.IsShell() {
		return nil
	}
	name := &store.AgentName{Wanted: row.Label}
	// What a conversation that goes on is called is not known yet.
	if req.conversation == "" {
		name.Conversation = row.ConversationID
	}
	return name
}

// agentReading is what an agent was found to call a conversation.
type agentReading struct {
	conversation string
	name         harness.Name
}

// NamesChanged tells that SyncNames has something to do.
func (s *Supervisor) NamesChanged() <-chan struct{} { return s.names.wake }

func (s *Supervisor) wakeNames() {
	select {
	case s.names.wake <- struct{}{}:
	default: // it is asked already
	}
}

// SyncNames brings the names of the sessions and of their conversations in line. Call it at the
// start and every few seconds, from one place. Ended sessions are looked at less often. The error
// joins those of single sessions; the others were still handled.
func (s *Supervisor) SyncNames(ctx context.Context) error {
	due, err := s.lookAtNames(ctx)
	errs := []error{err}
	// The programs are asked with nothing held: they can be slow.
	for _, one := range due {
		if err := s.setName(ctx, one); err != nil {
			errs = append(errs, fmt.Errorf("session %s: renaming its conversation: %w", one.session.ID, err))
		}
	}
	return errors.Join(errs...)
}

// lookAtNames looks at what is to be looked at now, and returns what programs are to be asked then.
func (s *Supervisor) lookAtNames(ctx context.Context) ([]naming, error) {
	s.names.mu.Lock()
	defer s.names.mu.Unlock()
	rows, err := s.namedSessions()
	if err != nil {
		return nil, err
	}
	_, err = s.look(ctx, rows)
	due, dueErr := s.namesToSet(rows)
	return due, errors.Join(err, dueErr)
}

// namesToSet are the names that a program is to be asked for now. They are on their way from here
// on. The caller holds names.mu.
func (s *Supervisor) namesToSet(rows []store.Session) ([]naming, error) {
	var out []naming
	for _, row := range rows {
		if harness.NamingOf(row.Harness).Set == nil {
			continue
		}
		known, _, err := s.cfg.Store.AgentName(row.ID)
		if err != nil {
			return out, err
		}
		retry := s.names.retries[row.ID]
		if known.Wanted == "" || known.Conversation == "" || retry.name == known.Wanted && time.Now().Before(retry.at) {
			continue
		}
		s.names.sent[row.ID] = known.Wanted
		out = append(out, naming{row, known.Conversation, known.Wanted})
	}
	return out, nil
}

// setName asks the agent's program and looks at what it then says.
func (s *Supervisor) setName(ctx context.Context, one naming) error {
	err := s.askToName(ctx, one)

	s.names.mu.Lock()
	defer s.names.mu.Unlock()
	id := one.session.ID
	defer delete(s.names.sent, id)
	row, gone := s.cfg.Store.GetSession(id)
	if errors.Is(gone, store.ErrNotFound) {
		return nil
	}
	if gone != nil {
		return errors.Join(err, gone)
	}
	if err == nil {
		_, err = s.look(ctx, []store.Session{row})
	}
	known, _, readErr := s.cfg.Store.AgentName(id)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	if err == nil && known.Wanted == one.name {
		err = errors.New("supervisor: the agent does not show its new name")
	}
	if err == nil {
		delete(s.names.retries, id)
		return nil
	}
	retry := s.names.retries[id]
	if retry.name != one.name {
		retry = nameRetry{name: one.name}
	}
	retry.failed++
	retry.at = time.Now().Add(retryPause(retry.failed))
	s.names.retries[id] = retry
	return err
}

// retryPause is 1, 2, 4 ... minutes, at most maxRetryPause.
func retryPause(failed int) time.Duration {
	if failed > 5 {
		return maxRetryPause
	}
	return min(time.Minute<<(failed-1), maxRetryPause)
}

// askToName runs the program of the session's agent, as configured now. It runs outside of any
// project: the folder of the session can be gone, and a conversation needs none.
func (s *Supervisor) askToName(ctx context.Context, one naming) error {
	row := one.session
	spec, err := s.specOf(ctx, row)
	if err != nil {
		return err
	}
	if spec.Harness != row.Harness {
		return fmt.Errorf("supervisor: agent %q now runs %s, but this conversation is of %s", row.Agent, spec.Harness, row.Harness)
	}
	row.Cwd = s.configDir(row)
	_, err = askProgram(ctx, s, spec, row, harness.NamingOf(row.Harness).Set(one.conversation, one.name))
	return err
}

// namedSessions are those whose name is to be looked at now. The caller holds names.mu.
func (s *Supervisor) namedSessions() ([]store.Session, error) {
	filter := store.Filter{States: []store.State{store.StatePending, store.StateRunning, store.StateStopping}}
	all := time.Since(s.names.ended) >= endedNamesEvery
	if all {
		filter = store.Filter{}
	}
	rows, err := s.cfg.Store.ListSessions(filter, 0, 0)
	if err != nil {
		return nil, err
	}
	if all {
		s.names.ended = time.Now()
		return rows, nil
	}
	// An ended session that has a name to get does not wait for its turn.
	pending, err := s.cfg.Store.PendingNames()
	if err != nil {
		return nil, err
	}
	listed := make(map[string]bool, len(rows))
	for _, row := range rows {
		listed[row.ID] = true
	}
	for _, id := range pending {
		if listed[id] {
			continue
		}
		row, err := s.cfg.Store.GetSession(id)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// withNewestName looks at the agent's name and returns the session and its name for the next run.
func (s *Supervisor) withNewestName(ctx context.Context, row store.Session) (store.Session, string, error) {
	if row.Harness.IsShell() {
		return row, "", nil
	}
	s.names.mu.Lock()
	defer s.names.mu.Unlock()
	current, err := s.cfg.Store.GetSession(row.ID)
	if err != nil {
		return row, "", err
	}
	read, err := s.look(ctx, []store.Session{current})
	if err != nil {
		log.Printf("session %s: its name: %v", row.ID, err)
	}
	now, err := s.cfg.Store.GetSession(row.ID)
	if err != nil {
		return row, "", err
	}
	name, err := s.startName(now, read[row.ID])
	return now, name, err
}

// look reads what the agents of these sessions call their conversations and does what follows.
// The caller holds names.mu.
func (s *Supervisor) look(ctx context.Context, rows []store.Session) (map[string]agentReading, error) {
	read, err := s.readNames(ctx, rows)
	errs := []error{err}
	for _, row := range rows {
		var err error
		if found, ok := read[row.ID]; ok {
			err = s.noteName(ctx, row, found)
		}
		if err = errors.Join(err, s.handOver(row)); err != nil {
			errs = append(errs, fmt.Errorf("session %s: its name: %w", row.ID, err))
		}
	}
	return read, errors.Join(errs...)
}

// noteName stores what follows from a reading and shows a label taken from the agent.
func (s *Supervisor) noteName(ctx context.Context, row store.Session, found agentReading) error {
	known, there, err := s.cfg.Store.AgentName(row.ID)
	if err != nil {
		return err
	}
	var was *store.AgentName
	if there {
		was = &known
	}
	next, label := decide(row.Label, was, found.conversation, found.name, s.names.sent[row.ID])
	if next == nil {
		return nil
	}
	if label != nil && *label == row.Label {
		label = nil
	}
	err = s.cfg.Store.NoteAgentName(row.ID, was, *next, label)
	if errors.Is(err, store.ErrStateChanged) || errors.Is(err, store.ErrNotFound) {
		return nil // the next look decides anew
	}
	if err != nil {
		return err
	}
	if label != nil {
		row.Label = *label
		s.showLabel(ctx, row)
	}
	return nil
}

// handOver leaves for the hook of the agent what that is still to get, or nothing. The caller holds
// names.mu.
func (s *Supervisor) handOver(row store.Session) error {
	if !harness.NamingOf(row.Harness).WithMessage {
		return nil
	}
	known, _, err := s.cfg.Store.AgentName(row.ID)
	if err != nil {
		return err
	}
	if known.Wanted == "" || known.Conversation == "" {
		return agentname.Remove(s.cfg.DataDir, row.ID)
	}
	return agentname.Write(s.cfg.DataDir, row.ID, agentname.Handover{Conversation: known.Conversation, Over: known.Seen, Name: known.Wanted})
}

// claudeCanName leaves launch and prompt submission alone when the program does not support
// naming. In particular, older Claude versions exit if started with an unknown option.
func (s *Supervisor) claudeCanName(ctx context.Context, spec AgentSpec) bool {
	command := slices.Clone(spec.Command)
	if len(command) == 0 {
		command = []string{"claude"}
	}
	program, err := FindProgram(command[0], s.pathOf(spec))
	if err != nil {
		return false
	}
	command[0] = program
	return harness.ClaudeNaming(s.versions.ClaudeOf(ctx, command))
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

// forgetName drops what is kept of a session's name outside of the ledger.
func (s *Supervisor) forgetName(sessionID string) error {
	s.names.mu.Lock()
	defer s.names.mu.Unlock()
	delete(s.names.retries, sessionID)
	return agentname.Remove(s.cfg.DataDir, sessionID)
}

// readNames reads the name that each session's agent has now. A session that is absent has none that
// could be read. Those of one folder are read together.
func (s *Supervisor) readNames(ctx context.Context, rows []store.Session) (map[string]agentReading, error) {
	type folder struct {
		harness store.Harness
		dir     string
	}
	out := map[string]agentReading{}
	inFiles := map[folder][]store.Session{}
	var errs []error
	for _, row := range rows {
		if row.Harness.IsShell() {
			continue
		}
		live, found, err := s.nameOfProcess(ctx, row)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("session %s: its name: %w", row.ID, err))
		case live:
			if found.conversation != "" {
				out[row.ID] = found
			}
		case row.ConversationID != "":
			at := folder{row.Harness, s.configDir(row)}
			inFiles[at] = append(inFiles[at], row)
		}
	}
	for at, those := range inFiles {
		ids := make([]string, len(those))
		for i, row := range those {
			ids[i] = row.ConversationID
		}
		names, err := s.past.Names(at.harness, at.dir, ids)
		if err != nil {
			errs = append(errs, fmt.Errorf("supervisor: names of conversations: %w", err))
			continue
		}
		for _, row := range those {
			if name, ok := names[row.ConversationID]; ok {
				out[row.ID] = agentReading{row.ConversationID, name}
			}
		}
	}
	return out, errors.Join(errs...)
}

// nameOfProcess asks a running agent. live is false when the agent's files are what tells: it
// ended, or it is one that says its names there.
func (s *Supervisor) nameOfProcess(ctx context.Context, row store.Session) (live bool, found agentReading, err error) {
	if row.State == store.StatePending {
		return true, agentReading{}, nil // its files can still be those from before the start
	}
	if row.Harness != store.HarnessClaude || row.State == store.StateDead {
		return false, agentReading{}, nil
	}
	run, err := s.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return false, agentReading{}, err
	}
	terminal, ok, err := s.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil || !ok || terminal.RunID != run.ID {
		return false, agentReading{}, err
	}
	pane, there, err := s.agentIn(row, terminal)
	if err != nil || !there {
		return false, agentReading{}, err
	}
	process, err := harness.ClaudeUnder(s.configDir(row), pane.PID)
	if err != nil {
		return false, agentReading{}, err
	}
	// Until it wrote its file, nothing is known.
	if !harness.ConversationID(process.Conversation) {
		return true, agentReading{}, nil
	}
	return true, agentReading{process.Conversation, process.Name()}, nil
}

// showLabel puts the name on the session's window. The ledger holds the name; the window only shows
// it, so a failure there is logged.
func (s *Supervisor) showLabel(ctx context.Context, row store.Session) {
	if row.State == store.StateDead || row.Label == "" {
		return
	}
	err := s.cfg.Tmux.SetTitle(ctx, row.TmuxSession, row.Label)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("session %s: its window keeps the old title: %v", row.ID, err)
	}
}

// SetLabel renames a session, and its agent's conversation with it. It waits for no program.
func (s *Supervisor) SetLabel(ctx context.Context, id, label string) (store.Session, error) {
	label, err := cleanLabel(label)
	if err != nil {
		return store.Session{}, invalid{err}
	}
	row, err := s.rename(ctx, id, label)
	if err != nil {
		return store.Session{}, err
	}
	s.showLabel(ctx, row)
	s.wakeNames()
	return row, nil
}

func (s *Supervisor) rename(ctx context.Context, id, label string) (store.Session, error) {
	s.names.mu.Lock()
	defer s.names.mu.Unlock()
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return store.Session{}, err
	}
	if row.Harness.IsShell() {
		return s.cfg.Store.Rename(id, label, nil)
	}
	known, there, err := s.cfg.Store.AgentName(id)
	if err != nil {
		return store.Session{}, err
	}
	var was *store.AgentName
	if there {
		was = &known
	}
	read, err := s.readNames(ctx, []store.Session{row})
	if err != nil {
		log.Printf("session %s: renamed without knowing what its agent calls it: %v", id, err)
	}
	found := read[id] // zero when it could not be read
	next := renamed(label, was, found.conversation, found.name, s.names.sent[id])
	row, err = s.cfg.Store.Rename(id, label, &next)
	if err != nil {
		return store.Session{}, err
	}
	if err := s.handOver(row); err != nil { // the next look tries again
		log.Printf("session %s: its agent does not get the new name yet: %v", id, err)
	}
	return row, nil
}
