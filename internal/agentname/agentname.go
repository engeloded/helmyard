// Package agentname hands the name of a session over to Claude: the daemon leaves it in a small file
// for each session, and a hook of Claude answers the user's next message with it. That costs no
// tokens, since the name goes neither into the conversation nor to the model.
package agentname

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// maxPayload bounds what the hook reads; a message of the user can be large.
const maxPayload = 16 << 20

var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// Handover is a name that a conversation of Claude is still to get.
type Handover struct {
	Conversation string `json:"conversation"`
	// Over is what the conversation is called now, "" for nothing. The name replaces only that one.
	Over string `json:"over"`
	Name string `json:"name"`
}

func path(dataDir, sessionID string) (string, error) {
	if !validID.MatchString(sessionID) {
		return "", errors.New("agentname: this is no session's id")
	}
	return filepath.Join(dataDir, "names", sessionID+".json"), nil
}

// Write replaces what waits for the session, in one step. It writes nothing when that is what waits
// already.
func Write(dataDir, sessionID string, handover Handover) (err error) {
	file, err := path(dataDir, sessionID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(handover)
	if err != nil {
		return fmt.Errorf("agentname: %w", err)
	}
	if now, err := os.ReadFile(file); err == nil && bytes.Equal(now, raw) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return fmt.Errorf("agentname: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".name-*") // mode 0600
	if err != nil {
		return fmt.Errorf("agentname: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("agentname: %w", err)
	}
	return os.Rename(f.Name(), file)
}

// Remove drops what waits for the session, if anything.
func Remove(dataDir, sessionID string) error {
	file, err := path(dataDir, sessionID)
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("agentname: %w", err)
	}
	return nil
}

// Files are the names in the folder that Write made, which a purge deletes. A link or a file of the
// user's is none.
func Files(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, fmt.Errorf("agentname: %w", err)
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() {
			continue
		}
		id, isJSON := strings.CutSuffix(name, ".json")
		if strings.HasPrefix(name, ".name-") || isJSON && validID.MatchString(id) && isHandover(filepath.Join(folder, name)) {
			names = append(names, name)
		}
	}
	return names, nil
}

func isHandover(file string) bool {
	raw, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	var found map[string]json.RawMessage
	if json.Unmarshal(raw, &found) != nil {
		return false
	}
	for _, key := range []string{"conversation", "over", "name"} { // Write leaves out none
		if found[key] == nil {
			return false
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&Handover{}) == nil
}

// Hook runs as Claude's hook for a message of the user. It reads no configuration, ledger or
// network, never fails, and prints nothing but a name to give.
func Hook(stdin io.Reader, stdout io.Writer) {
	defer func() { _ = recover() }()
	dataDir, err := appdir.DataDir()
	if err != nil {
		return
	}
	Answer(dataDir, os.Getenv(tmux.SessionEnv), stdin, stdout)
}

// Answer writes the hook's answer for the session, or nothing. It answers only for the conversation
// that the name is meant for, and only while that has the name it had: whatever was renamed since
// is newer. The message itself is not looked at.
func Answer(dataDir, sessionID string, stdin io.Reader, stdout io.Writer) {
	file, err := path(dataDir, sessionID)
	if err != nil {
		return
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var waiting Handover
	if json.Unmarshal(raw, &waiting) != nil || waiting.Name == "" || waiting.Conversation == "" {
		return
	}
	var payload struct {
		Conversation string `json:"session_id"`
		Title        string `json:"session_title"`
	}
	if json.NewDecoder(io.LimitReader(stdin, maxPayload)).Decode(&payload) != nil ||
		payload.Conversation != waiting.Conversation || !harness.SameName(payload.Title, waiting.Over) {
		return
	}
	out, err := json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName": "UserPromptSubmit", "sessionTitle": waiting.Name,
	}})
	if err != nil {
		return
	}
	_, _ = stdout.Write(out)
}
