package chat

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// planName finds "plan" as a word of its own in the name of a file.
var planName = regexp.MustCompile(`(?:^|[^A-Za-z])(?i:plan)(?:[^A-Za-z]|$)|Plan(?:[^a-z]|$)`)

// codexBeside follows which file Codex has opened in its sidebar. Codex does not say that a plan
// waits, so it does until the user says anything but a comment on it. Opened again it waits only
// when it was written since.
func codexBeside(at beside, raw []byte) beside {
	isOpened, isSaid := bytes.Contains(raw, []byte(`"open_in_codex"`)), bytes.Contains(raw, []byte(`"UserMessage"`))
	if !isOpened && !isSaid && !bytes.Contains(raw, []byte(`"turn_context"`)) && !bytes.Contains(raw, []byte(`"session_meta"`)) {
		return at
	}
	var l struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Payload   struct {
			Type string    `json:"type"`
			Cwd  string    `json:"cwd"`
			Item codexItem `json:"item"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &l) != nil {
		return at
	}
	if l.Type == "turn_context" || l.Type == "session_meta" {
		at.cwd = cmp.Or(l.Payload.Cwd, at.cwd)
		return at
	}
	if l.Type != "event_msg" || l.Payload.Type != "item_completed" {
		return at
	}
	switch item := l.Payload.Item; {
	case item.Type == "McpToolCall" && item.Server == "codex_tui" && item.Tool == "open_in_codex" && item.Status == "completed":
		var arguments struct {
			Target struct {
				Type string `json:"type"`
				Path string `json:"path"`
			} `json:"target"`
		}
		if json.Unmarshal(item.Arguments, &arguments) != nil {
			return beside{cwd: at.cwd, answered: at.answered}
		}
		target := arguments.Target
		if target.Type != "file" || target.Path == "" || at.cwd == "" {
			return beside{cwd: at.cwd, answered: at.answered}
		}
		return beside{cwd: at.cwd, answered: at.answered, folder: at.cwd, name: target.Path, plan: planName.MatchString(filepath.Base(target.Path)), waiting: true}
	case item.Type == "UserMessage":
		var said []string
		for _, part := range item.Content {
			said = append(said, part.Text.text)
		}
		if strings.HasPrefix(strings.Join(said, ""), OnPlan) {
			return at
		}
		at.waiting = false
		if at.plan {
			answered := maps.Clone(at.answered)
			if answered == nil {
				answered = map[string]time.Time{}
			}
			answered[at.path()] = l.Timestamp
			at.answered = answered
		}
	}
	return at
}
