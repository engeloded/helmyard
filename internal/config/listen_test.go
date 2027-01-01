package config

import (
	"errors"
	"testing"
)

func TestSetListenKeepsTheRest(t *testing.T) {
	const address = "10.8.0.20:7171"
	for name, c := range map[string]struct{ text, want string }{
		"no file":          {"", "listen: \"10.8.0.20:7171\"\n"},
		"only a comment":   {"# mine", "# mine\nlisten: \"10.8.0.20:7171\"\n"},
		"another key":      {"tasks: {mode: off} # none\n", "tasks: {mode: off} # none\nlisten: \"10.8.0.20:7171\"\n"},
		"in its place":     {"# a\nlisten: 127.0.0.1:7171   # b\ntasks: {mode: off}\n", "# a\nlisten: \"10.8.0.20:7171\"   # b\ntasks: {mode: off}\n"},
		"in quotes":        {"listen: '[::1]:7171' # b\r\n", "listen: \"10.8.0.20:7171\" # b\r\n"},
		"in double quotes": {"listen: \"[::1]:7171\"", "listen: \"10.8.0.20:7171\""},
		"in one line":      {"{listen: 127.0.0.1:7171, tasks: {mode: off}}\n", "{listen: \"10.8.0.20:7171\", tasks: {mode: off}}\n"},
		"indented":         {"tasks:\n  mode: off\n", "tasks:\n  mode: off\nlisten: \"10.8.0.20:7171\"\n"},
	} {
		got, err := SetListen([]byte(c.text), address, "config.yaml", "/home/me")
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if again, err := SetListen(got, "[fd00::1]:7171", "config.yaml", "/home/me"); err != nil {
			t.Errorf("%s, a second time: %q, %v", name, again, err)
		}
	}
	for name, text := range map[string]string{
		"a block that has no end": "{tasks: {mode: off}}\n", "a value on more lines": "listen: >-\n  127.0.0.1:7171\n", "an end": "tasks: {mode: off}\n...\n",
	} {
		if got, err := SetListen([]byte(text), address, "config.yaml", "/home/me"); !errors.Is(err, ErrByHand) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	for text, to := range map[string]string{"nope: 1\n": address, "": "example.com:80"} {
		if got, err := SetListen([]byte(text), to, "config.yaml", "/home/me"); err == nil || errors.Is(err, ErrByHand) {
			t.Errorf("%q: %q, %v", text, got, err)
		}
	}
}
