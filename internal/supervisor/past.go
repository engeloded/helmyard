package supervisor

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/conversations"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// ErrKeepsMode refuses to resume a session with another permission mode than its own.
var ErrKeepsMode = errors.New("supervisor: the session of this conversation keeps its own permission mode")

// PastConversation is a conversation on this machine, whoever started it.
type PastConversation struct {
	conversations.Conversation
	// OpenIn is the process that has it open, 0 for none.
	OpenIn int
	// Session has the conversation, or had it last; nil for none. Live says that its agent runs.
	Session *store.Session
	Live    bool
	// Keeps says that resuming goes on in Session, with its own permission mode, model and effort. Otherwise
	// it makes a new session.
	Keeps bool
}

// PastConversations is the answer to a search for them. See conversations.Found.
type PastConversations struct {
	Items  []PastConversation
	More   bool
	Unread int
}

// FindConversations searches the conversations that the agent keeps where a new session would. Of
// the agent only the name and the harness are needed.
func (s *Supervisor) FindConversations(ctx context.Context, agent AgentSpec, query string, limit int) (PastConversations, error) {
	dir, err := s.pastDir(agent)
	if err != nil {
		return PastConversations{}, err
	}
	found, err := s.past.Find(ctx, agent.Harness, dir, query, limit)
	if err != nil {
		return PastConversations{}, err
	}
	out := PastConversations{Items: make([]PastConversation, 0, len(found.Items)), More: found.More, Unread: found.Unread}
	open := harness.OpenNow(agent.Harness, dir)
	for _, c := range found.Items {
		one := PastConversation{Conversation: c, OpenIn: open[c.ID]}
		row, err := s.cfg.Store.FindByConversation(c.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return PastConversations{}, err
		}
		if err == nil {
			one.Session, one.Live = &row, row.State != store.StateDead
			if row.State == store.StateRunning {
				ended, err := s.AgentEnded(row.ID)
				if err != nil {
					log.Printf("session %s: whether its agent runs: %v", row.ID, err)
				}
				one.Live = !ended
			}
			if one.Keeps = s.sameTalk(row, agent, dir, c.Cwd); one.Keeps && !one.Live {
				row = s.withLastMode(ctx, row)
			}
			if one.Keeps {
				one.Cwd = row.Cwd
			}
		}
		out.Items = append(out.Items, one)
	}
	return out, nil
}

func (s *Supervisor) pastDir(spec AgentSpec) (string, error) {
	if spec.Harness.IsShell() {
		return "", invalid{errors.New("supervisor: a shell has no conversations")}
	}
	dir, err := s.chosenConfigDir(spec)
	return cmp.Or(dir, harness.DefaultConfigDir(spec.Harness, s.cfg.Home)), err
}

// ResumeConversation goes on with a conversation by its own id, in the folder it belongs to. A
// session whose agent runs it is returned as it is. One that had it with the same agent is resumed,
// with its last mode, its label and, without KeptModel and Effort, its last model and effort:
// ErrKeepsMode refuses a request for another mode. Any other becomes a new session, in the mode of the request or else the usual one; the terminal that the
// session before it left open is ended. The request's folder and prompt are not used. An error along
// with a session means what it does for Launch.
func (s *Supervisor) ResumeConversation(ctx context.Context, id string, req LaunchRequest, usual store.PermissionMode) (ResumeResult, error) {
	if !harness.ConversationID(id) {
		return ResumeResult{}, invalid{errors.New("supervisor: this is no conversation's id")}
	}
	dir, err := s.pastDir(req.Agent)
	if err != nil {
		return ResumeResult{}, err
	}
	found, ok, err := s.past.Get(req.Agent.Harness, dir, id)
	if err != nil {
		return ResumeResult{}, err
	}
	if !ok {
		return ResumeResult{}, invalid{errors.New("supervisor: the agent has no such conversation on this machine")}
	}
	row, err := s.cfg.Store.FindByConversation(id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return ResumeResult{}, err
	}
	had := err == nil
	if had && s.sameTalk(row, req.Agent, dir, found.Cwd) {
		return s.resume(ctx, row.ID, "", Choice{Model: req.KeptModel, Effort: req.Effort}, func(now store.Session) error {
			if req.PermissionMode != "" && harness.ModeFor(row.Harness, req.PermissionMode) != harness.ModeFor(row.Harness, now.PermissionMode) {
				return fmt.Errorf("%w: %s", ErrKeepsMode, now.PermissionMode)
			}
			return nil
		})
	}
	req.Cwd, req.Prompt, req.conversation = found.Cwd, "", id
	if had {
		req.ByUser = row.OwnSubagents // as the conversation had it
	}
	req.PermissionMode = cmp.Or(req.PermissionMode, usual)
	if req.titled = req.Label == ""; req.titled {
		req.Label = string([]rune(found.Title)[:min(len([]rune(found.Title)), maxLabel)])
	}
	if had && row.State != store.StateDead {
		if live, err := s.makeWay(ctx, row.ID, req); err != nil || live.AlreadyRunning {
			return live, err
		}
	}
	started, err := s.Launch(ctx, req)
	return ResumeResult{Session: started}, err
}

// makeWay ends the terminal of a session whose agent has ended, so that a new session can have its
// conversation. All that speaks against the new one is looked at before. A session whose agent runs
// is left alone, and returned as already running.
func (s *Supervisor) makeWay(ctx context.Context, id string, req LaunchRequest) (ResumeResult, error) {
	release, err := s.runs.acquire(ctx, id)
	if err != nil {
		return ResumeResult{}, err
	}
	defer release()
	row, err := s.settle(ctx, id)
	if err != nil {
		return ResumeResult{}, err
	}
	switch row.State {
	case store.StateDead:
		return ResumeResult{}, nil
	case store.StateStopping:
		return ResumeResult{Session: row}, ErrStopping
	case store.StatePending:
		return ResumeResult{Session: row}, ErrStarting
	}
	if ended, err := s.AgentEnded(id); err != nil || !ended {
		return ResumeResult{Session: row, AlreadyRunning: err == nil}, err
	}
	if _, _, err := s.prepare(ctx, req); err != nil {
		return ResumeResult{Session: row}, err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return ResumeResult{Session: row}, err
	}
	result, err := s.killLocked(ctx, id, KillOptions{RequestID: uuid.NewString(), RunID: run.ID})
	if err == nil && !result.Done {
		err = ErrStopping
	}
	return ResumeResult{Session: result.Session}, err
}

// sameTalk reports that resuming the session opens the conversation just as it was found. The
// session's agent can have moved to it from one of another folder. A folder that is gone was renamed,
// or nothing else could go on there either.
func (s *Supervisor) sameTalk(row store.Session, agent AgentSpec, dir, cwd string) bool {
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	return row.Agent == agent.Name && row.Harness == agent.Harness && s.configDir(row) == dir && (row.Cwd == cwd || folderGone(cwd))
}
