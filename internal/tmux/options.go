package tmux

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// foundOption keeps the history-limit the server had before Helmyard first set one, which is
// the user's own or tmux's. So a setting that is lowered later takes effect too.
const foundOption = "@helmyard_found_history_limit"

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
	out, err := s.ask(ctx, "display-message", "-p", "#{"+foundOption+"} #{history-limit}")
	if err != nil {
		return fmt.Errorf("tmux: read the history limit: %w", err)
	}
	found, current, _ := strings.Cut(strings.TrimRight(out, "\n"), " ")
	if found == "" {
		found = current
	}
	users, err := strconv.Atoi(found)
	if err != nil {
		return fmt.Errorf("tmux: unexpected history limit %q: %w", found, err)
	}
	_, err = s.ask(ctx, "set-option", "-g", foundOption, found,
		";", "set-option", "-g", "history-limit", strconv.Itoa(max(users, s.historyLimit)))
	if err != nil {
		return fmt.Errorf("tmux: set the history limit: %w", err)
	}
	return nil
}
