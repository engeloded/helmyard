package watcher

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// maxMessage bounds what is kept of a message: what an agent asks for stands at its end.
const maxMessage = 4 << 10

// applyMessage keeps the last text the agent wrote to the user: that of Claude's assistant
// line, or the answer in Codex's completion event.
func (f *facts) applyMessage(l line, at time.Time) {
	var text string
	switch {
	case l.Type == "event_msg" && l.Payload.Type == "task_complete":
		text = l.Payload.LastAgentMessage
	case l.Type == "assistant":
		var content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(l.Message.Content, &content) != nil {
			return
		}
		var texts []string
		for _, c := range content {
			if c.Type == "text" {
				texts = append(texts, c.Text)
			}
		}
		text = strings.Join(texts, "\n")
	}
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	if len(text) > maxMessage {
		text = strings.ToValidUTF8(text[len(text)-maxMessage:], "")
	}
	f.last, f.lastAt = text, at
}

// clone lets a later read add to the facts without changing what was handed out.
func (f *facts) clone() *facts {
	out := *f
	out.asks, out.calls = slices.Clone(f.asks), slices.Clone(f.calls)
	out.work = f.work.clone()
	return &out
}
