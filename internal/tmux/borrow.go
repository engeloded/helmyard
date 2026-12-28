package tmux

import (
	"context"
	"crypto/rand"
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
	borrowedOption = "@helmyard_borrowed"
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
	out, err := s.ask(ctx, "display-message", "-p", "-t", pane.ID, isLow, ";", "list-clients", "-t", pane.ID, "-F", "#{client_activity}")
	if err != nil {
		return false, fmt.Errorf("tmux: borrow rows: %w", err)
	}
	low, used, _ := strings.Cut(out, "\n")
	if low != "1" {
		return false, nil
	}
	if s.typedIn(pane.ID) {
		return false, ErrInUse
	}
	for _, at := range strings.Fields(used) {
		if n, err := strconv.ParseInt(at, 10, 64); err != nil || time.Since(time.Unix(n, 0)) < terminalQuiet {
			return false, ErrInUse
		}
	}
	return true, nil
}

// BorrowRows makes a lower window that somebody has open in a terminal LowRows high, at its own width,
// until giveBack. That is nil when there is nothing to borrow, see CanBorrowRows. Neither step is left half done when ctx ends.
func (s *Server) BorrowRows(ctx context.Context, pane Pane) (giveBack func() error, err error) {
	if ok, err := s.CanBorrowRows(ctx, pane); !ok {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	window, err := s.ask(ctx, "display-message", "-p", "-t", pane.ID, "#{window_id}")
	if err != nil {
		return nil, fmt.Errorf("tmux: borrow rows: %w", err)
	}
	window = strings.TrimSpace(window)
	// The name keeps the timer of an earlier loan from ending this one.
	name := rand.Text()
	back := fmt.Sprintf("set-option -w -u -t %[1]s window-size ; set-option -w -u -t %[1]s %[2]s", pane.ID, borrowedOption)
	// The timer comes first, so that nothing is borrowed without it. tmux reads its command twice, hence
	// the doubled marks.
	borrow := fmt.Sprintf(`set-option -w -t %[1]s %[2]s %[3]s ; run-shell -b -d %[4]d -C 'if-shell -F -t %[1]s "##{==:##{%[2]s},%[3]s}" "%[5]s"' ; resize-window -t %[1]s -y %[6]d ; display-message -p borrowed`,
		pane.ID, borrowedOption, name, int(borrowedFor.Seconds()), back, LowRows)
	returned := s.lend(window)
	giveBack = func() error {
		defer returned()
		// A window that was pinned to a viewer's size goes back to that, and stays pinned.
		// The lock keeps the pin as it is while it is looked at and restored.
		s.streamsMu.Lock()
		defer s.streamsMu.Unlock()
		restore := back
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
	out, err := s.ask(ctx, "if-shell", "-F", "-t", pane.ID, isLow, borrow)
	if err != nil {
		// tmux may have done it all the same.
		return nil, errors.Join(fmt.Errorf("tmux: borrow rows: %w", err), giveBack())
	}
	if out == "" {
		returned()
		return nil, nil
	}
	return giveBack, nil
}
