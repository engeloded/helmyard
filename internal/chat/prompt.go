package chat

import "bytes"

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

// promptBefore looks for the last message of the user before that place, nil when there is none.
func (r *reading) promptBefore(older string) (*Prompt, error) {
	c, err := parseCursor(older)
	if err != nil || c.within {
		return nil, nil // there is no page before, or its end is in a line that is too long to read
	}
	var found *Prompt
	err = linesBefore(r.f, c.offset, func(offset int64, raw []byte) bool {
		if int64(len(raw)) > r.lim.read || !holdsMark(raw) {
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

func holdsMark(raw []byte) bool {
	for _, mark := range promptMarks {
		if bytes.Contains(raw, mark) {
			return true
		}
	}
	return false
}
