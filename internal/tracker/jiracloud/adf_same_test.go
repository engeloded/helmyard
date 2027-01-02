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

// What was typed as plain text is shown as it was typed, and a date is not lost.
func TestPlainTextStaysPlain(t *testing.T) {
	for typed, want := range map[string]string{
		"- not a list":        `\- not a list`,
		"+ nor this":          `\+ nor this`,
		"1. nor this":         `1\. nor this`,
		"12) nor this":        `12\) nor this`,
		"---":                 `\---`,
		"- - -":               `\- - -`,
		"Title\n===":          "Title  \n\\===",
		"a &amp; b &#38; c":   `a \&amp; b &\#38; c`,
		"a - b, 1.5 and -x &": "a - b, 1.5 and -x &",
	} {
		raw, err := json.Marshal(document(typed))
		if err != nil {
			t.Fatal(err)
		}
		if got := markdown(raw); got != want {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
		if !same(raw, document(typed)) {
			t.Errorf("%q is not the same as itself", typed)
		}
	}
	dated := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"by "},{"type":"date","attrs":{"timestamp":"1582152559000"}}]}]}`
	if got := markdown(json.RawMessage(dated)); got != "by 2020-02-19" {
		t.Errorf("%q", got)
	}
}
