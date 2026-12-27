package chat

import (
	"slices"
	"strings"
)

// Glance is the last thing an agent did or said, short enough for a list of sessions.
type Glance struct {
	// Verb is the kind of work of a tool, "" for something the agent said.
	Verb Verb   `json:"verb,omitempty"`
	Text string `json:"text"`
}

// glanceLimits keep the read small: it happens again and again for every session that works.
var glanceLimits = limits{entries: 40, read: 64 << 10, send: 64 << 10, chunk: 64 << 10}

// maxGlance is the most of a text that Glance holds.
const maxGlance = 240

// ReadGlance reads the end of the file only. It is nil when nothing of the agent is there.
func ReadGlance(file File) (*Glance, error) {
	page, err := read(file, glanceLimits, (*reading).latest)
	if err != nil {
		return nil, err
	}
	for i := len(page.Entries) - 1; i >= 0; i-- {
		e := page.Entries[i]
		if e.Tool != nil && e.Tool.Target != "" {
			return &Glance{Verb: e.Tool.Verb, Text: clip(e.Tool.Target)}, nil
		}
		if e.Kind == KindText {
			if text := clip(lastParagraph(e.Text)); text != "" {
				return &Glance{Text: text}, nil
			}
		}
	}
	return nil, nil
}

const (
	// maxLast is the most of a last message that ReadLastMessage returns, and enoughLast what
	// makes its last paragraph stand alone. A shorter one comes with the one before it.
	maxLast    = 420
	enoughLast = 120
)

// ReadLastMessage is the end of the last thing the agent said, "" when the end of the file has none.
// Like ReadGlance it reads only that end.
func ReadLastMessage(file File) (string, error) {
	page, err := read(file, glanceLimits, (*reading).latest)
	if err != nil {
		return "", err
	}
	for _, e := range slices.Backward(page.Entries) {
		if e.Kind != KindText {
			continue
		}
		paragraphs := strings.Split(strings.TrimSpace(strings.ReplaceAll(e.Text, "\r\n", "\n")), "\n\n")
		text := ""
		for _, p := range slices.Backward(paragraphs) {
			if text = strings.TrimSpace(lastParagraph(p) + " " + text); len(text) >= enoughLast {
				break
			}
		}
		if text == "" {
			continue
		}
		short, cut := head(text, maxLast)
		if cut {
			short += "…"
		}
		return short, nil
	}
	return "", nil
}

var plain = strings.NewReplacer("**", "", "`", "")

// lastParagraph is the end of a message, where agents say how things stand, on one line and
// without the marks of Markdown.
func lastParagraph(text string) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if at := strings.LastIndex(text, "\n\n"); at >= 0 {
		text = text[at:]
	}
	return strings.TrimLeft(strings.Join(strings.Fields(plain.Replace(text)), " "), "#> ")
}

func clip(text string) string {
	short, cut := head(text, maxGlance)
	if cut {
		short += "…"
	}
	return short
}
