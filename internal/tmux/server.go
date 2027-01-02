// Package tmux drives the app's own tmux server. Each session of the ledger has one tmux
// session there, so its agent keeps running while the daemon and the browsers come and go.
package tmux

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
)

const (
	// DirEnv overrides the folder that holds the server's socket.
	DirEnv = appdir.TmuxEnv
	// SessionEnv and RunEnv tell an agent, and all it starts, which session and run it is.
	SessionEnv = "SESSIONBAY_SESSION_ID"
	RunEnv     = "SESSIONBAY_RUN_ID"

	appName = "sessionbay"
	// askTimeout bounds one command to tmux, which answers within milliseconds.
	askTimeout = 10 * time.Second
	// oomProperty is what a scope of an older systemd refuses.
	oomProperty = "--property=OOMPolicy=continue"
)

// ErrUnreachable means tmux could not be asked. It never means that a session is gone.
var ErrUnreachable = errors.New("tmux: server cannot be reached")

// errSilent is ErrUnreachable for a server that runs but did not answer on its socket.
var errSilent = fmt.Errorf("%w: it runs, but its socket file is gone or silent", ErrUnreachable)

// Server is the app's tmux server. It need not be running.
type Server struct {
	bin        string
	dir        string
	useSystemd bool
	startMu    sync.Mutex
	without    []string
	// historyLimit is the history-limit of new panes, 0 to leave it to tmux.
	historyLimit int
	// streams are the viewers of each session that get the pane's output, see Stream.
	streamsMu sync.Mutex
	streams   map[string][]*Stream
	pins      map[string]*pin // the sessions whose window has a pinned size, under streamsMu

	loansMu sync.Mutex
	loans   []*hiding                            // the windows whose rows are borrowed, under loansMu
	pause   func(time.Duration) <-chan time.Time // time.After, but for a test
}

// Options configures a Server.
type Options struct {
	// Dir is a folder of the app's own for the socket.
	Dir string
	// NoSystemd starts the server directly even where systemd could own it.
	NoSystemd bool
	// Without are variables of the daemon that tmux must not get.
	Without []string
	// HistoryLimit is the least history-limit of new panes; a higher one of the user's
	// tmux.conf stays. 0 leaves it to tmux.
	HistoryLimit int
}

// DefaultDir is where the socket is unless configured otherwise.
func DefaultDir() (string, error) {
	dir, err := appdir.TmuxDir()
	if err == nil && dir == "" {
		err = fmt.Errorf("tmux: set %s or XDG_RUNTIME_DIR", DirEnv)
	}
	return dir, err
}

// New checks that tmux is installed and prepares the socket's folder. It starts nothing.
func New(o Options) (*Server, error) {
	if !filepath.IsAbs(o.Dir) || strings.ContainsAny(o.Dir, "\r\n") {
		return nil, fmt.Errorf("tmux: invalid socket folder %q", o.Dir)
	}
	bin, err := exec.LookPath("tmux")
	if err != nil {
		return nil, fmt.Errorf("tmux: %w", err)
	}
	s := &Server{bin: bin, dir: filepath.Clean(o.Dir), useSystemd: !o.NoSystemd && systemdAvailable(), without: o.Without, historyLimit: o.HistoryLimit, pause: time.After}
	if n := len(s.Socket()); n > maxSocketPath {
		return nil, fmt.Errorf("tmux: socket path of %d bytes is too long, the limit is %d", n, maxSocketPath)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("tmux: %w", err)
	}
	if err := os.Chmod(s.dir, 0o700); err != nil {
		return nil, fmt.Errorf("tmux: make the socket folder private: %w", err)
	}
	return s, nil
}

// Dir is the private folder of the socket.
func (s *Server) Dir() string { return s.dir }

// Socket is the path of the server's socket.
func (s *Server) Socket() string { return filepath.Join(s.dir, "tmux.sock") }

// AttachCommand is a shell command that opens the session in a terminal.
func (s *Server) AttachCommand(name string) string {
	return "tmux -S " + quote(s.Socket()) + " attach -t " + quote(exact(name))
}

// args asks for UTF-8 with -u. Without it a client that finds no UTF-8 locale, as under a
// service manager, gets tabs and all other characters as underscores.
func (s *Server) args(args ...string) []string {
	return append([]string{"-u", "-S", s.Socket()}, args...)
}

// notInherited are variables that would lead tmux to another server, or mark the server and
// everything in it as part of the session the daemon was started from.
var notInherited = []string{"TMUX", "TMUX_PANE", "TMUX_TMPDIR", SessionEnv, RunEnv}

func (s *Server) clientEnv(extra ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return slices.Contains(notInherited, key) || slices.Contains(s.without, key)
	})
	return append(env, extra...)
}

// failure is a tmux command that did not succeed, with what tmux said.
type failure struct {
	verb, stderr string
	err          error
}

func (f *failure) Error() string {
	return strings.TrimSpace(fmt.Sprintf("tmux: %s: %v: %s", f.verb, f.err, f.stderr))
}

func (f *failure) Unwrap() error { return f.err }

func (s *Server) ask(ctx context.Context, args ...string) (string, error) {
	return s.askWith(ctx, nil, args...)
}

func (s *Server) askWith(ctx context.Context, stdin io.Reader, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.bin, s.args(args...)...)
	cmd.Env, cmd.Stdin = s.clientEnv(), stdin
	out, err := cmd.Output()
	if err == nil {
		return string(out), nil
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrUnreachable, args[0], ctx.Err())
	}
	f := &failure{verb: args[0], err: err}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		f.stderr = strings.TrimSpace(string(exit.Stderr))
	}
	return "", f
}

func said(err error, phrases ...string) bool {
	var f *failure
	return errors.As(err, &f) && slices.ContainsFunc(phrases, func(p string) bool { return strings.Contains(f.stderr, p) })
}

// answeredGone reports that a running server said it does not have the target. Each tmux
// command words that after what it looked for.
func answeredGone(err error) bool {
	return said(err, "can't find session", "can't find window", "can't find pane", "no such session", "no such window", "no current target")
}

// serverSilent reports that no server answered on the socket. That alone does not prove
// there is none: one whose socket file was deleted runs on.
func serverSilent(err error) bool {
	return said(err, "no server running on", "server exited", "lost server") ||
		said(err, "error connecting to") && said(err, "No such file or directory", "Connection refused")
}

// gone reports whether a failed command proves that its target does not exist. Any other
// failure is returned, since a session may still run behind it.
func (s *Server) gone(err error) (bool, error) {
	if answeredGone(err) {
		return true, nil
	}
	if !serverSilent(err) {
		return false, err
	}
	owned, ownErr := socketOwned(s.Socket())
	if ownErr != nil {
		return false, ownErr
	}
	if owned {
		return false, fmt.Errorf("%w: %w", errSilent, err)
	}
	return true, nil
}

// ensure starts the server if none runs.
func (s *Server) ensure(ctx context.Context) error {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	_, err := s.ask(ctx, "show-options", "-gv", "exit-empty")
	if err == nil {
		return nil
	}
	if gone, err := s.gone(err); !gone {
		return err
	}
	// Without exit-empty the server would end before its first session.
	start := []string{"start-server", ";", "set-option", "-g", "exit-empty", "off"}
	if s.useSystemd {
		err := s.startInScope(ctx, start)
		if err == nil {
			return nil
		}
		log.Printf("tmux: systemd did not start the server, starting it directly: %v", err)
	}
	_, err = s.ask(ctx, start...)
	return err
}

func systemdAvailable() bool {
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return false
	}
	runtime := os.Getenv("XDG_RUNTIME_DIR")
	if runtime == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(runtime, "systemd", "private"))
	return err == nil
}

// startInScope starts the server in a systemd scope of its own. In the daemon's, systemd
// would end every session along with the daemon. A systemd below 253 does not take
// OOMPolicy on a scope, so it is tried again without.
func (s *Server) startInScope(ctx context.Context, command []string) error {
	args := scopeArgs(append([]string{s.bin}, s.args(command...)...))
	err := s.systemdRun(ctx, args)
	if err != nil && ctx.Err() == nil {
		err = s.systemdRun(ctx, slices.DeleteFunc(args, func(arg string) bool { return arg == oomProperty }))
	}
	return err
}

func (s *Server) systemdRun(ctx context.Context, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemd-run", args...)
	cmd.Env = s.clientEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("systemd-run: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func scopeArgs(command []string) []string {
	args := []string{
		"--user", "--scope", "--quiet", "--collect",
		"--slice=" + appName + "-sessions.slice", "--description=" + appName + " terminal server",
		// One agent that runs out of memory must not take the others with it.
		oomProperty, "--",
	}
	return append(args, command...)
}

// quote makes one word for a shell, and for the commands tmux parses itself.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
