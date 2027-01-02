package marker

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

const (
	// maxPayload bounds what a hook reads; a tool's input can be large.
	maxPayload = 16 << 20
	// maxMeta bounds the first line of a Codex transcript, which holds its instructions.
	maxMeta = 2 << 20
)

// Options is what a hook knows of where it runs.
type Options struct {
	DataDir   string
	SessionID string // of the app's session, "" outside one
	ConfigDir string // the agent's
	Now       func() time.Time
}

type payload struct {
	SessionID        string          `json:"session_id"`
	Cwd              string          `json:"cwd"`
	TranscriptPath   string          `json:"transcript_path"`
	Event            string          `json:"hook_event_name"`
	ToolName         string          `json:"tool_name"`
	ToolUseID        string          `json:"tool_use_id"`
	ToolInput        json.RawMessage `json:"tool_input"`
	Message          string          `json:"message"`
	NotificationType string          `json:"notification_type"`
}

// Hook runs as an agent's hook. It reads no configuration, ledger or network, and says
// nothing whatever happens: an agent takes a hook's output and exit code as decisions.
func Hook(args []string, stdin io.Reader) {
	defer func() { _ = recover() }()
	if len(args) != 1 || args[0] != string(store.HarnessClaude) && args[0] != string(store.HarnessCodex) {
		return
	}
	h := store.Harness(args[0])
	raw, err := io.ReadAll(io.LimitReader(stdin, maxPayload))
	if err != nil {
		return
	}
	dataDir, err := appdir.DataDir()
	if err != nil {
		return
	}
	configDir := os.Getenv(harness.ConfigDirEnv(h))
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		configDir = harness.DefaultConfigDir(h, home)
	}
	_ = Report(h, raw, Options{DataDir: dataDir, SessionID: os.Getenv(tmux.SessionEnv), ConfigDir: configDir, Now: time.Now})
}

// Report writes the marker that a hook's payload calls for, if any. Only sessions of the
// app and those in the configured folders are reported.
func Report(h store.Harness, raw []byte, opts Options) error {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("marker: payload: %w", err)
	}
	if !validID.MatchString(p.SessionID) || opts.SessionID == "" && !below(p.Cwd, opts.DataDir) {
		return nil
	}
	m := Marker{
		Conversation: p.SessionID, Harness: h, Cwd: p.Cwd, ConfigDir: opts.ConfigDir, SessionID: opts.SessionID,
		Transcript: p.TranscriptPath, WrittenAt: opts.Now().UTC(),
	}
	carry := false
	switch {
	case h == store.HarnessCodex:
		ok, err := codexMarker(&m, p)
		if !ok || err != nil {
			return err
		}
	case p.Event == "PreToolUse" && p.ToolName == "AskUserQuestion":
		m.Asks, m.Prompt, m.ID = Question, questions(p.ToolInput), p.ToolUseID
	case p.Event == "Notification":
		if m.Asks = noticeKind(p.NotificationType, p.Message); m.Asks == "" {
			return nil
		}
		m.Prompt, carry = p.Message, true
	case p.Event == "Stop":
		// Claude can still go on, when another Stop hook has it do so: the watcher looks whether it did.
		m.Asks, m.Ended = Message, m.WrittenAt
	default:
		return nil
	}
	return write(Dir(opts.DataDir), m, carry)
}

// noticeKind is what a Claude notification asks. Without a type, only Claude's two known
// texts count.
func noticeKind(kind, message string) Kind {
	switch kind {
	case "permission_prompt", "elicitation_dialog", "elicitation_url_dialog", "agent_needs_input":
		return Dialog
	case "idle_prompt":
		return Message
	case "":
		switch text := strings.ToLower(message); {
		case strings.Contains(text, "claude needs your"):
			return Dialog
		case strings.Contains(text, "waiting for your input"):
			return Message
		}
	}
	return ""
}

func questions(input json.RawMessage) string {
	var in struct {
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	if json.Unmarshal(input, &in) != nil {
		return "" // it still waits for the user
	}
	var texts []string
	for _, q := range in.Questions {
		if q.Question != "" {
			texts = append(texts, q.Question)
		}
	}
	return strings.Join(texts, " | ")
}

// codexMarker fills in what a Codex hook says. ok is false when it says nothing, and for a
// conversation that was not begun in a terminal: Codex runs hooks for its own agents too.
func codexMarker(m *Marker, p payload) (ok bool, err error) {
	switch p.Event {
	case "Stop":
		m.Asks = Message
	case "PermissionRequest":
		m.Asks = Dialog
		m.Prompt = "Codex asks for permission to use " + p.ToolName
		// Never the command: it can hold a secret.
		var in struct {
			Description string `json:"description"`
		}
		if json.Unmarshal(p.ToolInput, &in) == nil && in.Description != "" {
			m.Prompt += ": " + in.Description
		}
	default:
		return false, nil
	}
	f, err := os.Open(p.TranscriptPath)
	if err != nil {
		return false, fmt.Errorf("marker: %w", err)
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxMeta)).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("marker: %w", err)
	}
	var meta struct {
		Payload struct {
			Source json.RawMessage `json:"source"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(line, &meta); err != nil {
		return false, fmt.Errorf("marker: Codex transcript: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("marker: %w", err)
	}
	m.Size = info.Size()
	return string(meta.Payload.Source) == `"cli"`, nil
}

// below reports that the folder is one of the configured ones or inside it, compared by
// whole path parts with links resolved.
func below(cwd, dataDir string) bool {
	if !filepath.IsAbs(cwd) {
		return false
	}
	real, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return false
	}
	folders, err := appdir.ReadHookFolders(dataDir)
	if err != nil {
		return false
	}
	for _, folder := range folders {
		rel, err := filepath.Rel(folder, real)
		if filepath.IsAbs(folder) && err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return true
		}
	}
	return false
}
