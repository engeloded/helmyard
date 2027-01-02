package tmux

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// foundOption keeps the history-limit that is the user's own or tmux's, and setOption the one
// SessionBay set last. A limit that differs from that one is the user's, set since. So a
// setting that is lowered later takes effect, and so does a reloaded tmux.conf.
const (
	foundOption = "@sessionbay_found_history_limit"
	setOption   = "@sessionbay_set_history_limit"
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
	// The server's own values: a format would give those of the session that tmux takes for
	// the current one. The options are empty, and print nothing, until SessionBay has set a limit.
	out, err := s.ask(ctx, "show-options", "-gv", "history-limit",
		";", "display-message", "-p", "set", ";", "show-options", "-gqv", setOption,
		";", "display-message", "-p", "found", ";", "show-options", "-gqv", foundOption)
	if err != nil {
		return fmt.Errorf("tmux: read the history limit: %w", err)
	}
	current, rest, ok := strings.Cut(out, "\nset\n")
	set, found, also := strings.Cut(rest, "found\n")
	if !ok || !also {
		return fmt.Errorf("tmux: unexpected history limit %q", out)
	}
	set, found = strings.TrimSpace(set), strings.TrimSpace(found)
	if current != set {
		found = current
	}
	users, err := strconv.Atoi(found)
	if err != nil {
		return fmt.Errorf("tmux: unexpected history limit %q: %w", found, err)
	}
	limit := strconv.Itoa(max(users, s.historyLimit))
	if limit != current {
		if err := s.pinHistory(ctx, current); err != nil {
			return err
		}
	}
	_, err = s.ask(ctx, "set-option", "-g", foundOption, found,
		";", "set-option", "-g", setOption, limit,
		";", "set-option", "-g", "history-limit", limit)
	if err != nil {
		return fmt.Errorf("tmux: set the history limit: %w", err)
	}
	return nil
}

// pinHistory gives the sessions that run already a history-limit of their own. From tmux 3.7
// a changed limit applies to panes that exist, and a lower one throws their oldest lines away.
func (s *Server) pinHistory(ctx context.Context, limit string) error {
	out, err := s.ask(ctx, "list-sessions", "-F", "#{session_id}")
	if err != nil {
		return fmt.Errorf("tmux: list the sessions: %w", err)
	}
	var args []string
	for _, id := range strings.Fields(out) {
		// -o keeps the limit a session got before; -q then makes that no error.
		args = append(args, "set-option", "-oq", "-t", id, "history-limit", limit, ";")
	}
	if len(args) == 0 {
		return nil
	}
	if _, err := s.ask(ctx, args[:len(args)-1]...); err != nil {
		return fmt.Errorf("tmux: keep the history limit of the sessions: %w", err)
	}
	return nil
}
