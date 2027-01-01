package servers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/creack/pty"
	"github.com/engeloded/sessionbay/internal/peer"
)

const (
	// noShell is what is asked for with a key of our own. The restricted line in authorized_keys runs
	// the bridge whatever is asked. SSH also tries the user's other keys when that line is gone, and
	// one of them would open a shell: this is no command there, so a key that was revoked stays so.
	noShell = "sessionbay-connection-was-revoked"

	exitNotFound = 127
	exitSSH      = 255
	maxErrors    = 8 << 10
	// endWithin is how long ssh has to end by itself once it fell silent.
	endWithin = 2 * time.Second
	// undoWithin is how long the other side has to take a line out again.
	undoWithin = 15 * time.Second
)

// find runs SessionBay on the other machine, also where a login by SSH does not have its folder in the
// PATH. It is one argument in single quotes, which every common shell reads the same.
func find(arguments string) string {
	return `sh -c 'for p in "$HOME/.local/bin/sessionbay" "$(command -v sessionbay)"; do if [ -x "$p" ]; then exec "$p" ` + arguments + `; fi; done; exit 127'`
}

// addressPattern is a name of the user's SSH setup, or user@host, or ssh://user@host:port. It never
// begins with a dash, which ssh would take for an option.
var addressPattern = regexp.MustCompile(`^(ssh://)?[0-9A-Za-z_][0-9A-Za-z_.@:%+\[\]-]{0,250}$`)

// ValidAddress reports whether SSH can be given this name.
func ValidAddress(address string) bool { return addressPattern.MatchString(address) }

// SSH starts the bridge of a server with the system's ssh, in the background.
type SSH struct {
	Program string
	Address string
	// KeyFile is the private key of this connection; empty means the user's own SSH setup.
	KeyFile string
}

// arguments are those of a connection that nobody watches: it asks nothing, forwards nothing,
// accepts no new host key and shares no connection of the user.
func (s SSH) arguments() []string {
	args := []string{"-T"}
	for _, option := range []string{
		"BatchMode=yes", "StrictHostKeyChecking=yes", "ClearAllForwardings=yes", "ForwardAgent=no", "ForwardX11=no",
		"PermitLocalCommand=no", "ControlMaster=no", "ControlPath=none", "RequestTTY=no",
		"RemoteCommand=none", "LogLevel=ERROR", "UpdateHostKeys=no",
		"ConnectTimeout=20", "ServerAliveInterval=10", "ServerAliveCountMax=3",
	} {
		args = append(args, "-o", option)
	}
	command := find("bridge")
	if s.KeyFile != "" {
		command = noShell
		// A % would begin one of ssh's own marks.
		args = append(args, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-i", strings.ReplaceAll(s.KeyFile, "%", "%%"))
	}
	address := s.Address
	// OpenSSH's URI syntax cannot carry a bracketed IPv6 host and a port. Store the
	// unambiguous URI and give OpenSSH those two parts separately.
	if parsed, err := url.Parse(address); err == nil && parsed.Scheme == "ssh" && parsed.User != nil &&
		strings.Contains(parsed.Hostname(), ":") && parsed.Port() != "" {
		args = append(args, "-p", parsed.Port())
		address = parsed.User.Username() + "@" + parsed.Hostname()
	}
	return append(args, "--", address, command)
}

// Open implements Transport.
func (s SSH) Open(context.Context) (Stream, error) {
	if !ValidAddress(s.Address) {
		return nil, &Problem{Reason: ReasonFailed, Text: "this is no address for SSH", NeedsUser: true}
	}
	return s.openBackground(s.arguments(), nil, nil, endWithin)
}

func (s SSH) openBackground(args, env []string, diagnostic io.Writer, grace time.Duration) (*process, error) {
	cmd := exec.Command(s.Program, args...)
	if len(env) > 0 {
		cmd.Env = append(cmd.Environ(), env...)
	}
	// A group of its own, so that its end is also that of the jump hosts' ssh.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p := &process{cmd: cmd, own: s.KeyFile != "", group: true, grace: grace}
	if err := p.startBackground(diagnostic); err != nil {
		return nil, &Problem{Reason: ReasonFailed, Text: "ssh could not be started: " + err.Error(), NeedsUser: true}
	}
	return p, nil
}

func openEnrollmentAccept(program, address string, prompts *enrollmentPrompts) (*process, error) {
	if !ValidAddress(address) {
		return nil, errors.New("this is no address for SSH")
	}
	ssh := SSH{Program: program, Address: address}
	args := ssh.arguments()
	args[len(args)-1] = find("peers accept 2>/dev/null")
	if prompts == nil {
		return ssh.openBackground(args, nil, nil, undoWithin)
	}
	args = append([]string{
		"-o", "BatchMode=no",
		"-o", "StrictHostKeyChecking=ask",
		"-o", "VerifyHostKeyDNS=no",
		"-o", "NoHostAuthenticationForLocalhost=no",
		"-o", "LogLevel=INFO",
	}, args...)
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	env := []string{"SSH_ASKPASS=" + executable, "SSH_ASKPASS_REQUIRE=force", "SSH_ASKPASS_PROMPT=", enrollmentPromptSocket + "=" + prompts.listener.Addr().String()}
	return ssh.openBackground(args, env, prompts, undoWithin)
}

// process is a running ssh as a stream.
type process struct {
	io.Writer
	io.Reader
	in, out           io.Closer
	cmd               *exec.Cmd
	own               bool // with a key of this connection
	group             bool
	grace             time.Duration
	errors            tail
	finishDiagnostics func()
	ended             sync.Once
	status            int
}

func (p *process) startBackground(diagnostic io.Writer) error {
	if diagnostic == nil {
		p.cmd.Stderr = &p.errors
		return p.start()
	}
	// Some OpenSSH packages write keyboard-interactive instructions to stderr only if it
	// is a terminal. This terminal is output only. Authentication answers still use askpass,
	// and the SSH command still exchanges protocol messages over separate pipes.
	master, terminal, err := pty.Open()
	if err != nil {
		return err
	}
	defer func() { _ = terminal.Close() }()
	p.cmd.Stderr = terminal
	if err := p.start(); err != nil {
		_ = master.Close()
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = master.Close() }()
		_, _ = io.Copy(io.MultiWriter(&p.errors, diagnostic), master)
	}()
	p.finishDiagnostics = func() {
		timer := time.NewTimer(endWithin)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			_ = master.Close()
		}
	}
	return nil
}

func (p *process) start() error {
	in, err := p.cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		return errors.Join(err, in.Close())
	}
	p.Writer, p.Reader, p.in, p.out = in, out, in, out
	p.cmd.WaitDelay = endWithin // for what holds on to its output
	return p.cmd.Start()
}

func (p *process) end() {
	p.ended.Do(func() {
		_ = p.in.Close() // the other side ends by this
		kill := time.AfterFunc(p.grace, func() {
			if p.group {
				_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
				return
			}
			_ = p.cmd.Process.Kill()
		})
		defer kill.Stop()
		_ = p.cmd.Wait() // its status says all
		if p.finishDiagnostics != nil {
			p.finishDiagnostics()
		}
		p.status = p.cmd.ProcessState.ExitCode()
	})
}

// Close ends ssh, and waits for it.
func (p *process) Close() error { p.end(); return nil }

// Why implements Stream.
func (p *process) Why() error {
	p.end()
	if problem := explain(p.status, p.errors.String(), p.own); problem != nil {
		return problem
	}
	return nil
}

// explain tells from what ssh said why there is no connection. ssh does not translate its messages.
func explain(status int, said string, own bool) *Problem {
	has := func(texts ...string) bool {
		for _, text := range texts {
			if strings.Contains(said, text) {
				return true
			}
		}
		return false
	}
	switch {
	case status == exitNotFound && own:
		return keyRefused()
	case status == exitNotFound:
		return &Problem{Reason: ReasonNotInstalled, Text: "SessionBay is not installed there. If that server has it under an earlier name, update it there with the one-line installer", NeedsUser: true}
	case status != exitSSH:
		return nil
	case has("REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return &Problem{Reason: ReasonHostKey, NeedsUser: true,
			Text: "the machine shows another host key than before. It was set up anew, or another machine answers. Connect once with ssh in a terminal to see more"}
	case has("Host key verification failed", "host key is known for"):
		return &Problem{Reason: ReasonHostKey, NeedsUser: true, Text: "its host key is not known here. Connect once with ssh in a terminal and accept it"}
	case has("Permission denied", "Too many authentication failures"):
		if own {
			return keyRefused()
		}
		return &Problem{Reason: ReasonKeyRefused, NeedsUser: true, Text: "SSH was refused. Your own SSH setup has to work without typing anything"}
	case has("Bad owner or permissions", "Bad configuration option", "bad permissions"):
		return &Problem{Reason: ReasonFailed, NeedsUser: true, Text: "ssh refuses its own files here: " + lastLine(said)}
	}
	return &Problem{Reason: ReasonUnreachable, Text: unreachable(has) + lastLine(said)}
}

// unreachable says in plain words what ssh said of the network. Its own words come after it.
func unreachable(has func(...string) bool) string {
	switch {
	case has("Could not resolve hostname"):
		return "its name is not known in this network. If it needs a VPN, is that on? SSH said: "
	case has("Connection refused"):
		return "the machine is on, but takes no SSH connection. SSH said: "
	case has("timed out", "No route to host", "etwork is unreachable", "Host is down", "not responding"):
		return "it does not answer. Is it on, and if it needs a VPN, is that on? SSH said: "
	}
	return "it cannot be reached: "
}

func keyRefused() *Problem {
	return &Problem{Reason: ReasonKeyRefused, NeedsUser: true,
		Text: "it no longer takes the key of this connection. Its line in ~/.ssh/authorized_keys there was removed or changed, or the machine was set up anew. Remove the server and add it again"}
}

func lastLine(said string) string {
	lines := strings.FieldsFunc(said, func(c rune) bool { return c == '\n' || c == '\r' })
	for i := len(lines) - 1; i >= 0; i-- {
		if line := peer.Plain(lines[i], 200); line != "" {
			return line
		}
	}
	return "ssh gave no reason"
}

// tail keeps the end of what is written to it.
type tail struct {
	mu  sync.Mutex
	raw []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.raw = append(t.raw, p...)
	if over := len(t.raw) - maxErrors; over > 0 {
		t.raw = append([]byte(nil), t.raw[over:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.raw)
}

// openAccept starts "sessionbay peers accept" on the other machine in front of the user, whom ssh can
// ask for a password or whether a host key is right.
func openAccept(program, address string, terminal io.Writer) (*process, error) {
	if !ValidAddress(address) {
		return nil, fmt.Errorf("%q is no address for SSH", address)
	}
	cmd := exec.Command(program, "-T", "-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no", "-o", "PermitLocalCommand=no",
		"-o", "RemoteCommand=none", "--", address, find("peers accept 2>/dev/null"))
	cmd.Env = os.Environ()
	p := &process{cmd: cmd, grace: undoWithin}
	cmd.Stderr = io.MultiWriter(terminal, &p.errors)
	return p, p.start()
}

// plainWriter shows in the user's terminal what ssh says, in which the other machine can mix whatever
// it likes: letters pass, and what steers a terminal does not.
type plainWriter struct {
	mu    sync.Mutex
	to    io.Writer
	rest  []byte // the beginning of a letter
	muted bool
}

func (p *plainWriter) mute() { p.mu.Lock(); defer p.mu.Unlock(); p.muted = true }

func (p *plainWriter) Write(raw []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.muted {
		return len(raw), nil
	}
	left := append(p.rest, raw...)
	var out []byte
	for len(left) > 0 && utf8.FullRune(left) {
		c, size := utf8.DecodeRune(left)
		switch {
		case c == '\t':
			out = append(out, ' ')
		case c == '\n', unicode.IsPrint(c) && (c != utf8.RuneError || size > 1):
			out = utf8.AppendRune(out, c)
		}
		left = left[size:]
	}
	p.rest = append([]byte(nil), left...)
	if _, err := p.to.Write(out); err != nil {
		return 0, err
	}
	return len(raw), nil
}
