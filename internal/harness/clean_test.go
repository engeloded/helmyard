package harness

import (
	"strings"
	"testing"
	"unicode"
)

// web/src/__tests__/cleanText.test.ts holds the same cases: the page shows what the daemon types.
func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"plain\ttext\nhere ✔ 漢字":                   "plain\ttext\nhere ✔ 漢字",
		"a\r\nb\rc":                                "a\nb\nc",
		"\x1b[1;32mok\x1b[0m \x1b[2K\x1b[?25hdone": "ok done",
		"\u009b31mred\u009b0m":                     "red",
		"\x1b]0;title\x07a \x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\": "a link",
		"\u009d0;title\u009ca\x1bP1$r\x1b\\b":                        "ab",
		"a\x1b(Bb\x1b=c\x1b7d":                                       "abcd",
		"a\x00\x03\x04\x07\x08\x0b\x0c\x7f\u0085b":                   "ab",
		"a\x1b[201~b":              "ab",
		"a\u009b201~b":             "ab",
		"a\x1b[20\x1b[201~1~b":     "a201~b",
		"a\x1b\x1b[201~[201~b":     "a[201~b",
		"a\x1b\x00[201~b":          "a[201~b",
		"\x1b]0;never ended\nnext": "0;never ended\nnext",
		"a\x1b":                    "a",
		"a\xff\xfeb":               "a\uFFFDb",
	} {
		got := PlainText(in)
		if got != want {
			t.Errorf("PlainText(%q) = %q, want %q", in, got, want)
		}
		if strings.ContainsFunc(got, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) || PlainText(got) != got {
			t.Errorf("PlainText(%q) = %q is not clean", in, got)
		}
	}
}

// What only cleaning brought to the start runs nothing.
func TestAsCleaned(t *testing.T) {
	for in, want := range map[string]string{
		"/exit":              "/exit",
		"  /exit":            "  /exit",
		"!ls":                "!ls",
		"\x1b[32m/exit":      " /exit",
		"\x00!rm -rf x":      " !rm -rf x",
		"\x1b[0m\n  /model":  " \n  /model",
		"\x1b[0mhello":       "hello",
		"!\x1b[0m/x":         "!/x",
		"\x1b[0m":            "",
		"\x1b]0;t\x07!true ": " !true ",
	} {
		if got := AsCleaned(in, PlainText(in)); got != want {
			t.Errorf("AsCleaned(%q) = %q, want %q", in, got, want)
		}
	}
	if IsCommand(" /exit") {
		t.Error("a space does not keep a command back")
	}
}
