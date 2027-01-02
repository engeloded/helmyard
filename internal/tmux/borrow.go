package tmux

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// LowRows is enough for the plan of either agent with all its choices. With so few, and at the same
	// width, what is open in a terminal moves for a moment and is as before after it, also where its
	// user had scrolled to.
	LowRows = 24
	// borrowedOption is on a window while it is borrowed, and names the loan.
	borrowedOption = "@sessionbay_borrowed"
	giveBackTries  = 3
	giveBackPause  = 100 * time.Millisecond
)

var (
	// borrowedFor is when tmux itself takes the rows back, should the daemon be gone by then.
	borrowedFor = 10 * time.Second
	// terminalQuiet is how long nobody has typed in a terminal whose window is borrowed.
	terminalQuiet = 2 * time.Second
)

// isLow is tmux's 1 for a window from which rows can be borrowed.
var isLow = fmt.Sprintf("#{&&:#{&&:#{session_attached},#{==:#{pane_in_mode},0}},#{e|<:#{window_height},%d}}", LowRows)

// ErrInUse means that somebody types in a terminal of the session now.
var ErrInUse = errors.New("tmux: somebody types in the session's terminal")

// CanBorrowRows reports that the window of the pane is lower than LowRows in a terminal that is open and
// not scrolled back. While somebody types there it is ErrInUse.
func (s *Server) CanBorrowRows(ctx context.Context, pane Pane) (bool, error) {
	if !validPane.MatchString(pane.ID) {
		return false, fmt.Errorf("tmux: %q is not an exact pane", pane.ID)
	}
	low, err := s.ask(ctx, "display-message", "-p", "-t", pane.ID, isLow)
	if err != nil {
		return false, fmt.Errorf("tmux: borrow rows: %w", err)
	}
	if strings.TrimSpace(low) != "1" {
		return false, nil
	}
	if err := s.quiet(ctx, pane); err != nil {
		return false, err
	}
	return true, nil
}

// quiet is ErrInUse while somebody types in a terminal of the pane's session.
func (s *Server) quiet(ctx context.Context, pane Pane) error {
	// tmux does not count what is typed through a stream as the activity of a client.
	if s.typedIn(pane.ID) {
		return ErrInUse
	}
	used, err := s.ask(ctx, "list-clients", "-t", pane.ID, "-F", "#{client_activity}")
	if err != nil {
		return fmt.Errorf("tmux: borrow rows: %w", err)
	}
	for _, at := range strings.Fields(used) {
		if n, err := strconv.ParseInt(at, 10, 64); err != nil || time.Since(time.Unix(n, 0)) < terminalQuiet {
			return ErrInUse
		}
	}
	return nil
}

// BorrowRows makes a lower window that somebody has open in a terminal LowRows high, at its own width,
// until giveBack. That is nil when there is nothing to borrow, see CanBorrowRows. Neither step is left half done when ctx ends.
func (s *Server) BorrowRows(ctx context.Context, pane Pane) (giveBack func() error, err error) {
	if ok, err := s.CanBorrowRows(ctx, pane); !ok {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	window, err := s.windowOf(ctx, pane)
	if err != nil {
		return nil, err
	}
	hidden := s.lend(window)
	out, err := s.borrow(ctx, pane, isLow, LowRows)
	if err != nil || out == "" {
		hidden.back()
		return nil, err
	}
	return func() error {
		defer hidden.back()
		return s.giveBack(ctx, pane, window)
	}, nil
}

func (s *Server) windowOf(ctx context.Context, pane Pane) (string, error) {
	window, err := s.ask(ctx, "display-message", "-p", "-t", pane.ID, "#{window_id}")
	if err != nil {
		return "", fmt.Errorf("tmux: borrow rows: %w", err)
	}
	return strings.TrimSpace(window), nil
}

func backCommand(pane Pane) string {
	return fmt.Sprintf("set-option -w -u -t %[1]s window-size ; set-option -w -u -t %[1]s %[2]s", pane.ID, borrowedOption)
}

// giveBack gives the window the size of its terminal again.
func (s *Server) giveBack(ctx context.Context, pane Pane, window string) error {
	// A window that was pinned to a viewer's size goes back to that, and stays pinned.
	// The lock keeps the pin as it is while it is looked at and restored.
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	restore := backCommand(pane)
	if cols, rows, ok := s.pinnedSizeLocked(window); ok {
		restore = fmt.Sprintf("resize-window -t %[1]s -x %[2]d -y %[3]d ; set-option -w -u -t %[1]s %[4]s", pane.ID, cols, rows, borrowedOption)
	}
	var err error
	for try := range giveBackTries {
		if try > 0 {
			time.Sleep(giveBackPause)
		}
		if _, err = s.ask(ctx, "if-shell", "-F", "-t", pane.ID, "1", restore); err == nil {
			return nil
		}
		if gone, _ := s.gone(err); gone {
			return nil
		}
	}
	return fmt.Errorf("tmux: give rows back: %w", err)
}
