package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// conversation is one the agent of a session may be in now.
type conversation struct {
	id   string
	path string
	// claude is the process that is in it, zero for another agent's, and dir its folder.
	claude harness.ClaudeProcess
	dir    string
	// size and written are of the transcript when its last turn was seen to have ended.
	size    int64
	written time.Time
	// since, unless zero, is set for a conversation that was first seen after a message was typed.
	// It is read from its start, so only what was written after this counts as that message.
	since time.Time
	// until, unless zero, is the latest that a receipt can be written, for a late look.
	until time.Time
}

// Conversation finds the transcript of the conversation a session is in: of a live one what its
// agent has open now, else the last one the ledger knows. It returns a chat.NoConversation when
// there is none.
func (s *Supervisor) Conversation(ctx context.Context, id string) (chat.File, error) {
	row, terminal, err := s.terminalOf(ctx, id)
	over := errors.Is(err, ErrNoTerminal) || errors.Is(err, ErrStopping)
	if err != nil && !over {
		return chat.File{}, err
	}
	var agent agentPane
	live := !over
	if live {
		if agent, live, err = s.agentIn(row, terminal); err != nil {
			return chat.File{}, err
		}
	}
	file := chat.File{ID: row.ConversationID, Format: harness.FormatOf(row.Harness)}
	if !live {
		if file.Path, err = s.TranscriptPath(row); err != nil {
			return chat.File{}, err
		}
		if file.Path == "" {
			return chat.File{}, chat.NoConversation("The conversation of this session is not on this computer.")
		}
		return file, nil
	}
	talks, err := s.conversationsOf(row, agent.PID)
	switch {
	case err != nil:
		return chat.File{}, chat.NoConversation("The agent in this terminal does not say which conversation it is in. It may be starting, or it waits for an answer in the terminal.")
	case len(talks) == 0:
		return chat.File{}, chat.NoConversation("The conversation has not started yet. It is here after the first message.")
	}
	talk, err := lastWritten(talks)
	if err != nil {
		return chat.File{}, err
	}
	file.ID, file.Path = talk.id, talk.path
	if file.IdleSince, err = idleSince(talk); err != nil {
		return chat.File{}, err
	}
	file.Started, file.ByHand = s.agentStarted(row.ID, agent, talk), agent.byHand()
	file.Launched = s.launchedWith(row, file)
	// Without it the conversation is there all the same, in complete messages.
	file.Live, file.LiveProblem = s.liveLog(row.Harness, s.configDir(row), agent.PID, talk.path)
	return file, nil
}

// Beside is the file that the agent has put beside the conversation.
func (s *Supervisor) Beside(file chat.File) (chat.SideFile, error) {
	return s.sideFiles.Read(file)
}

// Subagents lists the agents that the agent of a session started within itself.
func (s *Supervisor) Subagents(ctx context.Context, id string, file chat.File) ([]chat.Subagent, error) {
	var alive time.Time
	row, terminal, err := s.terminalOf(ctx, id)
	switch {
	case errors.Is(err, ErrNoTerminal), errors.Is(err, ErrStopping):
	case err != nil:
		return nil, err
	default:
		agent, there, err := s.agentIn(row, terminal)
		if err != nil {
			return nil, err
		}
		if !there {
			break // only a shell is left, and none of them works
		}
		run, err := s.cfg.Store.LatestRun(id)
		if err != nil {
			return nil, err
		}
		alive = agent.startedAt(run.StartedAt)
	}
	return s.subagents.List(file, alive)
}

// Running lists the commands that the agent of a session has left running, none when the session
// does not run.
func (s *Supervisor) Running(ctx context.Context, id string, file chat.File, withOutput bool) ([]chat.RunningCommand, error) {
	_, terminal, err := s.terminalOf(ctx, id)
	switch {
	case errors.Is(err, ErrNoTerminal), errors.Is(err, ErrStopping):
		return nil, nil
	case err != nil:
		return nil, err
	}
	pane, live := terminal.AgentPane()
	if !live {
		return nil, nil
	}
	return s.running.List(file, pane.PID, withOutput)
}

// Left is what the agent of a session has left running.
type Left struct {
	Subagent bool
	// Command is a command of the agent or of a subagent.
	Command bool
	// Since is when the conversation was last written.
	Since time.Time
}

// LeftRunning reports what the agent of a session has running, by the same two lists as Chat shows:
// Subagents and Running. A command counts however short it has run, and commands says whether to
// look for them. A Codex turn that is open tells nothing here: the agent works anyway.
func (s *Supervisor) LeftRunning(ctx context.Context, row store.Session, commands bool) (Left, error) {
	if row.ConversationID == "" || row.Harness.IsShell() {
		return Left{}, nil
	}
	run, err := s.cfg.Store.LatestRun(row.ID)
	if err != nil {
		return Left{}, err
	}
	agent, there, err := s.leftAgent(ctx, row.ID, run.ID)
	if err != nil || !there {
		return Left{}, err
	}
	path, err := s.leftPath(row)
	if err != nil || path == "" {
		return Left{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Left{}, err
	}
	if row.Harness == store.HarnessCodex {
		if runs, began, known := chat.CodexTurn(path); known && runs && !began.Before(run.StartedAt) {
			return Left{}, nil
		}
	}
	file := chat.File{ID: row.ConversationID, Path: path, Format: harness.FormatOf(row.Harness)}
	left, err := s.leftIn(file, agent.startedAt(run.StartedAt), agent.PID, commands)
	left.Since = info.ModTime()
	return left, err
}

// leftIn is LeftRunning for a conversation, with an agent that runs since alive below the pane.
func (s *Supervisor) leftIn(file chat.File, alive time.Time, pane int, commands bool) (left Left, err error) {
	agents, err := s.subagents.List(file, alive)
	if err != nil {
		return Left{}, err
	}
	left.Subagent = slices.ContainsFunc(agents, func(a chat.Subagent) bool { return a.State == chat.SubagentRunning })
	if commands {
		left.Command, err = s.running.Left(file, pane)
	}
	return left, err
}

// leftPane is the process of a run's terminal, remembered so that tmux is not asked every second.
type leftPane struct {
	runID   string
	process procfs.Process
}

// leftAgent is agentIn for LeftRunning.
func (s *Supervisor) leftAgent(ctx context.Context, id, runID string) (agentPane, bool, error) {
	_, ended, err := s.readExit(runID)
	if err != nil {
		return agentPane{}, false, err
	}
	if known, ok := s.leftPanes.Load(id); ok && !ended && known.(leftPane).runID == runID {
		process := known.(leftPane).process
		if stat, err := procfs.ReadStat(process.PID); err == nil && stat.Process == process && !stat.Ended {
			return agentPane{Pane: tmux.Pane{PID: process.PID}}, true, nil
		}
	}
	row, terminal, err := s.terminalOf(ctx, id)
	if errors.Is(err, ErrNoTerminal) || errors.Is(err, ErrStopping) {
		return agentPane{}, false, nil
	}
	if err != nil {
		return agentPane{}, false, err
	}
	agent, there, err := s.agentIn(row, terminal)
	if err == nil && there && !agent.byHand() {
		if stat, err := procfs.ReadStat(agent.PID); err == nil {
			s.leftPanes.Store(id, leftPane{terminal.RunID, stat.Process})
		}
	}
	return agent, there, err
}

// leftPath is TranscriptPath, looked up again only when the file can be another: to find one of
// Codex means to look through the folders of all days.
func (s *Supervisor) leftPath(row store.Session) (string, error) {
	key := row.ID + "|" + row.ConversationID
	if was, ok := s.leftPaths.Load(key); ok {
		path := was.(string)
		if _, err := os.Stat(path); err == nil {
			if row.Harness != store.HarnessCodex {
				return path, nil
			}
			if back, err := harness.CodexWentBack(path); err == nil && !back {
				return path, nil
			}
		}
	}
	path, err := s.TranscriptPath(row)
	if err == nil && path != "" {
		s.leftPaths.Store(key, path)
	}
	return path, err
}

// withResumeStartup distinguishes the old transcript from work in the current run.
func (s *Supervisor) withResumeStartup(to recipient) recipient {
	if pid, ready := s.boxSeen.Load(to.row.ID); ready && pid == to.pane.PID {
		return to
	}
	run, err := s.cfg.Store.GetRun(to.runID)
	if err != nil || to.agent.byHand() || len(to.talks) != 1 || to.talks[0].id != run.ConversationID ||
		!harness.ResumesConversation(to.row.Harness, run.Argv, run.ConversationID) {
		return to
	}
	to.resumeStarted = run.StartedAt
	return to
}

func (to recipient) resumeTranscriptUnchanged() bool {
	if to.resumeStarted.IsZero() {
		return false
	}
	info, err := os.Stat(to.talks[0].path)
	return err == nil && info.ModTime().Before(to.resumeStarted)
}

// agentStarted is when the agent that is in the conversation was started, zero when nobody knows.
func (s *Supervisor) agentStarted(id string, agent agentPane, talk conversation) time.Time {
	// Claude itself tells.
	if p, err := talk.process(); err == nil && p.StartedAt > 0 {
		return time.UnixMilli(p.StartedAt)
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return time.Time{}
	}
	return agent.startedAt(run.StartedAt)
}

// startedByUs is how much later than its run an agent of SessionBay says that it started, at most.
const startedByUs = time.Minute

// launchedWith is what the arguments of the agent say about the conversation, nothing when the user
// has started it again by hand.
func (s *Supervisor) launchedWith(row store.Session, file chat.File) harness.Setup {
	launched := harness.ModelsOf(row.Harness).Launched
	run, err := s.cfg.Store.LatestRun(row.ID)
	if launched == nil || err != nil || file.ByHand || file.Started.Sub(run.StartedAt).Abs() > startedByUs {
		return harness.Setup{}
	}
	return launched(run.Argv, file.ID)
}

// resumedWith is what an agent was told that goes on with a conversation, nothing for any other. Its
// screen can show an earlier choice of a model again, with the rest of the conversation, and the
// title above that is soon out of sight. What was chosen since then the conversation tells.
func (s *Supervisor) resumedWith(to recipient) harness.Setup {
	launched := harness.ModelsOf(to.row.Harness).Launched
	if launched == nil || len(to.talks) == 0 || to.agent.byHand() {
		return harness.Setup{}
	}
	run, err := s.cfg.Store.LatestRun(to.row.ID)
	if err != nil || run.Kind != store.RunResume {
		return harness.Setup{}
	}
	return launched(run.Argv, to.talks[0].id)
}

// conversationsOf finds what the agent in the pane may be working on now. The user can
// leave the conversation in the ledger for another one in the same pane.
func (s *Supervisor) conversationsOf(row store.Session, panePID int) ([]conversation, error) {
	var named []conversation
	if row.Harness == store.HarnessCodex {
		open, err := harness.CodexConversations(s.configDir(row), panePID, row.Cwd, row.ConversationID)
		if err != nil {
			return nil, err
		}
		for _, id := range open {
			named = append(named, conversation{id: id})
		}
	} else {
		claude, err := harness.ClaudeUnder(s.configDir(row), panePID)
		if err != nil {
			return nil, err
		}
		if claude.Conversation == "" {
			return nil, fmt.Errorf("%w: session %s", errNoConversation, row.ID)
		}
		named = []conversation{{id: claude.Conversation, claude: claude, dir: s.configDir(row)}}
	}
	var out []conversation
	for _, c := range named {
		path, err := harness.Transcript(row.Harness, s.configDir(row), c.id)
		if err != nil {
			return nil, err
		}
		if path != "" {
			c.path = path
			out = append(out, c)
		}
	}
	return out, nil
}

// draftURL is where the agent of a session reports what it writes, empty when there is no
// address that an agent could know.
func (s *Supervisor) draftURL(id string) string {
	if s.cfg.Addr == "" {
		return ""
	}
	return "http://" + s.cfg.Addr + chat.DraftPath(id)
}

// Reports says in which format the agent of a session reports what it writes, and false when no
// such session runs.
func (s *Supervisor) Reports(id string) (harness.TranscriptFormat, bool) {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil || row.State != store.StateRunning {
		return "", false
	}
	return harness.FormatOf(row.Harness), row.Harness == store.HarnessClaude
}

// errNoConversation says that no Claude under the pane has named a conversation yet.
var errNoConversation = errors.New("supervisor: no Claude under the pane names its conversation")

// idleSince is since when the agent says that it waits for the user, zero when it does not.
func idleSince(c conversation) (time.Time, error) {
	p, err := c.process()
	return p.IdleSince(), err
}

// process is what Claude says about its process now, zero for another agent's conversation or
// once Claude left this one.
func (c conversation) process() (harness.ClaudeProcess, error) {
	if c.claude.PID == 0 {
		return harness.ClaudeProcess{}, nil
	}
	p, err := harness.ReadClaudeProcess(c.dir, c.claude.PID)
	if err != nil || p.Conversation != c.id {
		return harness.ClaudeProcess{}, err
	}
	return p, nil
}

// lastWritten picks the conversation the agent is in: Codex keeps one open for a while after
// the user left it, but writes only to the other.
func lastWritten(talks []conversation) (last conversation, err error) {
	for _, c := range talks {
		info, err := os.Stat(c.path)
		if err != nil {
			return conversation{}, err
		}
		if c.written = info.ModTime(); last.path == "" || c.written.After(last.written) {
			last = c
		}
	}
	return last, nil
}

// turnCheck reports that the agent takes a message in the conversation.
type turnCheck func(conversation) (bool, error)

// turnFinished lets no message in after a turn that was interrupted or failed: someone has to
// look at that first. Before the first turn there is nothing to
// look at: Claude begins a transcript also for a command that it does not know.
func turnFinished(c conversation) (bool, error) {
	takes, begun, err := harness.TakesMessage(c.path)
	if err != nil || begun {
		return takes, err
	}
	since, err := idleSince(c)
	return !since.IsZero(), err
}

// turnOver is for the user, who can go on after any turn. Claude writes nothing when it is
// stopped before its first word, but still says that it is idle.
func turnOver(c conversation) (bool, error) {
	at, over, err := harness.TurnOver(c.path)
	if err != nil || over {
		return over, err
	}
	since, err := idleSince(c)
	return !since.IsZero() && !since.Before(at), err
}

// atAnyTime is for the user, who can write while the agent works.
func atAnyTime(conversation) (bool, error) { return true, nil }

// allEnded returns the conversations as they are now that the last turn of each ended. ok is
// false while any of them runs, and when there is none.
func allEnded(talks []conversation, over turnCheck) (ended []conversation, ok bool, err error) {
	for _, c := range talks {
		// First, so a turn that starts meanwhile is either seen below or lies past this size.
		info, err := os.Stat(c.path)
		if err != nil {
			return nil, false, err
		}
		if ok, err := over(c); err != nil || !ok {
			return nil, false, err
		}
		c.size, c.written = info.Size(), info.ModTime()
		ended = append(ended, c)
	}
	return ended, len(ended) > 0, nil
}

// moved reports that a turn started in any of the conversations since allEnded, or that one
// cannot be read any more.
func moved(talks []conversation, over turnCheck) bool {
	return slices.ContainsFunc(talks, func(c conversation) bool {
		ended, err := over(c)
		if err != nil || !ended {
			return true
		}
		input, err := harness.InputAfter(c.path, c.size)
		return err != nil || len(input) > 0
	})
}

// grew reports that anything was written to a conversation since allEnded.
func grew(talks []conversation) bool {
	return slices.ContainsFunc(talks, func(c conversation) bool {
		info, err := os.Stat(c.path)
		return err != nil || info.Size() != c.size
	})
}

// received reports that one of the agent's conversations got just the text since allEnded, and
// that many photos with it.
func received(talks []conversation, text string, photos int) bool {
	return slices.ContainsFunc(talks, func(c conversation) bool {
		input, err := harness.InputAfter(c.path, c.size)
		return err == nil && slices.ContainsFunc(input, func(wrote harness.Input) bool {
			if !c.since.IsZero() && wrote.At.Before(c.since) {
				return false // as in an old conversation that was resumed
			}
			if !c.until.IsZero() && wrote.At.After(c.until) {
				return false
			}
			in := wrote.Text
			if photos > 0 {
				in = photoTags.ReplaceAllString(in, "")
			}
			rest, ok := harness.WithoutPhotos(harness.Bare(in), photos)
			return ok && rest == harness.Bare(text)
		})
	})
}

// photoTags are what Codex puts around each photo it was given.
var photoTags = regexp.MustCompile(`</?image\b[^>]*>`)
