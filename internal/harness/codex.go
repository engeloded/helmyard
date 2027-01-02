package harness

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/procfs"
)

// codexSessions follows links, since it is compared with the files that processes have open.
func codexSessions(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return filepath.Join(dir, "sessions")
}

// CodexDay is the folder in which a Codex begins its next conversation, or the nearest one above that is
// there: Codex makes them with the first conversation of a day.
func CodexDay(dir string, now time.Time) string {
	root := codexSessions(dir)
	for _, folder := range []string{now.Format("2006/01/02"), now.Format("2006/01"), now.Format("2006")} {
		if path := filepath.Join(root, folder); isFolder(path) {
			return path
		}
	}
	return root
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// maxCodexMeta bounds the first line of a Codex transcript, which holds its instructions.
const maxCodexMeta = 2 << 20

// CodexConversations returns the conversations that Codex has open below the pane. The open
// file is what links the process to its transcript: the folder and the time are not enough
// to tell two sessions apart. There is none before the first turn. The current one, if any, counts
// in whatever folder it began: that may have been renamed since.
func CodexConversations(dir string, panePID int, cwd, current string) ([]string, error) {
	tree, err := procfs.Tree(panePID)
	if err != nil {
		return nil, err
	}
	if len(tree) > maxAgentTree {
		return nil, errors.New("harness: process tree too large")
	}
	open, err := transcriptsBelow(tree, codexSessions(dir))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, t := range open {
		id, err := t.conversation(cwd, current)
		if err != nil {
			return nil, err
		}
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// CodexConversation is the one conversation below the pane, "" when there is none yet. The
// user can move to another with /new or /resume. With several open nothing says which one
// is the session's, so it stays in the current one if that is among them.
func CodexConversation(dir string, panePID int, cwd, current string) (string, error) {
	ids, err := CodexConversations(dir, panePID, cwd, current)
	switch {
	case err != nil || len(ids) == 0:
		return "", err
	case len(ids) == 1:
		return ids[0], nil
	case slices.Contains(ids, current):
		return current, nil
	}
	return "", errors.New("harness: Codex has several conversations open below the pane")
}

// openTranscript is a transcript that a process has open for writing. Codex also reads those of
// other conversations; it writes only its own.
type openTranscript struct {
	path string
	// file is what to open to read it.
	file string
}

func (t openTranscript) conversation(cwd, current string) (string, error) {
	f, err := os.Open(t.file)
	if err != nil {
		return "", nil // closed since it was listed
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxCodexMeta)).ReadBytes('\n')
	if errors.Is(err, io.EOF) && len(line) < maxCodexMeta {
		return "", nil // still being written
	}
	if err != nil {
		return "", fmt.Errorf("harness: read open Codex transcript: %w", err)
	}
	return codexIDFromMeta(line, t.path, cwd, current)
}

func isTranscriptIn(root, path string) bool {
	return strings.HasPrefix(path, root+"/") && strings.HasSuffix(path, ".jsonl")
}

// codexIDFromMeta accepts only a conversation the user has in a terminal, in this folder or
// already known as the session's: Codex keeps those of its own helper agents in the same place.
func codexIDFromMeta(line []byte, path, cwd, current string) (string, error) {
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			ID           string          `json:"id"`
			SessionID    string          `json:"session_id"`
			Cwd          string          `json:"cwd"`
			Originator   string          `json:"originator"`
			Source       json.RawMessage `json:"source"`
			ThreadSource string          `json:"thread_source"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(line, &meta); err != nil {
		return "", fmt.Errorf("harness: parse open Codex transcript: %w", err)
	}
	p := meta.Payload
	if meta.Type != "session_meta" || p.Cwd != cwd && (current == "" || p.ID != current) || p.Originator != "codex-tui" || string(p.Source) != `"cli"` || p.ThreadSource != "user" {
		return "", nil
	}
	if _, err := uuid.Parse(p.ID); err != nil || (p.SessionID != "" && p.SessionID != p.ID) || !isRolloutOf(path, p.ID) {
		return "", errors.New("harness: open Codex transcript does not match its name")
	}
	return p.ID, nil
}

// isRolloutOf reports that the name of the file is of that conversation, as each of its parts is.
func isRolloutOf(path, conversation string) bool {
	named, _ := CodexRolloutName(path)
	return named == conversation
}

// writer is a process that has a transcript open for writing. Others may read it.
type writer struct {
	path string
	pid  int
}

// CodexLiveLogRoot is where the terminal of Codex keeps a log for each of its processes. The log
// has the text of a message piece by piece.
func CodexLiveLogRoot(dir string) string { return filepath.Join(dir, "log", "tui") }

// OpenFile is a file that a process has open. The link leads to it, on Linux even when the file was
// deleted, as another Codex does with a log that got nothing new for days.
type OpenFile struct{ Path, Link string }
