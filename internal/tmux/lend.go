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
	// when that has changed, as after another terminal was opened, and says so: what runs there draws itself anew
	// then. It has to come every KeepRows.
	Keep func() (resized bool, err error)
	// GiveBack gives the window the size of its terminal again. It can be called more than once.
	GiveBack func() error
}

// KeepRows is how often a loan has to be kept, well before tmux ends it.
const KeepRows = 2 * time.Second

// canLend is what is asked of a pane before a loan, and then whether it is alone from the top of its window
// to the bottom. A pane above or below another one gets only a part of what its window grows by, and the
// panes would not be as before after it. A border with the name of the pane makes it lower than its
// window, by the last number.
const canLend = "#{&&:#{session_attached},#{==:#{pane_in_mode},0}} #{&&:#{pane_at_top},#{pane_at_bottom}} #{pane_height} #{pane_width} #{e|-:#{window_height},#{pane_height}}"

// lentPane is what canLend tells of a pane.
type lentPane struct{ free, alone, rows, cols, border int }

func (s *Server) lentPane(ctx context.Context, pane Pane) (p lentPane, err error) {
	out, err := s.ask(ctx, "display-message", "-p", "-t", pane.ID, canLend)
	if err != nil {
		return p, fmt.Errorf("tmux: lend rows: %w", err)
	}
	if _, err := fmt.Sscan(out, &p.free, &p.alone, &p.rows, &p.cols, &p.border); err != nil {
		return p, fmt.Errorf("tmux: lend rows: unexpected %q: %w", out, err)
	}
	return p, nil
}

// LendRows is BorrowRows for longer, and at the width of the pane: a window with fewer rows than needed gets
// as many as high says. The loan lasts until GiveBack, or borrowedFor after the last Keep. It is nil when
// there are enough, when nobody has the window open, when somebody reads back there or when it is split.
// While somebody types there it is ErrInUse.
func (s *Server) LendRows(ctx context.Context, pane Pane, needed, high func(cols int) int) (*RowLoan, error) {
	if !validPane.MatchString(pane.ID) {
		return nil, fmt.Errorf("tmux: %q is not an exact pane", pane.ID)
	}
	ctx = context.WithoutCancel(ctx)
	p, err := s.lentPane(ctx, pane)
	if err != nil || p.free == 0 || p.alone == 0 || p.rows >= needed(p.cols) {
		return nil, err
	}
	if err := s.quiet(ctx, pane); err != nil {
		return nil, err
	}
	window, err := s.windowOf(ctx, pane)
	if err != nil {
		return nil, err
	}
	// The look and the loan are one step in tmux.
	free := fmt.Sprintf("#{&&:#{&&:#{session_attached},#{==:#{pane_in_mode},0}},#{e|<:#{window_height},%d}}", needed(p.cols)+p.border)
	hidden := s.lend(window)
	out, err := s.borrow(ctx, pane, free, high(p.cols)+p.border)
	if err != nil || out == "" {
		hidden.back()
		return nil, err
	}
	return &RowLoan{
		Keep: func() (bool, error) {
			if !hidden.renew() { // it came too late, and the viewers see the window again
				hidden = s.lend(window)
			}
			return s.keep(ctx, pane, high)
		},
		GiveBack: func() error {
			defer hidden.back()
			return s.giveBack(ctx, pane, window)
		},
	}, nil
}

// keep renews a loan. A window that is high enough is not resized, even to the size that it has: tmux would
// show a zoomed pane small for a moment.
func (s *Server) keep(ctx context.Context, pane Pane, high func(cols int) int) (resized bool, err error) {
	p, err := s.lentPane(ctx, pane)
	if err != nil {
		return false, err
	}
	rows := high(p.cols)
	if p.alone == 1 { // else the rest is other panes, which came during the loan
		rows += p.border
	}
	if p.rows+p.border >= rows {
		rows = 0
	}
	_, err = s.borrow(ctx, pane, "1", rows)
	return rows > 0 && err == nil, err
}

// borrow makes the window that high if tmux finds the condition true, and says so. With 0 rows the window
// keeps its size. tmux takes the rows back by itself after borrowedFor, unless another loan has taken the
// place of this one.
func (s *Server) borrow(ctx context.Context, pane Pane, condition string, rows int) (string, error) {
	// The name keeps the timer of an earlier loan from ending this one.
	name := rand.Text()
	resize := ""
	if rows > 0 {
		resize = fmt.Sprintf("resize-window -t %s -y %d ; ", pane.ID, rows)
	}
	// The timer comes first, so that nothing is borrowed without it. tmux reads its command twice, hence
	// the doubled marks.
	command := fmt.Sprintf(`set-option -w -t %[1]s %[2]s %[3]s ; run-shell -b -d %[4]d -C 'if-shell -F -t %[1]s "##{==:##{%[2]s},%[3]s}" "%[5]s"' ; %[6]sdisplay-message -p borrowed`,
		pane.ID, borrowedOption, name, int(borrowedFor.Seconds()), backCommand(pane), resize)
	out, err := s.ask(ctx, "if-shell", "-F", "-t", pane.ID, condition, command)
	if err != nil {
		// tmux may have done it all the same.
		window, _ := s.windowOf(ctx, pane) // without it a pinned size is not restored here
		return "", errors.Join(fmt.Errorf("tmux: borrow rows: %w", err), s.giveBack(ctx, pane, window))
	}
	return out, nil
}
