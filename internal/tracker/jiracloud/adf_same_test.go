package jiracloud

import (
	"encoding/json"
	"testing"
)

// What was typed is compared to the last space: an empty column or the indentation of code is a loss too.
func TestSame(t *testing.T) {
	doc := func(parts string) json.RawMessage {
		return json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[` + parts + `]}]}`)
	}
	for name, c := range map[string]struct {
		sent, stored string
		want         bool
	}{
		"as sent":         {"a\tb\t", `{"type":"text","text":"a\tb\t"}`, true},
		"in two pieces":   {"see https://x.example", `{"type":"text","text":"see "},{"type":"text","text":"https://x.example","marks":[{"type":"link","attrs":{"href":"https://x.example"}}]}`, true},
		"no last column":  {"a\tb\t", `{"type":"text","text":"a\tb"}`, false},
		"no indentation":  {"    return x", `{"type":"text","text":"return x"}`, false},
		"one line of two": {"a\nb", `{"type":"text","text":"a"}`, false},
	} {
		if got := same(doc(c.stored), document(c.sent)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if same(nil, document("x")) {
		t.Error("nothing is the same as a text")
	}
}
