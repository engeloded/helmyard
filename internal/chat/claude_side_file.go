package chat

import (
	"bytes"
	"encoding/json"
	"strings"
)

// claudeBeside follows whether the plan in Claude's pane waits for the user. Its file has one
// place for each conversation, so no line has to name it.
func claudeBeside(at beside, raw []byte) beside {
	isState, isStart := bytes.Contains(raw, []byte(`"isWaiting"`)), bytes.Contains(raw, []byte(StartPlan))
	if !isState && !isStart {
		return at
	}
	var l struct {
		claudeLine
		PluginRow struct {
			Plugin string `json:"plugin"`
			Data   struct {
				Key   string `json:"key"`
				Value any    `json:"value"`
			} `json:"data"`
		} `json:"pluginRow"`
	}
	if json.Unmarshal(raw, &l) != nil || l.IsSidechain {
		return at
	}
	switch {
	case l.Type == "system" && l.PluginRow.Plugin == "cc-plugin-plan" && l.PluginRow.Data.Key == "isWaiting":
		at.waiting = l.PluginRow.Data.Value == true
	case l.Type == "user" && !l.IsMeta:
		var said []string
		for _, b := range claudeBlocks(l.Message.Content) {
			if b.Type == "text" {
				said = append(said, b.Text)
			}
		}
		// The pane says so itself, but only when the turn is over.
		if strings.TrimSpace(strings.Join(said, "")) == StartPlan {
			at.waiting = false
		}
	}
	return at
}
