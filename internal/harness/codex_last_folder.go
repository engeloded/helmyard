package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// CodexLastFolder is the folder that a conversation of Codex was in last, "" when it does not say.
// Codex resumes there, and asks when it is gone.
func CodexLastFolder(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("harness: folder of a conversation: %w", err)
	}
	defer file.Close()
	folder := ""
	for in := bufio.NewReader(file); ; {
		line, err := in.ReadBytes('\n')
		if said := folderSaid(line); said != "" {
			folder = said
		}
		if errors.Is(err, io.EOF) {
			return folder, nil
		}
		if err != nil {
			return "", fmt.Errorf("harness: folder of a conversation: %w", err)
		}
	}
}

// folderSaid is the folder that a line of a rollout names: at its start, of a turn, or between two.
func folderSaid(line []byte) string {
	if !bytes.Contains(line, []byte(`"cwd"`)) {
		return ""
	}
	type setting struct {
		Cwd string `json:"cwd"`
	}
	var said struct {
		Type    string `json:"type"`
		Payload struct {
			Type string `json:"type"`
			setting
			Settings setting `json:"thread_settings"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &said) != nil {
		return "" // one that is still being written
	}
	switch {
	case said.Type == "session_meta" || said.Type == "turn_context":
		return said.Payload.Cwd
	case said.Type == "event_msg" && said.Payload.Type == "thread_settings_applied":
		return said.Payload.Settings.Cwd
	}
	return ""
}
