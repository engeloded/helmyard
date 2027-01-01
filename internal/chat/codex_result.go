package chat

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// exitCode is how a command of Codex ended. A new version can write the number as a text.
type exitCode struct {
	code int
	odd  bool // there, but no number
}

func (e *exitCode) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		text = string(raw)
	}
	code, err := strconv.Atoi(text)
	e.code, e.odd = code, err != nil
	return nil
}

// codexMCP is a call of a tool of an MCP server, with an entry after it for what of its result
// cannot be shown.
func codexMCP(item codexItem) []Entry {
	text, photos, lost := codexMCPResult(item.Result)
	r := codexOutput(item, text)
	if r.Status == StatusFailed && (len(item.Result) == 0 || string(item.Result) == "null") {
		reason := codexError(item.Error)
		if reason == "" {
			lost = []Entry{unknownEntry(UnknownShape)}
		}
		r = codexOutput(item, reason)
	}
	e := Entry{Kind: KindTool, Tool: newTool(item.ID, VerbOther, item.Server+": "+item.Tool), Result: r, photos: photos}
	if item.Server == "" || item.Tool == "" { // half a name
		lost = append(lost, unknownEntry(UnknownShape))
	}
	return append([]Entry{e}, lost...)
}

// codexError is why a call failed: a text, or a message, "" for neither.
func codexError(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var failure struct {
		Message string `json:"message"`
	}
	decode(raw, &failure)
	return failure.Message
}

// codexMCPResult reads what a server gave back: a text, or blocks of content.
func codexMCPResult(raw json.RawMessage) (text string, photos []photo, lost []Entry) {
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &text) == nil {
		return text, nil, nil
	}
	var result struct {
		Content    json.RawMessage `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
	}
	decode(raw, &result)
	if json.Unmarshal(result.Content, &text) == nil && string(result.Content) != "null" {
		return text, nil, nil
	}
	var blocks []struct {
		Type     string `json:"type"`
		Text     words  `json:"text"`
		Data     string `json:"data"`
		MimeType string `json:"mimeType"`
	}
	// Content that is no list, or none at all, says nothing that can be shown.
	if ok, _ := decode(result.Content, &blocks); !ok || blocks == nil {
		return "", nil, []Entry{unknownEntry(UnknownShape)}
	}
	var texts []string
	for _, b := range blocks {
		switch {
		case b.Text.found:
			if b.Text.text != "" {
				texts = append(texts, b.Text.text)
			}
		case b.Type == "image" && b.Data != "" && slices.Contains(photoTypes, b.MimeType):
			photos = append(photos, photo{b.MimeType, b.Data})
		case b.Type == "" || b.Type == "text" || b.Type == "image":
			lost = []Entry{unknownEntry(UnknownShape)}
		default:
			lost = []Entry{unknownBlock(codexName, b.Type)}
		}
	}
	// A server can give its answer only as data.
	if len(blocks) == 0 && len(result.Structured) > 0 && string(result.Structured) != "null" {
		lost = []Entry{unknownEntry(UnknownShape)}
	}
	return strings.Join(texts, "\n"), photos, lost
}
