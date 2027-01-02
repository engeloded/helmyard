package config

import (
	"strconv"

	"gopkg.in/yaml.v3"
)

// TerminalView is what shows a session's terminal in the browser.
type TerminalView string

// The views: SessionBay's own terminal, or the browser's view of a tmux client as before.
const (
	TerminalViewOwn  TerminalView = "own"
	TerminalViewTmux TerminalView = "tmux"
)

// AgentScreen says who chooses the screen that Claude Code and Codex draw on.
type AgentScreen string

// The screen modes: SessionBay starts the agents on the normal screen, so that the terminal has
// their history, or leaves it to the agent. What the user set for the agent wins either way.
const (
	AgentScreenNormal AgentScreen = "normal"
	AgentScreenAgent  AgentScreen = "agent"
)

// The lines of history of a pane. The least is what tmux keeps by itself.
const (
	DefaultHistoryLimit = 50000
	minHistoryLimit     = 2000
	maxHistoryLimit     = 1_000_000
)

// Terminal says how the sessions' terminals work.
type Terminal struct {
	View TerminalView
	// HistoryLimit is the history-limit of SessionBay's tmux server. A higher one of the user's
	// own tmux.conf stays. A session that runs already keeps its old limit.
	HistoryLimit int
	AgentScreen  AgentScreen
}

func (r *reader) terminal(n *yaml.Node, f field, t *Terminal) {
	r.mapping(n, f, keys{
		"view":          oneOf(r, &t.View, TerminalViewOwn, TerminalViewTmux),
		"history_limit": r.number(&t.HistoryLimit, minHistoryLimit, maxHistoryLimit),
		"agent_screen":  oneOf(r, &t.AgentScreen, AgentScreenNormal, AgentScreenAgent),
	})
}

// number reads a whole number of a range. The digits may be quoted, as the form of the
// settings page writes what was typed.
func (r *reader) number(to *int, least, most int) func(*yaml.Node, field) {
	return func(n *yaml.Node, f field) {
		value, err := strconv.Atoi(n.Value)
		if n.Kind != yaml.ScalarNode || err != nil || value < least || value > most {
			r.fail(n, f, "needs a whole number from %d to %d", least, most)
			return
		}
		*to = value
	}
}
