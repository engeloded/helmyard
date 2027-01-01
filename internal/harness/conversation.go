package harness

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/engeloded/sessionbay/internal/store"
)

// ConfigDirEnv is the variable that moves the folder in which the agent keeps its files.
func ConfigDirEnv(h store.Harness) string {
	if h == store.HarnessCodex {
		return "CODEX_HOME"
	}
	return "CLAUDE_CONFIG_DIR"
}

// DefaultConfigDir is that folder when the variable is not set.
func DefaultConfigDir(h store.Harness, home string) string {
	if h == store.HarnessCodex {
		return filepath.Join(home, ".codex")
	}
	return filepath.Join(home, ".claude")
}

// Lookup is the process that has a conversation open, 0 for none.
type Lookup func(h store.Harness, dir, conversationID string) (int, error)

// OpenIn is one Lookup, for a single conversation.
func OpenIn(h store.Harness, dir, conversationID string) (int, error) {
	return NewLookup()(h, dir, conversationID)
}

// OpenNow is the process of each conversation of the agent that is open, for a list: every process
// is looked at once, and one that cannot be read is left out. Before a conversation is opened,
// OpenIn has to be asked.
func OpenNow(h store.Harness, dir string) map[string]int {
	out := map[string]int{}
	if h != store.HarnessCodex {
		_ = claudeProcesses(dir, func(p ClaudeProcess, err error) (bool, error) {
			if err == nil {
				out[p.Conversation] = p.PID
			}
			return true, nil
		})
		return out
	}
	writers, _ := codexWriters()
	root := codexSessions(dir) + "/"
	for _, w := range writers {
		if id, _ := CodexRolloutName(w.path); id != "" && strings.HasPrefix(w.path, root) {
			out[id] = w.pid
		}
	}
	return out
}

// NewLookup answers for many conversations. For Codex every process has to be looked at,
// which is done once, when first needed: the answers are as of then.
func NewLookup() Lookup {
	scan := sync.OnceValues(codexWriters)
	return func(h store.Harness, dir, conversationID string) (int, error) {
		switch {
		case conversationID == "":
			return 0, nil
		case h != store.HarnessCodex:
			return claudeOpenIn(dir, conversationID)
		}
		writers, err := scan()
		if err != nil {
			return 0, err
		}
		root := codexSessions(dir) + "/"
		for _, w := range writers {
			if named, _ := CodexRolloutName(w.path); named == conversationID && strings.HasPrefix(w.path, root) {
				return w.pid, nil
			}
		}
		return 0, nil
	}
}

// Transcript is the file of a conversation, "" when there is none yet.
func Transcript(h store.Harness, dir, conversationID string) (string, error) {
	if conversationID == "" {
		return "", nil
	}
	if h == store.HarnessCodex {
		return CodexRollout(codexSessions(dir), conversationID)
	}
	return claudeTranscript(dir, conversationID)
}
