package chat

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// codexTellsOfAgents lets through what Codex says about other agents, its own turn and the user.
func codexTellsOfAgents(raw []byte) bool {
	if !bytes.Contains(raw, []byte(`"event_msg"`)) {
		return false
	}
	for _, word := range []string{`"SubAgentActivity"`, `"CollabAgentToolCall"`, `"UserMessage"`, `"task_started"`, `"task_complete"`, `"turn_aborted"`} {
		if bytes.Contains(raw, []byte(word)) {
			return true
		}
	}
	return false
}

// codexChildren remembers the rollouts of subagents by their ids. To find one means to look
// through the folders of all days, and what its first line says never changes.
var codexChildren = struct {
	sync.Mutex
	of map[string]codexChild
}{of: map[string]codexChild{}}

const maxCodexChildren = 1000

type codexChild struct {
	path string
	// roots are the conversations it can belong to: the main one, and its starter's.
	roots [2]string
	// from is the number of its first own line. What stands before is a copy of its starter's.
	from int64
}

// codexSubagentFile accepts only an agent that the agent of root started, directly or not. Codex
// has other conversations within one, such as the one that judges a command.
func codexSubagentFile(root File, id string) (File, error) {
	child, err := codexChildOf(root, id)
	if err != nil {
		return File{}, err
	}
	if child.path == "" || root.ID == "" {
		return File{}, ErrNoEntry
	}
	if !child.isOf(root.ID) {
		before, err := codexIDsBefore(root.Path)
		if err != nil {
			return File{}, err
		}
		if !slices.ContainsFunc(before, child.isOf) {
			return File{}, ErrNoEntry
		}
	}
	return File{ID: id, Path: child.path, Format: root.Format, subagent: true, from: child.from}, nil
}

func (c codexChild) isOf(root string) bool { return c.roots[0] == root || c.roots[1] == root }

// codexIDsBefore has the ids of the rollouts that this one goes on with: Codex takes a new one
// when the user goes back, and what the agent had started before still names the old one.
func codexIDsBefore(path string) (ids []string, err error) {
	err = codexPartsOf(path, func(before, conversation, part string) {
		if before == path {
			return
		}
		if ids = append(ids, conversation); part != "" {
			ids = append(ids, part)
		}
	})
	return ids, err
}

// codexPartsOf visits a rollout and those that it goes on with, the latest first.
func codexPartsOf(path string, visit func(path, conversation, part string)) error {
	for range maxParts {
		conversation, part := runtime.CodexRolloutName(path)
		visit(path, conversation, part)
		base, _, err := runtime.CodexBaseOf(path)
		if err != nil {
			return fmt.Errorf("chat: what a conversation goes on with: %w", err)
		}
		if base.Path == "" {
			break
		}
		path = base.Path
	}
	return nil
}

func codexChildOf(root File, id string) (codexChild, error) {
	codexChildren.Lock()
	child, known := codexChildren.of[id]
	codexChildren.Unlock()
	if known {
		if _, err := os.Stat(child.path); err == nil {
			return child, nil
		}
	}
	// sessions/<year>/<month>/<day>/rollout-….jsonl
	sessions := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(root.Path))))
	path, err := runtime.CodexRollout(sessions, id)
	if err != nil || path == "" {
		return codexChild{}, err
	}
	child, err = readCodexChild(path)
	if err != nil || child.path == "" {
		return child, err
	}
	codexChildren.Lock()
	defer codexChildren.Unlock()
	if len(codexChildren.of) >= maxCodexChildren {
		clear(codexChildren.of)
	}
	codexChildren.of[id] = child
	return child, nil
}

// readCodexChild reads the first line of a rollout, the zero value when it is no subagent's.
func readCodexChild(path string) (codexChild, error) {
	f, err := os.Open(path)
	if err != nil {
		return codexChild{}, fmt.Errorf("chat: conversation of a subagent: %w", err)
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxPlanFile*8)).ReadBytes('\n')
	if errors.Is(err, io.EOF) {
		return codexChild{}, nil // still being written
	}
	if err != nil {
		return codexChild{}, fmt.Errorf("chat: conversation of a subagent: %w", err)
	}
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			Session string `json:"session_id"`
			Parent  string `json:"parent_thread_id"`
			From    int64  `json:"subagent_history_start_ordinal"`
			Source  any    `json:"source"` // a word in a conversation of the user's
		} `json:"payload"`
	}
	if json.Unmarshal(line, &meta) != nil || meta.Type != "session_meta" {
		return codexChild{}, nil
	}
	source, _ := meta.Payload.Source.(map[string]any)
	started, _ := source["subagent"].(map[string]any)
	if started["thread_spawn"] == nil {
		return codexChild{}, nil
	}
	return codexChild{path: path, roots: [2]string{meta.Payload.Session, meta.Payload.Parent}, from: meta.Payload.From}, nil
}

// parseCodexFrom leaves out the lines that a subagent's rollout has from its starter.
func parseCodexFrom(from int64) parser {
	return func(raw []byte) parsed {
		var l struct {
			Ordinal *int64 `json:"ordinal"`
		}
		switch {
		case from == 0:
		case json.Unmarshal(raw, &l) != nil || l.Ordinal == nil:
			// It can be a copy of the starter's, so only that something is there is told.
			if out := parseCodex(raw); len(out.entries) > 0 {
				return parsed{entries: []Entry{unknownEntry(UnknownShape)}, at: out.at}
			}
			return parsed{}
		case *l.Ordinal < from:
			return parsed{}
		}
		return parseCodex(raw)
	}
}

// settleCodex goes by the subagents' own rollouts: one that was sent another message works again.
func settleCodex(s *Subagents, root File, _ *agentNotes, _ string, calls []agentCall) ([]agentCall, error) {
	for i, c := range calls {
		// "/root/docs/tests" says also who started it, which the list shows.
		if strings.HasPrefix(c.title, "/root/") {
			calls[i].title = path.Base(c.title)
		}
		if c.id == "" {
			continue
		}
		file, err := codexSubagentFile(root, c.id)
		if errors.Is(err, ErrNoEntry) {
			continue
		}
		if err != nil {
			return nil, err
		}
		own, err := s.log(file, codexTellsOfAgents)
		if err != nil {
			return nil, err
		}
		switch {
		case own.turn == TurnRunning:
			calls[i].state, calls[i].woken = SubagentRunning, own.at
		case own.turn == TurnEnded:
			if own.isStopped {
				calls[i].state = SubagentFailed
			} else if c.state == SubagentRunning {
				calls[i].state = SubagentDone
			}
			calls[i].ended = own.at
		}
	}
	return calls, nil
}
