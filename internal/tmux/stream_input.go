package tmux

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/harness"
)

const (
	// inputBatch is how many bytes one send-keys takes.
	inputBatch = 512
	// scrolledPane is tmux's 1 for a pane in copy mode, quoted for a command line.
	scrolledPane = "'#{m/r:^(copy|view)-mode$,#{pane_mode}}'"
)

// terminalAnswer matches what a viewer's terminal sends by itself when a program asks it
// something. tmux has answered the program already. Each alternative is one answer: device
// attributes and status, mode, keyboard and window reports, colours (OSC) and DCS strings.
// Focus and mouse reports are not answers, and pass.
const terminalAnswer = `\x1b\[[?>=][0-9;]*c|\x1b\[[03]n|\x1b\[\?[0-9;]*[nu]|\x1b\[\??[0-9;]*\$y|` +
	`\x1b\[[4689](?:;[0-9]+){2}t|\x1b\[\??[0-9]+;[0-9]+(?:;[0-9]+)?R|` +
	`\x1b\][0-9]+;[^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[P_^][^\x1b]*\x1b\\`

var (
	onlyAnswers = regexp.MustCompile(`^(?:` + terminalAnswer + `)+$`)
	// modifiedF3 is F3 with Shift, Alt or Ctrl, which looks like a report of the cursor in
	// the first row. A key is never dropped; the page drops such a report itself.
	modifiedF3 = regexp.MustCompile(`^\x1b\[1;[2-8]R$`)
	// byItself is what a viewer sends without anybody doing something: a change of the
	// focus, or the mouse moving over a program that tracks it. All else is somebody at work,
	// the arrows in a dialog too.
	byItself = regexp.MustCompile(`^(?:\x1b\[[IO]|\x1b\[<35;\d+;\d+M)+$`)
)

// isAnswer tells that a message of input is nothing but a terminal's answers.
func isAnswer(p []byte) bool { return onlyAnswers.Match(p) && !modifiedF3.Match(p) }

// inputCommands are the lines that send p to the pane, byte for byte. Text first returns a
// pane that someone scrolled up in a tmux of their own to its prompt, and Escape alone does
// only that there.
func inputCommands(pane string, p []byte) string {
	cancel := "send-keys -X -t " + pane + " cancel"
	var b strings.Builder
	switch classifyInput(p) {
	case inputEscape:
		return "if-shell -F -t " + pane + " " + scrolledPane + " '" + cancel + "' 'send-keys -t " + pane + " -H 1b'\n"
	case inputText:
		b.WriteString("if-shell -F -t " + pane + " " + scrolledPane + " '" + cancel + "'\n")
	}
	for rest := p; len(rest) > 0; {
		n := min(len(rest), inputBatch)
		b.WriteString("send-keys -t " + pane + " -H")
		for _, c := range rest[:n] {
			fmt.Fprintf(&b, " %02x", c)
		}
		b.WriteString("\n")
		rest = rest[n:]
	}
	return b.String()
}

// Write sends one message of the viewer's input to the shown pane: keys, or a mouse or focus
// report. Answers of the viewer's terminal are dropped. Messages arrive in order.
func (c *Stream) Write(p []byte) (int, error) {
	if len(p) == 0 || isAnswer(p) {
		return len(p), nil
	}
	c.writing.Lock()
	defer c.writing.Unlock()
	pane := c.shown()
	if pane == "" || c.isClosed() {
		return 0, fmt.Errorf("tmux: write to the stream of %q: %w", c.session, os.ErrClosed)
	}
	if err := c.sendLocked(inputCommands(pane, p)); err != nil {
		return 0, err
	}
	if !byItself.Match(p) {
		c.noteTyped()
	}
	return len(p), nil
}

// Paste pastes text into the shown pane as a terminal does: bracketed where the program asks
// for that, which only tmux knows before 3.7. It goes through a buffer that is deleted at
// once, and on standard input, so that it is in no process list. It is never logged.
func (c *Stream) Paste(ctx context.Context, text string) error {
	text = harness.PlainText(text)
	if text == "" {
		return nil
	}
	c.writing.Lock()
	defer c.writing.Unlock()
	pane := c.shown()
	if pane == "" || c.isClosed() {
		return fmt.Errorf("tmux: paste into %q: %w", c.session, os.ErrClosed)
	}
	buffer := appName + "-paste-" + rand.Text()
	if _, err := c.server.askWith(ctx, strings.NewReader(text), "load-buffer", "-b", buffer, "-"); err != nil {
		return fmt.Errorf("tmux: paste: %w", err)
	}
	// Pasted by the control client, so that it keeps its place among the keys. Where the pane
	// is gone the buffer is still there, which the second line sees to.
	lines := "if-shell -F -t " + pane + " " + scrolledPane + " 'send-keys -X -t " + pane + " cancel'\n" +
		"paste-buffer -p -d -b " + buffer + " -t " + pane + "\ndelete-buffer -b " + buffer + "\n"
	if err := c.sendLocked(lines); err != nil {
		_, _ = c.server.ask(context.WithoutCancel(ctx), "delete-buffer", "-b", buffer)
		return err
	}
	c.noteTyped()
	return nil
}

func (c *Stream) noteTyped() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = time.Now()
}

// typedIn tells whether somebody typed into the pane through a stream just now. tmux does
// not count that as the activity of a control client.
func (s *Server) typedIn(pane string) bool {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	for _, streams := range s.streams {
		if slices.ContainsFunc(streams, func(c *Stream) bool {
			c.mu.Lock()
			defer c.mu.Unlock()
			return c.pane == pane && time.Since(c.typed) < terminalQuiet
		}) {
			return true
		}
	}
	return false
}
