package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/engeloded/sessionbay/internal/store"
)

// EffortNeedsModel reports a harness that goes on with its default model, and not with that of the
// conversation, when it is told only an effort. Told neither, it keeps both.
func EffortNeedsModel(h store.Harness) bool { return h == store.HarnessCodex }

// CodexLastModel is the model that a conversation of Codex was with last, "" when it does not say.
func CodexLastModel(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("harness: model of a conversation: %w", err)
	}
	defer file.Close()
	model := ""
	for in := bufio.NewReader(file); ; {
		line, err := in.ReadBytes('\n')
		if said := modelSaid(line); said != "" {
			model = said
		}
		if errors.Is(err, io.EOF) {
			return model, nil
		}
		if err != nil {
			return "", fmt.Errorf("harness: model of a conversation: %w", err)
		}
	}
}

// modelSaid is the model that a line of a rollout sets, at the start of a turn or between two.
func modelSaid(line []byte) string {
	if !bytes.Contains(line, []byte(`"turn_context"`)) && !bytes.Contains(line, []byte(`"thread_settings_applied"`)) {
		return ""
	}
	type setting struct {
		Model string `json:"model"`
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
	case said.Type == "turn_context":
		return said.Payload.Model
	case said.Type == "event_msg" && said.Payload.Type == "thread_settings_applied":
		return said.Payload.Settings.Model
	}
	return ""
}
