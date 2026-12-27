package harness

import (
	"bytes"
	"encoding/json"
)

// codexCommand tells a turn that Codex writes for a command it ran by itself, a line for the shell
// or /compact, from one on a message. Neither has to end with an answer.
type codexCommand struct {
	before       *said // what was so when the turn started
	ran, message bool
}

// commandOver reads the next line, and reports that it ends such a turn. One that failed does not
// say what it was for, so it counts as a failed turn.
func (c *codexCommand) commandOver(line []byte, last *said) bool {
	if !bytes.Contains(line, []byte(`"task_`)) && !bytes.Contains(line, []byte(`"user_shell"`)) &&
		!bytes.Contains(line, []byte(`"compacted"`)) && !bytes.Contains(line, []byte(`"UserMessage"`)) && !bytes.Contains(line, []byte(`"user_message"`)) {
		return false
	}
	var l struct {
		Type    string `json:"type"`
		Payload struct {
			Type             string          `json:"type"`
			LastAgentMessage string          `json:"last_agent_message"`
			Error            json.RawMessage `json:"error"`
			Item             struct {
				Type   string `json:"type"`
				Source string `json:"source"`
			} `json:"item"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &l) != nil {
		return false
	}
	p := l.Payload
	switch {
	case l.Type == "compacted":
		c.ran = true
	case l.Type != "event_msg":
	case p.Type == "task_started":
		*c = codexCommand{before: last}
	case p.Type == "user_message", p.Item.Type == "UserMessage":
		c.message = true
	case p.Item.Type == "CommandExecution" && p.Item.Source == "user_shell":
		c.ran = true
	case p.Type == "task_complete":
		failed := len(p.Error) > 0 && !bytes.Equal(p.Error, []byte("null"))
		// Of a turn that was cut off, with its program, nobody knows how it went.
		cutOff := c.before != nil && c.before.state == turnRuns
		return c.ran && !c.message && !failed && !cutOff && p.LastAgentMessage == ""
	}
	return false
}
