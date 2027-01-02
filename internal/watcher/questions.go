package watcher

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/marker"
)

const (
	questionTool = "AskUserQuestion"
	// askSettle is how long after a question its own line may still be written. It is
	// shorter than any answer takes.
	askSettle = 2 * time.Second
	// askSkew is how long before its hook a call without a known id can have been made.
	askSkew = 10 * time.Second
)

// toolCall is one call of any tool.
type toolCall struct{ id, name string }

// askCall is one question in a transcript, and whether its result followed.
type askCall struct {
	id       string
	at       time.Time
	answered bool
}

func (f *facts) applyQuestions(l line, at time.Time) {
	if l.Type != "assistant" && l.Type != "user" || !bytes.Contains(l.Message.Content, []byte(`"tool_`)) {
		return
	}
	var blocks []struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		Name      string `json:"name"`
		ToolUseID string `json:"tool_use_id"`
	}
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if l.Type == "assistant" && b.Type == "tool_use" {
			f.calls = append(f.calls, toolCall{id: b.ID, name: b.Name})
		} else if b.Type == "tool_result" {
			f.calls = slices.DeleteFunc(f.calls, func(call toolCall) bool { return call.id == b.ToolUseID })
		}
		switch {
		case l.Type == "assistant" && b.Type == "tool_use" && b.Name == questionTool:
			f.asks = append(f.asks, askCall{id: b.ID, at: at})
		case l.Type == "user" && b.Type == "tool_result":
			if i := slices.IndexFunc(f.asks, func(a askCall) bool { return a.id == b.ToolUseID }); i >= 0 {
				f.asks[i].answered = true
			}
		}
	}
}

// answered reports that the transcript holds the answer to the question, or shows the
// session past it. A rejected question has a result too.
func (f *facts) answered(q marker.Asked) bool {
	i := slices.IndexFunc(f.asks, func(a askCall) bool {
		if q.ID != "" {
			return a.id == q.ID
		}
		return !a.at.Before(q.At.Add(-askSkew)) && !a.at.After(q.At.Add(askSettle))
	})
	if i < 0 {
		// Its line is not written yet, or the transcript was rewritten.
		return f.activity.After(q.At.Add(askSettle))
	}
	return f.asks[i].answered || i < len(f.asks)-1
}
