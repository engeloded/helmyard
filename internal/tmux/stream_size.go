package tmux

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The window of a session has one size. It is that of the viewer that holds it: the last one
// to Claim. All other streams of the session carry tmux's ignore-size flag, so tmux itself
// keeps to the holder, also after a BorrowRows. Only where a tmux of the user's own has the
// window, the size is pinned, until that one is used again.

// pinWatch is how often a pinned size is checked against the user's own tmux.
const pinWatch = 500 * time.Millisecond

// name is what tmux calls a control client.
func (c *Stream) name() string { return "client-" + strconv.Itoa(c.PID()) }

// PID is the process of the control client.
func (c *Stream) PID() int { return c.cmd.Process.Pid }

// Next waits for what the viewer's terminal is to take next. It is io.EOF once the session or
// tmux is gone, and os.ErrClosed after Close.
func (c *Stream) Next() (Frame, error) {
	f, err := c.queue.take()
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, os.ErrClosed) {
		return f, fmt.Errorf("tmux: stream of %q: %w", c.session, err)
	}
	return f, err
}

func (c *Stream) onAlternate() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paneAt.alternate
}

func (c *Stream) shown() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pane
}

func (c *Stream) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// Refresh sends a new snapshot.
func (c *Stream) Refresh() error { return c.send(c.snapshotCommand()) }

// LoadHistory sends a new snapshot with all of the history, as all later ones have.
func (c *Stream) LoadHistory() error {
	c.mu.Lock()
	c.all = true
	c.mu.Unlock()
	return c.Refresh()
}

// lookLater looks at the shown pane once the changes have rested, so that several in a row
// bring one snapshot.
func (c *Stream) lookLater() {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.closed:
	case c.timer == nil:
		c.since = time.Now()
		c.timer = time.AfterFunc(sizeSettle, c.look)
	default:
		c.timer.Reset(max(0, min(sizeSettle, time.Until(c.since.Add(sizeSettleMax)))))
	}
}

func (c *Stream) look() {
	c.mu.Lock()
	c.timer = nil
	borrowed := c.loans > 0
	c.mu.Unlock()
	if borrowed {
		return // a snapshot comes when the rows are back
	}
	// A client that cannot be written to ends by itself.
	_ = c.send("display-message -p -t " + quote(exactPane(c.session)) + " '" + c.marks("look") + " #{pane_id} #{pane_width} #{pane_height} #{alternate_on}'\n")
}

func (s *Server) register(c *Stream) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	if s.streams == nil {
		s.streams = map[string][]*Stream{}
	}
	s.streams[c.session] = append(s.streams[c.session], c)
	// Also for a viewer that yields: to the user's own tmux that is the same stuck window.
	if s.pins[c.session] == nil {
		// The window first: the session can switch to another between two questions.
		window, err := s.ask(context.Background(), "display-message", "-p", "-t", exactPane(c.session), "#{window_id}")
		if window = strings.TrimSpace(window); err == nil && s.leftPinned(context.Background(), window) {
			s.pinLocked(c.session, window)
		}
	}
}

// unregister takes a stream out. A size that was pinned for the viewer that held the window,
// or for the last one, is let go.
func (s *Server) unregister(c *Stream) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	rest := slices.DeleteFunc(s.streams[c.session], func(other *Stream) bool { return other == c })
	if len(rest) == 0 {
		delete(s.streams, c.session) // nothing to do where it never registered
	} else {
		s.streams[c.session] = rest
	}
	c.mu.Lock()
	holds := c.holds
	c.mu.Unlock()
	if holds || len(rest) == 0 {
		s.unpinLocked(c.session)
	}
}

// SetSize notes the viewer's size. The window takes it if this viewer holds the window.
func (c *Stream) SetSize(cols, rows uint16) error {
	c.server.streamsMu.Lock()
	defer c.server.streamsMu.Unlock()
	c.mu.Lock()
	c.cols, c.rows = cols, rows
	holds := c.holds
	c.mu.Unlock()
	if !holds {
		return nil
	}
	return c.takeWindowLocked()
}

// Claim gives the window this viewer's size from now on. The daemon calls it for the viewer
// that was used last, which may be after someone's own tmux.
func (c *Stream) Claim() error {
	c.server.streamsMu.Lock()
	defer c.server.streamsMu.Unlock()
	return c.takeWindowLocked()
}

func (c *Stream) takeWindowLocked() error {
	ctx := context.Background()
	c.mu.Lock()
	cols, rows, closed := int(c.cols), int(c.rows), c.closed
	c.mu.Unlock()
	if closed {
		return fmt.Errorf("tmux: size the window of %q: %w", c.session, os.ErrClosed)
	}
	for _, other := range c.server.streams[c.session] {
		if other == c {
			continue
		}
		other.mu.Lock()
		other.holds = false
		other.mu.Unlock()
		// One that is just leaving is not there to be told.
		_, _ = c.server.ask(ctx, "refresh-client", "-t", other.name(), "-f", ignoreSizeFlag)
	}
	c.mu.Lock()
	c.holds = true
	c.mu.Unlock()
	if cols <= 0 || rows <= 0 {
		return nil
	}
	target := exactPane(c.session)
	size := strconv.Itoa(cols) + "x" + strconv.Itoa(rows)
	said, err := c.server.ask(ctx, "refresh-client", "-t", c.name(), "-f", "!"+ignoreSizeFlag,
		";", "refresh-client", "-t", c.name(), "-C", size,
		";", "display-message", "-p", "-t", target, "#{window_id} #{window_width}x#{window_height}")
	if err != nil {
		return fmt.Errorf("tmux: size the window of %q: %w", c.session, err)
	}
	window, got, _ := strings.Cut(said, " ")
	pinned := c.server.leftPinned(ctx, window)
	if got == size+"\n" {
		// A pinned window has that size whoever it would follow, so it stays pinned, and
		// watched from now.
		if pinned {
			c.server.pinLocked(c.session, window)
		} else if p := c.server.pins[c.session]; p != nil {
			c.server.pinLocked(c.session, p.windows...)
		}
		return nil
	}
	// Another client is the latest one that tmux knows: a control client never is.
	if _, err := c.server.ask(ctx, "resize-window", "-t", window, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows)); err != nil {
		return fmt.Errorf("tmux: size the window of %q: %w", c.session, err)
	}
	c.server.pinLocked(c.session, window)
	return nil
}

// YieldStreams takes the window of a session from whichever stream holds it, for a client that
// tmux itself sizes the window for: one that is attached, not a stream.
func (s *Server) YieldStreams(ctx context.Context, session string) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	for _, c := range s.streams[session] {
		c.mu.Lock()
		c.holds = false
		c.mu.Unlock()
		// One that is just leaving is not there to be told.
		_, _ = s.ask(ctx, "refresh-client", "-t", c.name(), "-f", ignoreSizeFlag)
	}
	s.unpinLocked(session)
}

// pin is the size of a session's windows that resize-window holds, so that a tmux of the
// user's own that was used before the viewer does not have it.
type pin struct {
	stop    chan struct{}
	windows []string // their ids: the session may show another one by now
}

// leftPinned tells whether the window has a pinned size that no loan of rows
// explains: one that a daemon before this one left, as pins are not written down.
func (s *Server) leftPinned(ctx context.Context, target string) bool {
	out, err := s.ask(ctx, "show-options", "-w", "-q", "-v", "-t", target, "window-size",
		";", "show-options", "-w", "-q", "-v", "-t", target, borrowedOption)
	return err == nil && out == "manual\n"
}

// pinLocked notes that these windows of the session, with those noted before, are pinned, and watches until someone
// uses a tmux of their own, or none is there: then the window follows the clients again.
func (s *Server) pinLocked(session string, windows ...string) {
	if old := s.pins[session]; old != nil {
		close(old.stop)
		windows = append(windows, old.windows...)
	}
	slices.Sort(windows)
	windows = slices.Compact(windows)
	if s.pins == nil {
		s.pins = map[string]*pin{}
	}
	p, since := &pin{stop: make(chan struct{}), windows: windows}, time.Now()
	s.pins[session] = p
	go func() {
		ticker := time.NewTicker(pinWatch)
		defer ticker.Stop()
		for {
			clients, err := s.Clients(context.Background(), session)
			if err == nil && (len(clients) == 0 || slices.ContainsFunc(clients, func(other ClientInfo) bool { return other.UsedAt.Unix() > since.Unix() })) {
				break
			}
			select {
			case <-p.stop:
				return
			case <-ticker.C:
			}
		}
		s.streamsMu.Lock()
		defer s.streamsMu.Unlock()
		if s.pins[session] == p {
			s.unpinLocked(session)
		}
	}()
}

// unpinLocked lets the size of the pinned windows follow the clients again.
func (s *Server) unpinLocked(session string) {
	p := s.pins[session]
	if p == nil {
		return
	}
	close(p.stop)
	delete(s.pins, session)
	for _, window := range p.windows {
		_, err := s.ask(context.Background(), "set-option", "-w", "-u", "-t", window, "window-size")
		if err != nil {
			if _, err = s.gone(err); err != nil {
				log.Print(err)
			}
		}
	}
}

// pinnedSizeLocked is the size that a pinned window of that id is to have.
func (s *Server) pinnedSizeLocked(window string) (cols, rows uint16, ok bool) {
	for session := range s.pins {
		for _, c := range s.streams[session] {
			c.mu.Lock()
			holds := c.holds && c.paneAt.window == window
			cols, rows = c.cols, c.rows
			c.mu.Unlock()
			if holds {
				return cols, rows, true
			}
		}
	}
	return 0, 0, false
}

// lateBy is how long after borrowedFor the viewers see a window again whose rows nobody gave
// back: tmux starts to count a moment later, with the command.
const lateBy = 500 * time.Millisecond

// hiding is a window that its viewers do not see while rows of it are borrowed. All but late
// is under the server's loansMu.
type hiding struct {
	server  *Server
	window  string
	streams []*Stream
	late    *time.Timer
	over    bool
}

// lend keeps the viewers of a window from seeing it while rows of it are borrowed, also one
// that comes meanwhile, and gives them a snapshot once back says that the rows are back. tmux
// takes them back by itself after borrowedFor, and so does this, unless renew puts that off.
func (s *Server) lend(window string) *hiding {
	h := &hiding{server: s, window: window}
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	s.loansMu.Lock()
	defer s.loansMu.Unlock()
	s.loans = append(s.loans, h)
	for _, streams := range s.streams {
		for _, c := range streams {
			c.mu.Lock()
			shows := c.paneAt.window == window
			c.mu.Unlock()
			if shows {
				h.hideLocked(c)
			}
		}
	}
	h.late = time.AfterFunc(borrowedFor+lateBy, h.back)
	return h
}

func (h *hiding) hideLocked(c *Stream) {
	h.streams = append(h.streams, c)
	c.mu.Lock()
	c.loans++
	c.mu.Unlock()
	c.queue.hold()
}

// hideLoaned hides the window from a stream that comes to it during a loan.
func (s *Server) hideLoaned(c *Stream, window string) {
	s.loansMu.Lock()
	defer s.loansMu.Unlock()
	for _, h := range s.loans {
		if h.window == window && !slices.Contains(h.streams, c) {
			h.hideLocked(c)
		}
	}
}

// renew gives the loan another borrowedFor. It is false once the viewers see the window again.
func (h *hiding) renew() bool {
	h.server.loansMu.Lock()
	defer h.server.loansMu.Unlock()
	if !h.over {
		h.late.Reset(borrowedFor + lateBy)
	}
	return !h.over
}

// back shows the window to its viewers again. It can be called more than once.
func (h *hiding) back() {
	s := h.server
	s.loansMu.Lock()
	if h.over {
		s.loansMu.Unlock()
		return
	}
	h.over = true
	h.late.Stop()
	s.loans = slices.DeleteFunc(s.loans, func(other *hiding) bool { return other == h })
	var seen []*Stream
	for _, c := range h.streams {
		c.mu.Lock()
		c.loans--
		free := c.loans == 0 && !c.closed
		c.resized = false
		c.mu.Unlock()
		if free {
			c.queue.release()
			seen = append(seen, c)
		}
	}
	s.loansMu.Unlock()
	for _, c := range seen {
		_ = c.Refresh() // a client that cannot be written to ends by itself
	}
}

// Close lets the control client go, and waits for it. The session, its program and its other
// viewers go on. It can be called more than once.
func (c *Stream) Close() error {
	c.closeOnce.Do(func() {
		c.server.unregister(c)
		c.mu.Lock()
		c.closed = true
		if c.timer != nil {
			c.timer.Stop()
		}
		c.mu.Unlock()
		c.queue.close(os.ErrClosed)
		c.leave()
		select {
		case <-c.done:
		case <-time.After(streamEnd):
			c.abandon()
			<-c.done
		}
	})
	return nil
}

// leave lets the control client go, and does not wait. It asks tmux to detach it, which drops at
// once what still waits for the client. The end of its input alone would do that too, but tmux up
// to 3.8b only a moment later, and where a pane writes in between, the server itself ends with
// "not enough data", and every session with it (tmux issue 5905). A detach can wait its turn in
// tmux, so the input ends only once the client has, or has had streamEnd to do so.
func (c *Stream) leave() {
	// Not here: a tmux that does not read would hold up the caller. abandon closes the input,
	// which ends a write too.
	go func() {
		_ = c.send("detach-client\n")
		select {
		case <-c.done:
		case <-time.After(streamEnd):
		}
		_ = c.stdin.Close()
	}()
}

// abandon kills a client that did not leave in time, and closes the daemon's ends of its pipes.
// A server that stalls holds the other ends as well, so that no end of output would come.
func (c *Stream) abandon() {
	_ = c.cmd.Process.Kill()
	_, _ = c.stdin.Close(), c.stdout.Close()
}
