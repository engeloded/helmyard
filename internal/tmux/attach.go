package tmux

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

const (
	ignoreSizeFlag = "ignore-size"
	// handledBurst is the pause after which handled input counts as a new gesture.
	handledBurst = time.Second
)

// Client is one tmux attach process in a pseudo-terminal.
//
// Close ends that process only: the tmux session, its agent and its other clients keep
// running, so a browser that disconnects never ends the agent.
type Client struct {
	server  *Server
	session string
	ptmx    *os.File
	cmd     *exec.Cmd
	scroll  *copyMode
	// handledAt is when input was last handled in place of the attach client. Only Write
	// uses it, which a viewer calls from one goroutine.
	handledAt time.Time
	closeOnce sync.Once
}

// ClientInfo is any client that is attached to a session.
type ClientInfo struct {
	PID         int
	Name        string
	UsedAt      time.Time
	IgnoresSize bool
}

// Attach starts a client of that size. tmux sizes the window for a client as it attaches,
// so one started at a default size would first shrink the window for every other viewer. One
// that yields leaves the window alone while the session has another client that does not.
//
// It takes no context: the client lives until Close, not as long as a request.
func (s *Server) Attach(name string, cols, rows uint16, yields bool) (*Client, error) {
	// A session that an older SessionBay started gets the view's options here.
	args := s.args(append(viewArgs(name), ";", "attach", "-t", exact(name))...)
	if yields {
		args = append(args, "-f", ignoreSizeFlag)
	}
	cmd := exec.Command(s.bin, args...)
	// A daemon started by systemd has no TERM, without which tmux does not attach.
	cmd.Env = s.clientEnv("TERM=xterm-256color")
	// The pseudo-terminal becomes the client's controlling one. The kernel reports a new size
	// only to that, and the client leads a process group of its own that Close can end.
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, notAttached(err)
	}
	return &Client{server: s, session: name, ptmx: ptmx, cmd: cmd, scroll: &copyMode{server: s, session: name}}, nil
}

// notAttached is the error of a client that did not start. Linux says that the disk is full when it has no
// pseudo-terminal left, so that one is not passed on as such.
func notAttached(err error) error {
	if errors.Is(err, syscall.ENOSPC) {
		return errors.New("tmux: attach: this machine has no pseudo-terminal left")
	}
	return fmt.Errorf("tmux: attach: %w", err)
}

// Clients lists the clients of a session, except tmux's control clients.
func (s *Server) Clients(ctx context.Context, name string) ([]ClientInfo, error) {
	const format = "#{client_control_mode} #{client_pid} #{client_activity} #{client_flags} #{client_name}"
	out, err := s.ask(ctx, "list-clients", "-t", exact(name), "-F", format)
	if err != nil {
		return nil, err
	}
	var clients []ClientInfo
	for line := range strings.Lines(out) {
		var isControl int
		var activity int64
		var flags string
		var client ClientInfo
		if _, err := fmt.Sscan(line, &isControl, &client.PID, &activity, &flags, &client.Name); err != nil {
			return nil, fmt.Errorf("tmux: unexpected client %q: %w", line, err)
		}
		if isControl == 1 {
			continue
		}
		client.UsedAt = time.Unix(activity, 0)
		client.IgnoresSize = slices.Contains(strings.Split(flags, ","), ignoreSizeFlag)
		clients = append(clients, client)
	}
	return clients, nil
}

// PID is the process of the attach client.
func (c *Client) PID() int { return c.cmd.Process.Pid }

// StopYielding lets the size of a client that was started to yield count from now on.
func (c *Client) StopYielding() error {
	ctx := context.Background()
	clients, err := c.server.Clients(ctx, c.session)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(clients, func(other ClientInfo) bool { return other.PID == c.PID() })
	if i < 0 {
		return fmt.Errorf("tmux: the attach client of %q is gone", c.session)
	}
	_, err = c.server.ask(ctx, "refresh-client", "-t", clients[i].Name, "-f", "!"+ignoreSizeFlag)
	return err
}

// Read reads what tmux draws. The first output comes once tmux knows the client.
func (c *Client) Read(p []byte) (int, error) { return c.ptmx.Read(p) }

// Write sends one message of a viewer's input. What the user types returns a scrolled-up
// pane to its prompt first, and the wheel scrolls by rows: see copymode.go.
func (c *Client) Write(p []byte) (int, error) {
	if string(p) == focusOut {
		// tmux tells the agent only when no viewer has the focus, and it counts that client.
		c.scroll.stop()
	}
	if rows := wheelRows(p); rows != 0 {
		done, err := c.scroll.scroll(rows)
		if err != nil {
			log.Print(err)
		}
		if done {
			return len(p), c.claimAfterHandling()
		}
		return c.ptmx.Write(p)
	}
	if kind := classifyInput(p); kind != inputControl {
		left, err := c.scroll.leave()
		if err != nil {
			log.Print(err) // the input still goes where it would have gone without the check
		}
		if left && kind == inputEscape {
			return len(p), c.claimAfterHandling()
		}
	}
	return c.ptmx.Write(p)
}

// claimAfterHandling makes the client the one tmux sizes the window for, as input that
// reaches it does. Once for each gesture is enough, and tmux redraws the viewer each time.
func (c *Client) claimAfterHandling() error {
	now := time.Now()
	fresh := now.Sub(c.handledAt) > handledBurst
	c.handledAt = now
	if !fresh {
		return nil
	}
	return c.claimWindow()
}

// claimWindow makes the client the latest one, at the size it has. tmux does that on SIGWINCH.
func (c *Client) claimWindow() error { return c.cmd.Process.Signal(syscall.SIGWINCH) }

// SetSize sizes the client and, unless it yields, makes it the one tmux sizes the window
// for. The kernel sends SIGWINCH only when the size changes, so a viewer that comes back at
// the size it had needs the signal sent explicitly.
func (c *Client) SetSize(cols, rows uint16) error {
	current, err := pty.GetsizeFull(c.ptmx)
	if err != nil {
		return fmt.Errorf("tmux: read the client's size: %w", err)
	}
	if current.Cols == cols && current.Rows == rows {
		return c.claimWindow()
	}
	return pty.Setsize(c.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

// Close ends the attach process and waits for it. It can be called more than once.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.scroll.close()
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
		_ = c.ptmx.Close()
		_, _ = c.cmd.Process.Wait()
	})
	return nil
}
