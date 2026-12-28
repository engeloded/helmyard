package tmux

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// foundOption keeps the history-limit that is the user's own or tmux's, and setOption the one
// Helmyard set last. A limit that differs from that one is the user's, set since. So a
// setting that is lowered later takes effect, and so does a reloaded tmux.conf.
const (
	foundOption = "@helmyard_found_history_limit"
	setOption   = "@helmyard_set_history_limit"
)

// viewArgs are the commands that let the view of an attach client scroll without a tmux.conf.
// They are set on the session, so they win over the tmux.conf the server read.
func viewArgs(name string) []string {
	return []string{
		"set-option", "-t", exactPane(name), "mouse", "on", ";",
		"set-option", "-t", exactPane(name), "status", "off",
	}
}

// keepHistory sets the server's history-limit, which a pane takes as it is made.
func (s *Server) keepHistory(ctx context.Context) error {
	if s.historyLimit == 0 {
		return nil
	}
	out, err := s.ask(ctx, "display-message", "-p", "#{history-limit} #{"+setOption+"} #{"+foundOption+"}")
	if err != nil {
		return fmt.Errorf("tmux: read the history limit: %w", err)
	}
	// The options are empty until Helmyard has set a limit.
	fields := strings.SplitN(strings.TrimRight(out, "\n"), " ", 3)
	if len(fields) != 3 {
		return fmt.Errorf("tmux: unexpected history limit %q", out)
	}
	current, set, found := fields[0], fields[1], fields[2]
	if current != set {
		found = current
	}
	users, err := strconv.Atoi(found)
	if err != nil {
		return fmt.Errorf("tmux: unexpected history limit %q: %w", found, err)
	}
	limit := strconv.Itoa(max(users, s.historyLimit))
	_, err = s.ask(ctx, "set-option", "-g", foundOption, found,
		";", "set-option", "-g", setOption, limit,
		";", "set-option", "-g", "history-limit", limit)
	if err != nil {
		return fmt.Errorf("tmux: set the history limit: %w", err)
	}
	return nil
}
