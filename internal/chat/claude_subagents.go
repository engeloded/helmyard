package chat

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var claudeAgentID = regexp.MustCompile(`^[0-9A-Za-z_-]{1,72}$`)

// claudeTellsOfAgents lets through the calls that start a subagent, what came of them, and what
// the user says. A result of any other tool can be large.
func claudeTellsOfAgents(raw []byte) bool {
	for _, word := range []string{`"name":"Agent"`, `"name":"Task"`, "task-notification", `"queued_command"`, `"is_error":true`} {
		if bytes.Contains(raw, []byte(word)) {
			return true
		}
	}
	// Every line of a subagent's own file has its "agentId".
	return bytes.Contains(raw, []byte(`"type":"user"`)) && (!bytes.Contains(raw, []byte(`"tool_use_id"`)) || bytes.Contains(raw, []byte(`"agentId"`)))
}

// claudeAgents is the folder with all subagents of a conversation, also those of subagents.
func claudeAgents(root File) string {
	return filepath.Join(strings.TrimSuffix(root.Path, ".jsonl"), "subagents")
}

func claudeSubagentFile(root File, id string) (File, error) {
	if !claudeAgentID.MatchString(id) {
		return File{}, ErrNoEntry
	}
	path := filepath.Join(claudeAgents(root), "agent-"+id+".jsonl")
	if info, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return File{}, ErrNoEntry
	} else if err != nil {
		return File{}, fmt.Errorf("chat: conversation of a subagent: %w", err)
	}
	return File{ID: id, Path: path, Format: root.Format, subagent: true}, nil
}

// claudeAgentMeta is what Claude Code notes about a subagent beside its conversation.
type claudeAgentMeta struct {
	Call string `json:"toolUseId"`
	// Parent is the subagent that started it, empty for the main agent.
	Parent   string `json:"parentAgentId"`
	Finished bool   `json:"finished"`
	// RevivedAt is when it was called again after it had finished.
	RevivedAt json.RawMessage `json:"revivedAt"`
}

// maxClaudeMetas bounds the notes that are remembered.
const maxClaudeMetas = 10_000

// claudeMetas remembers notes that did not change since they were read.
type claudeMetas struct {
	mu   sync.Mutex
	seen map[string]seenMeta
}

type seenMeta struct {
	at   time.Time
	size int64
	meta claudeAgentMeta
}

// read has the notes as they are, or as they last were while they are being written anew.
func (m *claudeMetas) read(path string) (claudeAgentMeta, bool, error) {
	m.mu.Lock()
	known, isKnown := m.seen[path]
	m.mu.Unlock()
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return known.meta, isKnown, nil
	}
	if err != nil {
		return claudeAgentMeta{}, false, fmt.Errorf("chat: notes on a subagent: %w", err)
	}
	if isKnown && known.at.Equal(info.ModTime()) && known.size == info.Size() {
		return known.meta, true, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return claudeAgentMeta{}, false, fmt.Errorf("chat: notes on a subagent: %w", err)
	}
	var meta claudeAgentMeta
	if json.Unmarshal(raw, &meta) != nil {
		return known.meta, isKnown, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil || len(m.seen) >= maxClaudeMetas {
		m.seen = map[string]seenMeta{}
	}
	m.seen[path] = seenMeta{info.ModTime(), info.Size(), meta}
	return meta, true, nil
}

// strayAge is how long after its last line a subagent without notes still counts as working.
const strayAge = 10 * time.Minute

// claudeNotes reads the notes on all subagents of a conversation. They are small, unlike the
// conversations beside them.
func claudeNotes(s *Subagents, root File) (*agentNotes, error) {
	notes := &agentNotes{of: map[string]claudeAgentMeta{}, byCall: map[string]string{}, starters: map[string]bool{}}
	folder := claudeAgents(root)
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("chat: notes on subagents: %w", err)
	}
	for _, entry := range entries {
		id, isAgent := strings.CutPrefix(entry.Name(), "agent-")
		id, isTalk := strings.CutSuffix(id, ".jsonl")
		if !isAgent || !isTalk || !claudeAgentID.MatchString(id) {
			continue
		}
		meta, ok, err := s.metas.read(filepath.Join(folder, "agent-"+id+".meta.json"))
		if err != nil {
			return nil, err
		}
		if !ok {
			info, err := entry.Info()
			if err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) < strayAge {
				wrote := info.ModTime().UTC()
				notes.strays = append(notes.strays, agentCall{call: id, id: id, state: SubagentRunning, woken: &wrote})
			}
			continue
		}
		notes.of[id] = meta
		if meta.Call != "" {
			notes.byCall[meta.Call] = id
		}
		if meta.Parent != "" {
			notes.starters[meta.Parent] = true
		}
	}
	return notes, nil
}

// settleClaude adds what only the notes say: which subagent a call started, also while its starter
// waits for it, and that one finished or was called again.
func settleClaude(_ *Subagents, _ File, notes *agentNotes, by string, calls []agentCall) ([]agentCall, error) {
	var out []agentCall
	for _, c := range calls {
		c.id = cmp.Or(c.id, notes.byCall[c.call])
		meta, ok := notes.of[c.id]
		if ok && meta.Parent != by {
			continue // in a copy of another one's conversation
		}
		revived := flexibleTime(meta.RevivedAt)
		isRevived := c.state != SubagentRunning && revived != nil && c.ended != nil && revived.After(*c.ended)
		switch {
		case !ok:
		case isRevived && meta.Finished:
			c.state, c.started, c.woken, c.ended = SubagentDone, revived, revived, nil
		case isRevived:
			c.state, c.started, c.woken = SubagentRunning, revived, revived
		case meta.Finished && c.state == SubagentRunning:
			c.state = SubagentDone
		}
		out = append(out, c)
	}
	return out, nil
}

// flexibleTime reads a time as text or in milliseconds, nil for anything else.
func flexibleTime(raw json.RawMessage) *time.Time {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return parseTime(text)
	}
	var ms int64
	if json.Unmarshal(raw, &ms) != nil || ms <= 0 {
		return nil
	}
	at := time.UnixMilli(ms).UTC()
	return &at
}
