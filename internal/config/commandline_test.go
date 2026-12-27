package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestACommandCanBeWrittenAsOneLine(t *testing.T) {
	for line, want := range map[string][]string{
		"wrapper --harness claude":       {"wrapper", "--harness", "claude"},
		`  "/a b/c"  'd e' f\ g "h\"i" `: {"/a b/c", "d e", "f g", `h"i`},
		`a "" 'x\y' $HOME`:               {"a", "", `x\y`, "$HOME"},
		"":                               nil,
	} {
		if got, err := splitCommand(line); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, %v", line, got, err)
		}
	}
	if _, err := splitCommand(`a "b`); err == nil {
		t.Error("an unclosed quote")
	}

	c, err := Parse([]byte("agents:\n  a:\n    harness: claude\n    command: wrapper --harness claude\nshell: bash -l\n"), "/h/config.yaml", "/h")
	if err != nil || !reflect.DeepEqual(c.Agents[0].Command, []string{"wrapper", "--harness", "claude"}) || !reflect.DeepEqual(c.Shell, []string{"bash", "-l"}) {
		t.Fatal(c, err)
	}
	for _, wrong := range []string{`'a "b'`, `""`, `./a b`} {
		_, err := Parse([]byte("shell: "+wrong+"\n"), "/h/config.yaml", "/h")
		if err == nil || !strings.Contains(err.Error(), "shell") {
			t.Error(wrong, err)
		}
	}
}
