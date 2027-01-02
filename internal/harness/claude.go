package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
)

// maxAgentTree bounds the search for the agent below a pane.
const maxAgentTree = 256

func claudeProjects(dir string) string { return filepath.Join(dir, "projects") }

// ClaudeSessions is the folder in which each running Claude keeps a file about itself.
func ClaudeSessions(dir string) string { return claudeSessions(dir) }

func claudeSessions(dir string) string { return filepath.Join(dir, "sessions") }

// claudeTranscript looks for the conversation in every project's folder. How Claude names
// those is its own matter: it replaces more than separators and shortens long names. In the
// rare case of several files, the one written last is the one in use.
func claudeTranscript(dir, conversationID string) (string, error) {
	projects, err := os.ReadDir(claudeProjects(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("harness: Claude's projects: %w", err)
	}
	var newest string
	var written time.Time
	for _, project := range projects {
		path := filepath.Join(claudeProjects(dir), project.Name(), conversationID+".jsonl")
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("harness: Claude's transcript: %w", err)
		}
		if newest == "" || info.ModTime().After(written) {
			newest, written = path, info.ModTime()
		}
	}
	return newest, nil
}

// ClaudeProcess is what Claude writes down about one of its running processes.
type ClaudeProcess struct {
	PID int `json:"-"`
	// Conversation is the one the process is in now, also after /clear or /resume.
	Conversation string `json:"sessionId"`
	// ProcStart is the start time of the process, as ClaudeStart gives it.
	ProcStart string `json:"procStart"`
	// Status is "idle" while Claude waits for the user, "busy" while a turn or a shell line of the
	// user runs, or its subagents, "shell" once the turn is over and a background command runs, and
	// "waiting" for what holds the message box. An older or newer Claude can say nothing, or else.
	Status string `json:"status"`
	// WaitingFor is what is in the message box's place while the status is "waiting": a
	// "permission prompt", or a "dialog open" that the user opened, such as /model.
	WaitingFor string `json:"waitingFor"`
	// StatusUpdatedAt is since when, in Unix milliseconds.
	StatusUpdatedAt int64 `json:"statusUpdatedAt"`
	// StartedAt is when the process started, in Unix milliseconds.
	StartedAt int64 `json:"startedAt"`
	// CustomName and NameSource are what the conversation is called and who said so, see Name.
	CustomName string `json:"name"`
	NameSource string `json:"nameSource"`
}

// IdleSince is since when the process waits for the user, zero when it does not say so.
func (p ClaudeProcess) IdleSince() time.Time {
	if p.Status != "idle" || p.StatusUpdatedAt <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(p.StatusUpdatedAt)
}

// StatusSince is since when the process has its status, zero when it does not say so.
func (p ClaudeProcess) StatusSince() time.Time {
	if p.Status == "" || p.StatusUpdatedAt <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(p.StatusUpdatedAt).UTC()
}

// Busy says that a turn runs, or a shell line of the user. A background command that outlives the turn
// is the status "shell".
func (p ClaudeProcess) Busy() bool { return p.Status == "busy" }

// ClaudeWait is what holds a Claude process in place of its message box.
type ClaudeWait int

const (
	// ClaudeWaitUnknown is nothing that it tells: some screens of the user's are no wait to it.
	ClaudeWaitUnknown ClaudeWait = iota
	// ClaudeWaitRequest is what it asks the user itself.
	ClaudeWaitRequest
	// ClaudeWaitMenu is what the user opened.
	ClaudeWaitMenu
)

// Wait is what the process says that it waits for.
func (p ClaudeProcess) Wait() ClaudeWait {
	switch {
	case p.Status != "waiting":
		return ClaudeWaitUnknown
	case p.WaitingFor == "dialog open":
		return ClaudeWaitMenu
	default:
		return ClaudeWaitRequest
	}
}

// ClaudeHeldMessage is the first line of the dialog that shows a message of another session, which
// Claude has not read.
const ClaudeHeldMessage = "Held message from another session"

// ClaudeConversation is the conversation that the Claude below the pane is in, "" when none
// says so.
func ClaudeConversation(dir string, panePID int) (string, error) {
	p, err := ClaudeUnder(dir, panePID)
	return p.Conversation, err
}

// ClaudeUnder is the Claude below the pane that names its conversation, zero when none does.
// The user can change that with /clear or /resume. The search is by level, since the
// session's own agent is above any other Claude it started, and below a wrapper.
func ClaudeUnder(dir string, panePID int) (ClaudeProcess, error) {
	for level, seen := []int{panePID}, 0; len(level) > 0; {
		var below []int
		for _, pid := range level {
			if seen++; seen > maxAgentTree {
				return ClaudeProcess{}, errors.New("harness: process tree too large")
			}
			if p, err := ReadClaudeProcess(dir, pid); p.Conversation != "" || err != nil {
				return p, err
			}
			children, err := procfs.ReadChildren(pid)
			if err != nil && !procfs.Exited(err) {
				return ClaudeProcess{}, err
			}
			below = append(below, children...)
		}
		level = below
	}
	return ClaudeProcess{}, nil
}

// ReadClaudeProcess reads the file Claude keeps for each of its processes, zero when there is
// none. The file of an ended one stays behind, so its start must be that of the process that
// has the pid now. A file that cannot be read and is older than that process is such a
// leftover too: a power loss can cut one off.
func ReadClaudeProcess(dir string, pid int) (ClaudeProcess, error) {
	path := filepath.Join(claudeSessions(dir), strconv.Itoa(pid)+".json")
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ClaudeProcess{}, nil
	}
	if err != nil {
		return ClaudeProcess{}, fmt.Errorf("harness: Claude process %d: %w", pid, err)
	}
	stat, err := procfs.ReadStat(pid)
	if procfs.Exited(err) {
		return ClaudeProcess{}, nil
	}
	if err != nil {
		return ClaudeProcess{}, err
	}
	p, err := parseClaudeProcess(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ClaudeProcess{}, nil
	}
	if err != nil {
		if since, clockErr := stat.StartedAt(); clockErr == nil && info.ModTime().Before(since) {
			return ClaudeProcess{}, nil
		}
		return ClaudeProcess{}, fmt.Errorf("harness: Claude process %d: %w", pid, err)
	}
	if stat.Ended || ClaudeStart(stat.Process) != p.ProcStart {
		return ClaudeProcess{}, nil
	}
	p.PID = pid
	return p, nil
}

func parseClaudeProcess(path string) (p ClaudeProcess, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ClaudeProcess{}, err
	}
	err = json.Unmarshal(raw, &p)
	return p, err
}

func claudeOpenIn(dir, conversationID string) (int, error) {
	found := 0
	err := claudeProcesses(dir, func(p ClaudeProcess, err error) (bool, error) {
		if err == nil && p.Conversation == conversationID {
			found = p.PID
		}
		return found == 0, err
	})
	return found, err
}

// ClaudeNow is the process of each conversation that is open in the config directory, for a list: one
// that cannot be read is left out. Of two with one conversation the one with the later status counts.
func ClaudeNow(dir string) map[string]ClaudeProcess {
	out := map[string]ClaudeProcess{}
	_ = claudeProcesses(dir, func(p ClaudeProcess, err error) (bool, error) {
		if err == nil {
			if old, ok := out[p.Conversation]; !ok || p.StatusUpdatedAt > old.StatusUpdatedAt {
				out[p.Conversation] = p
			}
		}
		return true, nil
	})
	return out
}

// claudeProcesses calls each with every process that Claude has a file of, or with why it cannot be
// read, until that returns false or an error.
func claudeProcesses(dir string, each func(ClaudeProcess, error) (bool, error)) error {
	files, err := filepath.Glob(filepath.Join(claudeSessions(dir), "*.json"))
	if err != nil {
		return err
	}
	for _, file := range files {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(file), ".json"))
		if err != nil {
			continue
		}
		p, err := ReadClaudeProcess(dir, pid)
		if p.Conversation == "" && err == nil {
			continue
		}
		if more, err := each(p, err); err != nil || !more {
			return err
		}
	}
	return nil
}
