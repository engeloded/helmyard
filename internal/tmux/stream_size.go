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
	c.mu.Unlock()
	// A client that cannot be written to ends by itself.
	_ = c.send("display-message -p -t " + quote(exactPane(c.session)) + " '" + c.marks("look") + " #{pane_id} #{pane_width} #{pane_height}'\n")
}

func (s *Server) register(c *Stream) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	if s.streams == nil {
		s.streams = map[string][]*Stream{}
	}
	s.streams[c.session] = append(s.streams[c.session], c)
}

func (s *Server) unregister(c *Stream) {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	rest := slices.DeleteFunc(s.streams[c.session], func(other *Stream) bool { return other == c })
	if len(rest) == 0 {
		delete(s.streams, c.session) // nothing to do where it never registered
	} else {
		s.streams[c.session] = rest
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
		other.stopPinWatch()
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
	got, err := c.server.ask(ctx, "refresh-client", "-t", c.name(), "-f", "!"+ignoreSizeFlag,
		";", "refresh-client", "-t", c.name(), "-C", size,
		";", "display-message", "-p", "-t", target, "#{window_width}x#{window_height}")
	if err != nil {
		return fmt.Errorf("tmux: size the window of %q: %w", c.session, err)
	}
	if got == size+"\n" {
		c.stopPinWatch()
		return nil
	}
	// Another client is the latest one that tmux knows: a control client never is.
	if _, err := c.server.ask(ctx, "resize-window", "-t", target, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows)); err != nil {
		return fmt.Errorf("tmux: size the window of %q: %w", c.session, err)
	}
	others, err := c.server.Clients(ctx, c.session)
	if err != nil {
		return err
	}
	if len(others) == 0 {
		return c.unpinWindow(ctx)
	}
	c.startPinWatch(time.Now())
	return nil
}

// startPinWatch gives the window back to tmux's own choice once someone uses a tmux of their
// own, which a pinned size would keep from it.
func (c *Stream) startPinWatch(since time.Time) {
	c.stopPinWatch()
	stop := make(chan struct{})
	c.mu.Lock()
	c.unpin = stop
	c.mu.Unlock()
	go func() {
		ticker := time.NewTicker(pinWatch)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-c.done:
				return
			case <-ticker.C:
			}
			clients, err := c.server.Clients(context.Background(), c.session)
			if err != nil {
				continue
			}
			if slices.ContainsFunc(clients, func(other ClientInfo) bool { return other.UsedAt.Unix() > since.Unix() }) {
				c.release()
				return
			}
		}
	}()
}

// stopPinWatch ends the watch, and tells whether there was one.
func (c *Stream) stopPinWatch() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.unpin == nil {
		return false
	}
	close(c.unpin)
	c.unpin = nil
	return true
}

func (c *Stream) release() {
	c.stopPinWatch()
	if err := c.unpinWindow(context.Background()); err != nil {
		log.Print(err)
	}
}

// unpinWindow lets the window's size follow the clients again.
func (c *Stream) unpinWindow(ctx context.Context) error {
	_, err := c.server.ask(ctx, "set-option", "-w", "-u", "-t", exactPane(c.session), "window-size")
	if err != nil {
		_, err = c.server.gone(err)
	}
	return err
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
		if c.stopPinWatch() {
			c.release()
		}
		c.queue.close(os.ErrClosed)
		// At the end of its input the client detaches, which tmux takes better than a
		// client that is killed.
		_ = c.stdin.Close()
		select {
		case <-c.done:
		case <-time.After(streamEnd):
			_ = c.cmd.Process.Kill()
			<-c.done
		}
	})
	return nil
}
