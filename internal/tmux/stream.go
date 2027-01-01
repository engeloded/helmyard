package tmux

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A Stream is one viewer of a session's terminal that gets the pane's own output instead of
// tmux's drawing of it: a tmux control client. It sends a snapshot and then what the program
// writes, so that the viewer's terminal keeps the history, scrolls, selects and searches by
// itself. It never changes what a program writes, and never logs it.

const (
	// SnapshotHistory is how many lines of history a snapshot has until LoadHistory.
	SnapshotHistory = 5000
	// streamPauseAfter is how far in seconds tmux lets a stream fall behind before it holds the
	// pane's output back, after which the stream starts over with a snapshot.
	streamPauseAfter = 1
	// heldNotice is how long after the last output tmux is asked something of no consequence,
	// as it can hold a line back until it has another to write: see read.
	heldNotice = streamPauseAfter * time.Second
	// streamQueue bounds the output that waits for a viewer, in bytes. Beyond it the viewer
	// starts over with a snapshot.
	streamQueue = 1 << 20
	// outputFrame is how large a frame of output grows before the next one begins.
	outputFrame = 32 << 10
	// A changed size is taken after it has rested for this long, and at the latest after that.
	sizeSettle    = 100 * time.Millisecond
	sizeSettleMax = 500 * time.Millisecond
	// streamEnd bounds how long a client may take to leave.
	streamEnd = 2 * time.Second
)

// Frame is what a viewer's terminal is to take next.
type Frame struct {
	// Snapshot sets the whole terminal anew: give it the size Cols x Rows, then write Data,
	// which begins with a reset. Otherwise Data is the program's output.
	Snapshot bool
	// Cols and Rows are the size of the pane, in a snapshot.
	Cols, Rows int
	// AllHistory says that a snapshot has all of the history and not only its end.
	AllHistory bool
	Data       []byte
}

// StreamOptions are what a viewer asks for.
type StreamOptions struct {
	// Cols and Rows are the size of the viewer's terminal.
	Cols, Rows uint16
	// Yield leaves the window's size to whoever has it, until Claim.
	Yield bool
}

// Stream is one viewer. Next is for one goroutine; all else is safe for concurrent use.
type Stream struct {
	server  *Server
	session string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.Closer // our end of what the client says
	queue   *frameQueue
	marks   func(word string) string // the lines by which the stream knows its answers

	writing sync.Mutex // holds one message to tmux, or a paste, whole and in order

	mu     sync.Mutex
	pane   string // the shown pane, "" before the first snapshot
	paneAt struct {
		cols, rows int
		// window and layout are the shown pane's window and its layout, as last heard of.
		window, layout string
		// alternate says that the last snapshot was taken on the alternate screen.
		alternate bool
	}
	resized bool // the layout changed since the last snapshot, also if it is back as it was
	loans   int  // rows of the window are borrowed: the viewer is to see none of it
	cols    uint16
	rows    uint16
	all     bool // snapshots have all of the history
	typed   time.Time
	timer   *time.Timer
	since   time.Time // when the size that has not been looked at first changed
	closed  bool
	holds   bool // the window has this viewer's size
	// confirms are the calls of Confirm that wait, the oldest first.
	confirms []chan bool

	// unconfirmed, under writing, says that input was sent since the last Confirm, the last of
	// it to sentTo.
	unconfirmed bool
	sentTo      string

	ready     chan struct{} // closed with the first answer
	drawn     chan struct{} // closed with the first snapshot
	done      chan struct{} // closed when the client has ended
	closeOnce sync.Once
}

// Stream attaches a viewer to a session. It returns once the first snapshot waits in Next.
// ctx bounds only that. It is ErrGone for a session that is not there, and ErrTooOld for a
// tmux that cannot do it.
func (s *Server) Stream(ctx context.Context, name string, o StreamOptions) (*Stream, error) {
	if err := s.CheckStream(ctx); err != nil {
		return nil, err
	}
	flags := "pause-after=" + strconv.Itoa(streamPauseAfter)
	if o.Yield {
		flags += "," + ignoreSizeFlag
	}
	// tmux keeps the commands of a control client in its log, and input is commands: what is
	// typed, a password among it, must not stay there. This is SessionBay's own server.
	cmd := exec.Command(s.bin, s.args("-C", "set-option", "-s", "message-limit", "0", ";",
		"attach-session", "-t", exact(name), "-f", flags)...)
	cmd.Env = s.clientEnv("TERM=xterm-256color")
	stdin, stdout, err := startControl(cmd)
	if err != nil {
		return nil, fmt.Errorf("tmux: stream: %w", err)
	}
	c := &Stream{
		server: s, session: name, cmd: cmd, stdin: stdin, stdout: stdout,
		cols: o.Cols, rows: o.Rows,
		ready: make(chan struct{}), drawn: make(chan struct{}), done: make(chan struct{}),
	}
	reader := &control{nonce: rand.Text()}
	c.marks = reader.mark
	// A client that cannot be written to ends by itself, which the viewer learns.
	c.queue = newFrameQueue(streamQueue, func() { _ = c.Refresh() })
	go c.read(stdout, reader)
	if err := c.begin(ctx, o.Yield); err != nil {
		_ = c.Close()
		if found, ferr := s.hasSession(ctx, name); ferr == nil && !found {
			return nil, fmt.Errorf("%w: %s", ErrGone, name)
		}
		return nil, fmt.Errorf("tmux: stream of %q: %w", name, err)
	}
	return c, nil
}

// startControl starts a control client and returns the daemon's ends of its pipes.
func startControl(cmd *exec.Cmd) (stdin, stdout *os.File, err error) {
	in, stdin, err := os.Pipe()
	if err != nil {
		return nil, nil, fmt.Errorf("make a pipe: %w", err)
	}
	defer in.Close()
	stdout, out, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return nil, nil, fmt.Errorf("make a pipe: %w", err)
	}
	defer out.Close()
	cmd.Stdin, cmd.Stdout = in, out
	endWithDaemon(cmd, stdin)
	if err := cmd.Start(); err != nil {
		_, _ = stdin.Close(), stdout.Close()
		return nil, nil, fmt.Errorf("start the control client: %w", err)
	}
	if stdin, err = unblocked(stdin); err != nil {
		_, _ = cmd.Process.Kill(), stdout.Close()
		_ = cmd.Wait()
		return nil, nil, fmt.Errorf("keep the control client's input: %w", err)
	}
	return stdin, stdout, nil
}

func (s *Server) hasSession(ctx context.Context, name string) (bool, error) {
	_, found, err := s.Session(ctx, name)
	return found, err
}

// begin waits for tmux to know the client, gives the window its size and asks for the first
// snapshot.
func (c *Stream) begin(ctx context.Context, yield bool) error {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	wait := func(for_ <-chan struct{}) error {
		select {
		case <-for_:
			return nil
		case <-c.done:
			return errors.New("the control client ended")
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", ErrUnreachable, ctx.Err())
		}
	}
	if err := c.send(c.say("ready #{session_id}") + "\n"); err != nil {
		return err
	}
	if err := wait(c.ready); err != nil {
		return err
	}
	c.server.register(c)
	if !yield {
		if err := c.Claim(); err != nil {
			return err
		}
	}
	if err := c.send(c.snapshotCommand()); err != nil {
		return err
	}
	return wait(c.drawn)
}

// snapshotCommand is one line, so that tmux answers all of it without a byte of output in
// between.
func (c *Stream) snapshotCommand() string {
	c.mu.Lock()
	from, amount := "-S -"+strconv.Itoa(SnapshotHistory), "end"
	if c.all {
		from, amount = "-S -", "all"
	}
	c.mu.Unlock()
	target := quote(exactPane(c.session))
	mark := c.say
	head := "#{" + strings.Join(snapshotFields, "} #{") + "}"
	rows := "capture-pane -p -e -N -t " + target + " "
	joined := "capture-pane -p -J -t " + target + " "
	alternate := strings.Join([]string{
		rows + from + " -E -1", mark("joined"), joined + from + " -E -1",
		mark("saved"), rows + "-a -q", mark("savedjoined"), joined + "-a -q",
	}, " ; ")
	normal := rows + from + " ; " + mark("joined") + " ; " + joined + from
	return strings.Join([]string{
		"display-message -p -t " + target + " '" + c.marks("head") + " " + amount + " " + head + "'",
		"capture-pane -p -P -C -t " + target,
		mark("screen"),
		"capture-pane -p -e -N -t " + target,
		mark("body"),
		"if-shell -F -t " + target + " '#{alternate_on}' {" + alternate + "} {" + normal + "}",
		mark("end"),
	}, " ; ") + "\n"
}

// say is the command that has tmux answer with a mark. The words are SessionBay's own, never input.
func (c *Stream) say(words string) string { return "display-message -p " + quote(c.marks(words)) }

// send writes whole lines to tmux.
func (c *Stream) send(lines string) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	return c.sendLocked(lines)
}

func (c *Stream) sendLocked(lines string) error {
	if _, err := io.WriteString(c.stdin, lines); err != nil {
		return fmt.Errorf("tmux: write to the control client: %w", os.ErrClosed)
	}
	return nil
}

// read takes what tmux says until the client ends.
func (c *Stream) read(stdout io.ReadCloser, reader *control) {
	defer func() {
		c.queue.end()
		_ = c.cmd.Wait()
		_, _ = stdout.Close(), c.stdin.Close()
		close(c.done)
	}()
	var tail []byte // the last bytes of the shown pane's output
	var ready, drawn sync.Once
	// Where tmux drops output that is too old, and other lines wait behind it, it can stop
	// writing with those and its %pause still unsent (seen with 3.8a). The pane then stays
	// paused and the viewer stands still. Any further line makes it write them all, so once the
	// output has rested tmux gets a command that answers with no text.
	quiet := time.AfterFunc(time.Hour, func() { _ = c.send("has-session\n") })
	quiet.Stop()
	defer quiet.Stop()
	lines := bufio.NewReaderSize(stdout, 64<<10)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return
		}
		e, ok := reader.line(line[:len(line)-1])
		if !ok {
			continue
		}
		switch e.kind {
		case eventOutput:
			tail = append(tail, e.data[max(0, len(e.data)-3):]...)
			tail = tail[max(0, len(tail)-3):]
			c.queue.output(e.data)
			quiet.Reset(heldNotice)
			// The normal screen behind the alternate one has the size it was left at, which
			// only tmux knows how to bring back. So the way out of it takes a snapshot, and
			// tmux says of it only when it is asked.
			if c.onAlternate() {
				c.lookLater()
			}
		case eventSnapshot:
			state, err := parseHead(e.parts.head)
			if err != nil {
				log.Print(err)
				return
			}
			if state.pane != c.shown() {
				tail = nil
			}
			c.take(state, e.parts, tail)
			quiet.Reset(heldNotice)
			drawn.Do(func() { close(c.drawn) })
		case eventSnapshotFailed:
			c.lookAgain()
		case eventPause:
			if c.resume(e.pane) {
				tail = nil
			}
		case eventChanged:
			c.changed(e.window, e.layout)
		case eventLook:
			c.mu.Lock()
			same := e.pane == c.pane && e.cols == c.paneAt.cols && e.rows == c.paneAt.rows &&
				e.alternate == c.paneAt.alternate && !c.resized
			c.mu.Unlock()
			if !same {
				_ = c.send(c.snapshotCommand())
			}
		case eventConfirm:
			c.confirmed(e.lost)
		case eventReady:
			ready.Do(func() { close(c.ready) })
		case eventEnd:
			// Where its session ended, tmux may have moved the client on to another, whose
			// window it would size. So it leaves at once, and is read to its end.
			quiet.Stop()
			c.leave()
			overdue := time.AfterFunc(streamEnd, c.abandon)
			defer overdue.Stop()
			_, _ = io.Copy(io.Discard, lines)
			return
		}
	}
}

// lookAgain takes another snapshot after one that failed.
func (c *Stream) lookAgain() {
	c.mu.Lock()
	c.paneAt.cols = 0 // so that the next look asks again
	c.mu.Unlock()
	c.lookLater()
}

// resume continues a pane that tmux paused, and tells whether it is the shown one. Every pane
// is continued, or tmux keeps it paused. For the shown one, what was held back is gone: what
// waits is of no use, and a snapshot takes its place.
func (c *Stream) resume(pane string) (shown bool) {
	if !validPane.MatchString(pane) {
		return false
	}
	next := "refresh-client -A '" + pane + ":continue'"
	if shown = pane == c.shown(); shown {
		c.queue.outdated()
		next += " ; " + c.snapshotCommand()
	} else {
		next += "\n"
	}
	_ = c.send(next) // a client that cannot be written to ends by itself
	return shown
}

// take hands a snapshot of the shown pane to the viewer.
func (c *Stream) take(state paneState, parts *snapshotParts, tail []byte) {
	c.mu.Lock()
	c.pane, c.paneAt.cols, c.paneAt.rows = state.pane, state.cols, state.rows
	c.paneAt.window, c.paneAt.layout, c.paneAt.alternate = state.window, state.layout, state.alternate
	c.resized = false
	c.mu.Unlock()
	c.server.hideLoaned(c, state.window)
	c.queue.snapshot(Frame{Snapshot: true, Cols: state.cols, Rows: state.rows, AllHistory: parts.all, Data: compose(state, parts, tail)})
}

// changed notes that tmux changed a window, and looks at the shown pane once that has rested.
func (c *Stream) changed(window, layout string) {
	c.mu.Lock()
	if window != "" && window == c.paneAt.window && layout != c.paneAt.layout {
		c.paneAt.layout, c.resized = layout, true
	}
	c.mu.Unlock()
	c.lookLater()
}
