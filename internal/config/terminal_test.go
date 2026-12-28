package config

import (
	"slices"
	"testing"
)

func TestTerminalDefaults(t *testing.T) {
	for _, text := range []string{"", "terminal: {}\n", "theme: {palette: iris}\n"} {
		want := Terminal{View: TerminalViewOwn, HistoryLimit: 50000, AgentScreen: AgentScreenNormal}
		if got := loaded(t, text).Terminal; got != want {
			t.Errorf("%q: %+v, want %+v", text, got, want)
		}
	}
}

func TestTerminalGiven(t *testing.T) {
	got := loaded(t, "terminal: {view: tmux, history_limit: 200000, agent_screen: agent}\n").Terminal
	if want := (Terminal{View: TerminalViewTmux, HistoryLimit: 200000, AgentScreen: AgentScreenAgent}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	// The settings page writes what was typed as text.
	for text, want := range map[string]int{`"60000"`: 60000, "2000": 2000, "1000000": 1000000} {
		if got := loaded(t, "terminal: {history_limit: "+text+"}\n").Terminal.HistoryLimit; got != want {
			t.Errorf("%s: %d, want %d", text, got, want)
		}
	}
}

func TestTerminalRefused(t *testing.T) {
	const limit = "config.yaml:1: terminal.history_limit: needs a whole number from 2000 to 1000000"
	for text, want := range map[string]string{
		"terminal: {view: xterm}":            `config.yaml:1: terminal.view: "xterm" is not one of own, tmux`,
		"terminal: {agent_screen: full}":     `config.yaml:1: terminal.agent_screen: "full" is not one of normal, agent`,
		"terminal: {history_limit: 1999}":    limit,
		"terminal: {history_limit: 1000001}": limit,
		"terminal: {history_limit: -1}":      limit,
		"terminal: {history_limit: 5e4}":     limit,
		"terminal: {history_limit: lots}":    limit,
		"terminal: {history_limit: true}":    limit,
		"terminal: {history_limit: [50000]}": limit,
		"terminal: {history_limit: }":        limit,
		"terminal: {colour: fern}":           "config.yaml:1: terminal.colour: unknown key",
		"terminal: tmux":                     "config.yaml:1: terminal: needs a mapping",
	} {
		_, err := Parse([]byte(text+"\n"), "config.yaml", "/h")
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", text, err, want)
		}
	}
}

func TestTerminalSettings(t *testing.T) {
	c := loaded(t, "terminal: {view: tmux}\n")
	if got, want := c.Settings().Terminal, (TerminalSettings{View: "tmux", HistoryLimit: 50000, AgentScreen: "normal"}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got, err := Changed(loaded(t, ""), c); err != nil || !slices.Equal(got, []string{"terminal"}) {
		t.Errorf("%v %v", got, err)
	}
}
