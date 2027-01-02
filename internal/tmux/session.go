package tmux

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// runOption is on the tmux session and names the run it was started for.
	runOption = "@sessionbay_run_id"
	// agentOption is on the pane of the agent. A pane the user splits off does not have it.
	agentOption = "@sessionbay_agent"
	// textHistory bounds the lines Text reads from above the screen.
	textHistory = 5000
	// A server that runs but is silent is asked this often, with this pause between.
	silentLooks, silentPause = 3, 50 * time.Millisecond
)

// ErrExists means a tmux session of that name is there already.
var ErrExists = errors.New("tmux: session exists")

// ErrGone means the session or pane is not there.
var ErrGone = errors.New("tmux: no such session")

// Pane is one pane of a session.
type Pane struct {
	ID    string
	PID   int
	Agent bool
}

// Session is a tmux session as it is now.
type Session struct {
	Name string
	// RunID is the run the session was started for, "" when the app did not start it.
	RunID string
	Panes []Pane
}

// AgentPane is the pane the agent was started in, if it is still there.
func (s Session) AgentPane() (Pane, bool) {
	for _, pane := range s.Panes {
		if pane.Agent {
			return pane, true
		}
	}
	return Pane{}, false
}

// tmux takes a bare name as a prefix, so "a" would also find "ab".
func exact(name string) string       { return "=" + name }
func exactPane(name string) string   { return exact(name) + ":" }
func firstWindow(name string) string { return exact(name) + ":^" }

// argument keeps tmux from taking a semicolon at the end of an argument for the end of its
// command. The backslash is for tmux, which removes it.
func argument(s string) string {
	if text, ok := strings.CutSuffix(s, ";"); ok {
		return text + `\;`
	}
	return s
}

// literal is an argument that tmux does not expand. It would run what stands in #(...).
func literal(s string) string { return argument(strings.ReplaceAll(s, "#", "##")) }

var (
	validName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	validPane = regexp.MustCompile(`^%[0-9]+$`)
)

// NewSession is what to start.
type NewSession struct {
	Name, RunID, Cwd, Title string
	// Argv is run directly, not by a shell. Anyone on the host can read it.
	Argv []string
}

// Start creates a session. It is marked with its run in the same step, so it is never seen
// without. ErrExists means the name is taken and nothing was started.
func (s *Server) Start(ctx context.Context, n NewSession) error {
	if !validName.MatchString(n.Name) || !validName.MatchString(n.RunID) || len(n.Argv) == 0 {
		return errors.New("tmux: invalid session to start")
	}
	if err := s.ensure(ctx); err != nil {
		return err
	}
	if err := s.keepHistory(ctx); err != nil {
		return err
	}
	args := []string{"new-session", "-d", "-s", n.Name, "-c", literal(n.Cwd)}
	if n.Title != "" {
		args = append(args, "-n", literal(n.Title))
	}
	args = append(args, "--")
	for _, arg := range n.Argv {
		args = append(args, argument(arg))
	}
	args = append(args,
		";", "set-option", "-t", exactPane(n.Name), runOption, n.RunID,
		";", "set-option", "-p", "-t", exactPane(n.Name), agentOption, "1", ";")
	args = append(args, viewArgs(n.Name)...)
	_, err := s.ask(ctx, args...)
	if said(err, "duplicate session") {
		return fmt.Errorf("%w: %s", ErrExists, n.Name)
	}
	return err
}

const paneFormat = "#{session_name}\t#{" + runOption + "}\t#{pane_id}\t#{pane_pid}\t#{" + agentOption + "}"

// Sessions lists every session of the server, none when no server runs.
func (s *Server) Sessions(ctx context.Context) ([]Session, error) {
	return s.sessions(ctx, "-a")
}

// Session returns the session of that exact name. found is false only when it is proved
// that there is none.
func (s *Server) Session(ctx context.Context, name string) (session Session, found bool, err error) {
	all, err := s.sessions(ctx, "-s", "-t", exactPane(name))
	if err != nil || len(all) == 0 {
		return Session{}, false, err
	}
	return all[0], true, nil
}

func (s *Server) sessions(ctx context.Context, which ...string) ([]Session, error) {
	args := append(append([]string{"list-panes"}, which...), "-F", paneFormat)
	for looks := 1; ; looks++ {
		out, err := s.ask(ctx, args...)
		if err == nil {
			return parsePanes(out)
		}
		gone, err := s.gone(err)
		if gone {
			return nil, nil
		}
		// A server that another call started just after the question looks as if it had lost its
		// socket file. It answers when it is asked again.
		if !errors.Is(err, errSilent) || looks == silentLooks {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %w", err, ctx.Err())
		case <-s.pause(silentPause):
		}
	}
}

func parsePanes(out string) ([]Session, error) {
	var all []Session
	for line := range strings.Lines(out) {
		fields := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if len(fields) != 5 || !validPane.MatchString(fields[2]) {
			return nil, fmt.Errorf("tmux: unexpected list of panes: %q", line)
		}
		pid, err := strconv.Atoi(fields[3])
		if err != nil || pid <= 0 {
			return nil, fmt.Errorf("tmux: unexpected process of a pane: %q", line)
		}
		pane := Pane{ID: fields[2], PID: pid, Agent: fields[4] == "1"}
		if n := len(all); n > 0 && all[n-1].Name == fields[0] {
			all[n-1].Panes = append(all[n-1].Panes, pane)
			continue
		}
		all = append(all, Session{Name: fields[0], RunID: fields[1], Panes: []Pane{pane}})
	}
	return all, nil
}

// Kill ends the session if it is still that of the run. The check and the kill are one
// step in tmux, so a session started meanwhile under the same name is spared.
func (s *Server) Kill(ctx context.Context, name, runID string) error {
	if !validName.MatchString(name) || !validName.MatchString(runID) {
		return errors.New("tmux: invalid session to kill")
	}
	_, err := s.ask(ctx, "if-shell", "-F", "-t", exactPane(name), "#{==:#{"+runOption+"},"+runID+"}",
		"kill-session -t "+quote(exact(name)))
	if err == nil {
		return nil
	}
	_, err = s.gone(err)
	return err
}

// SetTitle names the session's first window. A session that is gone is no error.
func (s *Server) SetTitle(ctx context.Context, name, title string) error {
	target := firstWindow(name)
	// "--" because a title can start with a dash; tmux must not rename the window by itself.
	_, err := s.ask(ctx, "set-option", "-w", "-t", target, "automatic-rename", "off",
		";", "rename-window", "-t", target, "--", literal(title))
	if err == nil {
		return nil
	}
	_, err = s.gone(err)
	return err
}

// An agent leaves out or cuts off what has no room on its screen. These hold nearly all that Claude
// and Codex ask or show. Both draw it as fast as 24 rows. Where it is wider they put panes beside
// each other, which Chat cannot tell apart.
const roomCols, roomRows = 80, 400

// isCramped is tmux's 1 for a window that GiveRoom would change.
var isCramped = fmt.Sprintf("#{&&:#{==:#{session_attached},0},#{!=:#{window_width}x#{window_height},%dx%d}}", roomCols, roomRows)

// isRoomy is tmux's 1 for a window of that size, whoever gave it.
var isRoomy = fmt.Sprintf("#{==:#{window_width}x#{window_height},%dx%d}", roomCols, roomRows)

// GiveRoom sets the size of the pane's window for Chat, which reads a request from the screen, and
// reports whether that changed it. A window that somebody has open in a terminal keeps its size.
// The new size is not pinned: the next terminal has its own at once.
func (s *Server) GiveRoom(ctx context.Context, pane Pane) (bool, error) {
	if !validPane.MatchString(pane.ID) {
		return false, fmt.Errorf("tmux: %q is not an exact pane", pane.ID)
	}
	// One command, so that no terminal attaches between the look and the change.
	resize := fmt.Sprintf("resize-window -t %[1]s -x %[2]d -y %[3]d ; set-option -w -u -t %[1]s window-size ; display-message -p resized", pane.ID, roomCols, roomRows)
	out, err := s.ask(ctx, "if-shell", "-F", "-t", pane.ID, isCramped, resize)
	if err != nil {
		return false, fmt.Errorf("tmux: give room: %w", err)
	}
	return out != "", nil
}

// FollowLatestClient lets the window take the size of the client used last. A size pinned
// with resize-window would ignore all clients.
func (s *Server) FollowLatestClient(ctx context.Context, name string) error {
	_, err := s.ask(ctx, "set-option", "-w", "-u", "-t", firstWindow(name), "window-size")
	if err == nil {
		return nil
	}
	_, err = s.gone(err)
	return err
}

// Text is what a terminal holds, as plain text.
type Text struct {
	Text string
	// ScreenOnly says that a full-screen program owns the pane, which has no scrollback then.
	ScreenOnly bool
}

// ReadText reads the session's active pane: wrapped lines in one piece and, unless a
// full-screen program owns the pane, the last lines that scrolled off above it. screenOnly
// leaves those out.
func (s *Server) ReadText(ctx context.Context, name string, screenOnly bool) (Text, error) {
	target := exactPane(name)
	capture := "capture-pane -p -J -t " + quote(target)
	withHistory := capture
	if !screenOnly {
		withHistory += " -S -" + strconv.Itoa(textHistory)
	}
	// The history below a full-screen program is what ran before it, not its own output.
	out, err := s.ask(ctx, "display-message", "-p", "-t", target, "#{alternate_on}",
		";", "if-shell", "-F", "-t", target, "#{alternate_on}", capture, withHistory)
	if err != nil {
		if gone, err := s.gone(err); !gone {
			return Text{}, err
		}
		return Text{}, fmt.Errorf("%w: %s", ErrGone, name)
	}
	alternate, text, _ := strings.Cut(out, "\n")
	// Joining wrapped lines makes tmux keep the blanks up to the pane's edge.
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return Text{Text: strings.TrimRight(strings.Join(lines, "\n"), "\n"), ScreenOnly: screenOnly || alternate == "1"}, nil
}
