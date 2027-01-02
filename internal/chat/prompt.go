package chat

import (
	"bytes"
	"slices"
)

// Prompt is the message of the user that a page goes on from: the last one before it. One turn can
// be far longer than a page, which then holds nothing that the user wrote.
type Prompt struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// maxPromptText is more than the line that shows it has room for.
const maxPromptText = 200

// promptMarks are in every line that can hold a message of the user, of either agent.
var promptMarks = [][]byte{[]byte(`"user"`), []byte(`"queued_command"`), []byte(`"local_command"`), []byte(`"UserMessage"`), []byte(`"user_shell"`)}

// PromptBefore looks for the last message of the user before a page, whose Older cursor it gets.
// It is nil when there is none. It can read far back, so only who shows it asks for it.
func PromptBefore(file File, older string) (*Prompt, error) {
	if older == "" {
		return nil, nil
	}
	r, err := open(file, chatPageLimits(file))
	if err != nil {
		return nil, err
	}
	defer r.f.Close()
	c, err := r.find(older)
	if err != nil {
		return nil, err
	}
	var found *Prompt
	// The end of a line that is too long to read is no whole line, and is left out.
	err = linesBefore(r.f, c.offset, func(offset int64, raw []byte) bool {
		if int64(len(raw)) > r.lim.read || !canBeAsked(raw) {
			return true
		}
		entries := r.parse(bytes.TrimSpace(raw)).entries
		for i := len(entries) - 1; i >= 0; i-- {
			if e := entries[i]; e.Kind == KindUser && e.From == "" {
				text, _ := head(OneLine(e.Text), maxPromptText)
				found = &Prompt{ID: entryID(offset, i), Text: text}
				return false
			}
		}
		return true
	})
	return found, err
}

// canBeAsked says which lines are worth parsing. Most of a long turn is results of calls, and of
// those only a refusal holds words of the user.
func canBeAsked(raw []byte) bool {
	if bytes.Contains(raw, []byte(`"tool_result"`)) && !bytes.Contains(raw, []byte("the user said")) {
		return false
	}
	return slices.ContainsFunc(promptMarks, func(mark []byte) bool { return bytes.Contains(raw, mark) })
}
