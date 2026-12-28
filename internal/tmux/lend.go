package tmux

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

// RowLoan is rows that LendRows gave to a window.
type RowLoan struct {
	// Keep has tmux wait anew before it takes the rows back by itself. It also makes the window high again
	// when that has changed, as after another terminal was opened. It has to come every KeepRows.
	Keep func() error
	// GiveBack gives the window the size of its terminal again. It can be called more than once.
	GiveBack func() error
}

// KeepRows is how often a loan has to be kept, well before tmux ends it.
const KeepRows = 2 * time.Second

// canLend is what is asked of a pane before a loan. A pane above or below another one gets only a part of
// what its window grows by, and the panes would not be as before after it. A border with the name of the
// pane makes it lower than its window, by the last number.
const canLend = "#{&&:#{&&:#{session_attached},#{==:#{pane_in_mode},0}},#{&&:#{pane_at_top},#{pane_at_bottom}}} #{pane_height} #{pane_width} #{e|-:#{window_height},#{pane_height}}"

// LendRows is BorrowRows for longer, and at the width of the pane: a window with fewer rows than needed gets
// as many as high says. The loan lasts until GiveBack, or borrowedFor after the last Keep. It is nil when
// there are enough, when nobody has the window open, when somebody reads back there or when it is split.
// While somebody types there it is ErrInUse.
func (s *Server) LendRows(ctx context.Context, pane Pane, needed, high func(cols int) int) (*RowLoan, error) {
	if !validPane.MatchString(pane.ID) {
		return nil, fmt.Errorf("tmux: %q is not an exact pane", pane.ID)
	}
	ctx = context.WithoutCancel(ctx)
	size := func() (can bool, rows, cols, border int, err error) {
		out, err := s.ask(ctx, "display-message", "-p", "-t", pane.ID, canLend)
		if err != nil {
			return false, 0, 0, 0, fmt.Errorf("tmux: lend rows: %w", err)
		}
		var free int
		if _, err := fmt.Sscan(out, &free, &rows, &cols, &border); err != nil {
			return false, 0, 0, 0, fmt.Errorf("tmux: lend rows: unexpected %q: %w", out, err)
		}
		return free == 1, rows, cols, border, nil
	}
	can, rows, cols, border, err := size()
	if err != nil || !can || rows >= needed(cols) {
		return nil, err
	}
	if err := s.quiet(ctx, pane); err != nil {
		return nil, err
	}
	giveBack := func() error { return s.giveBack(ctx, pane) }
	// The look and the loan are one step in tmux.
	free := fmt.Sprintf("#{&&:#{&&:#{session_attached},#{==:#{pane_in_mode},0}},#{e|<:#{window_height},%d}}", needed(cols)+border)
	out, err := s.borrow(ctx, pane, free, high(cols)+border)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return &RowLoan{GiveBack: giveBack, Keep: func() error {
		_, rows, cols, border, err := size()
		if err == nil {
			_, err = s.borrow(ctx, pane, "1", max(rows, high(cols))+border)
		}
		return err
	}}, nil
}

// borrow makes the window that high if tmux finds the condition true, and says so. tmux takes the rows back
// by itself after borrowedFor, unless another loan has taken the place of this one.
func (s *Server) borrow(ctx context.Context, pane Pane, condition string, rows int) (string, error) {
	// The name keeps the timer of an earlier loan from ending this one.
	name := rand.Text()
	// The timer comes first, so that nothing is borrowed without it. tmux reads its command twice, hence
	// the doubled marks.
	command := fmt.Sprintf(`set-option -w -t %[1]s %[2]s %[3]s ; run-shell -b -d %[4]d -C 'if-shell -F -t %[1]s "##{==:##{%[2]s},%[3]s}" "%[5]s"' ; resize-window -t %[1]s -y %[6]d ; display-message -p borrowed`,
		pane.ID, borrowedOption, name, int(borrowedFor.Seconds()), backCommand(pane), rows)
	out, err := s.ask(ctx, "if-shell", "-F", "-t", pane.ID, condition, command)
	if err != nil {
		// tmux may have done it all the same.
		return "", errors.Join(fmt.Errorf("tmux: borrow rows: %w", err), s.giveBack(ctx, pane))
	}
	return out, nil
}
