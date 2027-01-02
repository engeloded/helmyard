package tmux

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// A scrolled-up tmux pane is in copy mode, where tmux takes every key for itself: text the
// user sends would be lost. So text first returns the pane to its prompt, as it does in any
// terminal. Escape does the same and is used up by it. All other escape sequences (arrows,
// paging, the mouse, a terminal's own replies) stay tmux's, to move around in copy mode.
//
// The wheel is an exception. A viewer sends one report for each row that the user's gesture
// covers, and that is what the agents scroll by. tmux scrolls five rows for each, so where the
// wheel is tmux's own, the daemon tells tmux the number of rows instead.

type inputKind int

const (
	inputControl inputKind = iota // moves around, or was not typed at all
	inputEscape                   // the Escape key alone
	inputText                     // typed or pasted, control characters such as Ctrl+C included
)

// escapeSequence matches a whole key, mouse report or terminal reply: CSI, SS3, or a string
// such as OSC. The markers around a paste match too, but not the text between them.
var escapeSequence = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1bO[ -~]|\x1b[\]P_^][^\x07\x1b]*(?:\x07|\x1b\\)`)

// classifyInput tells what one message from a viewer is. A viewer sends each key whole.
func classifyInput(p []byte) inputKind {
	if string(p) == "\x1b" {
		return inputEscape
	}
	if len(escapeSequence.ReplaceAll(p, nil)) > 0 {
		return inputText
	}
	return inputControl
}

var (
	wheelUpReports   = regexp.MustCompile(`^(?:\x1b\[<64;\d+;\d+M)+$`)
	wheelDownReports = regexp.MustCompile(`^(?:\x1b\[<65;\d+;\d+M)+$`)
)

// wheelRows tells how many rows a message of wheel reports scrolls, up for a negative number.
// It is zero for any other message.
func wheelRows(p []byte) int {
	switch {
	case wheelUpReports.Match(p):
		return -bytes.Count(p, []byte("M"))
	case wheelDownReports.Match(p):
		return bytes.Count(p, []byte("M"))
	}
	return 0
}

// focusOut is what a viewer's terminal sends when it loses the focus, if tmux asked for that.
const focusOut = "\x1b[O"

const (
	// copyModeIdle ends the control client this long after the last use. tmux counts it as a
	// viewer with the focus, so it must not outlast the input: an agent that asks for focus
	// reports would believe that the user still looks.
	copyModeIdle = 10 * time.Second
	// copyModeReply bounds the wait for tmux, which answers within a millisecond.
	copyModeReply = 2 * time.Second
	// copyModeMark starts the lines that answer a question, among the notices tmux prints.
	copyModeMark = "sessionbay-input "
)

// copyMode moves a session's active pane in copy mode and out of it. It talks to one tmux
// control client that lives while the user types or scrolls, so a key costs no process of its own.
type copyMode struct {
	server  *Server
	session string

	mu      sync.Mutex
	closed  bool
	asked   int
	running *controlClient
	idle    *time.Timer
}

type controlClient struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	answers chan string // closed when the client ends
}

// leave returns the pane to its prompt, and tells whether it was in copy mode. The pane is
// at its prompt once leave returns, so what is written next arrives there.
func (c *copyMode) leave() (left bool, err error) {
	err = c.withClient(func() error {
		pane, err := c.askLocked("")
		if err != nil || !pane.scrolled() {
			return err
		}
		if pane, err = c.askLocked("send-keys -X -t " + c.target() + " cancel\n"); err != nil {
			return err
		}
		if pane.scrolled() {
			return errors.New("tmux kept the pane in copy mode")
		}
		left = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("tmux: leave copy mode of %q: %w", c.session, err)
	}
	return left, nil
}

// scroll moves the pane by that many rows, up for a negative number, if tmux scrolls it. It
// tells whether it did. Otherwise the wheel belongs to the program, or to one of several panes
// that only tmux can tell apart.
func (c *copyMode) scroll(rows int) (done bool, err error) {
	err = c.withClient(func() error {
		done = false
		pane, err := c.askLocked("")
		if err != nil || !pane.alone || (!pane.scrolled() && (pane.mode != "" || pane.tracksMouse)) {
			return err
		}
		done = true
		command := ""
		switch {
		case rows < 0:
			if !pane.scrolled() {
				command = "copy-mode -e -t " + c.target() + "\n"
			}
			command += fmt.Sprintf("send-keys -X -N %d -t %s scroll-up\n", -rows, c.target())
		case pane.scrolled():
			command = fmt.Sprintf("send-keys -X -N %d -t %s scroll-down\n", rows, c.target())
		}
		_, err = io.WriteString(c.running.stdin, command)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("tmux: scroll %q: %w", c.session, err)
	}
	return done, nil
}

// withClient lets do talk to the control client, which it starts if none runs. Someone may
// have detached the one that did, so a failure with that one is tried again with a new one.
func (c *copyMode) withClient(do func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	reused := c.running != nil
	err := c.attemptLocked(do)
	if err != nil && reused {
		c.stopLocked()
		err = c.attemptLocked(do)
	}
	if err != nil {
		c.stopLocked()
		return err
	}
	if c.idle == nil {
		c.idle = time.AfterFunc(copyModeIdle, c.stop)
	} else {
		c.idle.Reset(copyModeIdle)
	}
	return nil
}

func (c *copyMode) attemptLocked(do func() error) error {
	if c.running == nil {
		client, err := c.server.startControlClient("-C", "attach-session", "-t", exact(c.session), "-f", "ignore-size,no-output")
		if err != nil {
			return err
		}
		c.running = client
	}
	return do()
}

func (c *copyMode) target() string { return quote(exactPane(c.session)) }

// paneInput is what decides where a pane's input goes.
type paneInput struct {
	mode        string
	tracksMouse bool
	alone       bool // the only pane of its window
}

// scrolled reports copy mode. Other modes, such as a menu to choose from, are there to be
// typed into.
func (p paneInput) scrolled() bool { return p.mode == "copy-mode" || p.mode == "view-mode" }

// askLocked runs a command, if any, and then asks tmux about the pane.
func (c *copyMode) askLocked(command string) (paneInput, error) {
	c.asked++
	mark := fmt.Sprintf("%s%d ", copyModeMark, c.asked)
	question := "display-message -p -t " + c.target() + " '" + mark + "#{mouse_any_flag} #{window_panes} #{pane_mode}'\n"
	if _, err := io.WriteString(c.running.stdin, command+question); err != nil {
		return paneInput{}, err
	}
	timeout := time.NewTimer(copyModeReply)
	defer timeout.Stop()
	select {
	case answer, open := <-c.running.answers:
		state, ours := strings.CutPrefix(answer, mark)
		if !open || !ours {
			return paneInput{}, errors.New("the tmux control client ended")
		}
		fields := strings.SplitN(state, " ", 3)
		if len(fields) != 3 {
			return paneInput{}, fmt.Errorf("tmux answered %q", state)
		}
		return paneInput{tracksMouse: fields[0] == "1", alone: fields[1] == "1", mode: fields[2]}, nil
	case <-timeout.C:
		return paneInput{}, errors.New("tmux did not answer")
	}
}

func (c *copyMode) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopLocked()
}

func (c *copyMode) stopLocked() {
	if c.running != nil {
		c.running.end()
		c.running = nil
	}
}

func (c *copyMode) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.idle != nil {
		c.idle.Stop()
	}
	c.stopLocked()
}

func (s *Server) startControlClient(args ...string) (*controlClient, error) {
	cmd := exec.Command(s.bin, s.args(args...)...)
	cmd.Env = s.clientEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// One question is open at a time, and its client ends when the answer does not come.
	client := &controlClient{cmd: cmd, stdin: stdin, answers: make(chan string, 1)}
	go func() {
		defer close(client.answers)
		for lines := bufio.NewScanner(stdout); lines.Scan(); {
			if strings.HasPrefix(lines.Text(), copyModeMark) {
				client.answers <- lines.Text()
			}
		}
	}()
	return client, nil
}

// end lets the client go and reaps it. It exits once tmux has let go of it, so tmux no longer
// counts it when end returns. The session and its other viewers are untouched.
func (c *controlClient) end() {
	_ = c.stdin.Close()
	overdue := time.AfterFunc(copyModeReply, func() { _ = c.cmd.Process.Kill() })
	defer overdue.Stop()
	for range c.answers { // until the reader is done with the pipe that Wait closes
	}
	_ = c.cmd.Wait()
}
