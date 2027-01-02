package servers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/peer"
	"golang.org/x/sys/unix"
)

const (
	enrollmentPromptSocket = "SESSIONBAY_ENROLL_ASKPASS_SOCKET"
	maxEnrollmentPrompt    = 4096
	maxEnrollmentPrompts   = 24
	askpassTimeout         = 2 * time.Second
	// OpenSSH reads at most 1023 bytes from askpass, including the final newline.
	maxEnrollmentAnswer = 1022
)

// EnrollmentPrompt is a question from OpenSSH during enrollment.
type EnrollmentPrompt struct {
	Kind string
	Text string
}

// PromptFunc receives one question and returns the user's answer. The enrollment clears the answer
// after passing it to OpenSSH. Notices can arrive while a question is pending and do not need an
// answer. The callback must return when the context ends.
type PromptFunc func(context.Context, EnrollmentPrompt) ([]byte, error)

type enrollmentPrompts struct {
	listener *net.UnixListener
	dir      string
	ask      PromptFunc
	ctx      context.Context
	cancel   context.CancelFunc
	stderr   tail
	notices  chan struct{}
	sending  sync.Mutex
}

func newEnrollmentPrompts(ctx context.Context, ask PromptFunc) (*enrollmentPrompts, error) {
	dir, err := os.MkdirTemp("/tmp", "sessionbay-enroll-")
	if err != nil {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "ask"), Net: "unix"})
	if err != nil {
		_ = os.Remove(dir)
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	return &enrollmentPrompts{listener: listener, dir: dir, ask: ask, ctx: ctx, cancel: cancel, notices: make(chan struct{}, 1)}, nil
}

func (p *enrollmentPrompts) close() {
	p.cancel()
	_ = p.listener.Close()
	_ = os.Remove(p.dir)
}

type promptRequest struct {
	Text string
	Hint string
}

// Write keeps a bounded tail of authentication instructions and wakes the relay. SSH never waits
// on a browser to read its diagnostics.
func (p *enrollmentPrompts) Write(data []byte) (int, error) {
	if p.ctx.Err() == nil {
		_, _ = p.stderr.Write(data)
		select {
		case p.notices <- struct{}{}:
		default:
		}
	}
	return len(data), nil
}

func (p *enrollmentPrompts) notice() {
	p.sending.Lock()
	defer p.sending.Unlock()
	p.stderr.mu.Lock()
	raw := string(p.stderr.raw)
	clear(p.stderr.raw)
	p.stderr.raw = p.stderr.raw[:0]
	p.stderr.mu.Unlock()
	if text := plainEnrollmentText(raw); text != "" && p.ctx.Err() == nil {
		_, _ = p.ask(p.ctx, EnrollmentPrompt{Kind: "notice", Text: text})
	}
}

func (p *enrollmentPrompts) deliverNotices() {
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-p.notices:
			p.notice()
		}
	}
}

func (p *enrollmentPrompts) serve(sshPID int) {
	go p.deliverNotices()
	for asked := 0; asked < maxEnrollmentPrompts; {
		conn, err := p.listener.AcceptUnix()
		if err != nil {
			return
		}
		if p.answer(conn, sshPID) {
			asked++
		}
	}
	p.close()
}

var enrollmentWhitespace = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")

func plainEnrollmentText(text string) string {
	return peer.Plain(enrollmentWhitespace.Replace(text), maxEnrollmentPrompt)
}

func (p *enrollmentPrompts) answer(conn *net.UnixConn, sshPID int) bool {
	defer func() { _ = conn.Close() }()
	if err := p.ctx.Err(); err != nil {
		return false
	}
	if !sshPromptPeer(conn, sshPID) {
		return false
	}
	_ = conn.SetReadDeadline(time.Now().Add(askpassTimeout))
	var request promptRequest
	if err := json.NewDecoder(io.LimitReader(conn, 6*maxEnrollmentPrompt)).Decode(&request); err != nil {
		return false
	}
	kind := enrollmentPromptKind(request)
	if kind == "" {
		return false
	}
	// OpenSSH does not report the keyboard-interactive echo flag to askpass. Hide arbitrary replies.
	text := plainEnrollmentText(request.Text)
	if text == "" {
		text = "SSH needs an answer."
	}
	p.notice()
	answer, err := p.ask(p.ctx, EnrollmentPrompt{Kind: kind, Text: text})
	defer clear(answer)
	if err != nil || p.ctx.Err() != nil || len(answer) > maxEnrollmentAnswer || bytes.ContainsAny(answer, "\x00\r\n") {
		return true
	}
	_ = conn.SetWriteDeadline(time.Now().Add(askpassTimeout))
	_, _ = conn.Write(answer)
	_, _ = io.WriteString(conn, "\n")
	return true
}

// Only the SSH process started for this enrollment or an SSH descendant in its process group may
// ask. The peer PID comes from the Unix socket, so an ordinary Match exec or proxy helper cannot
// trigger askpass by inheriting the socket path.
func sshPromptPeer(conn *net.UnixConn, sshPID int) bool {
	pid, err := promptPeerPID(conn)
	if err != nil || pid <= 1 {
		return false
	}
	group, err := unix.Getpgid(pid)
	if err != nil || group != sshPID {
		return false
	}
	parent, _, err := promptProcess(pid)
	if err != nil {
		return false
	}
	if parent == sshPID {
		return true
	}
	next, executable, err := promptProcess(parent)
	if err != nil || executable != "ssh" {
		return false
	}
	for depth := 0; depth < 32 && next > 1; depth++ {
		if next == sshPID {
			return true
		}
		next, _, err = promptProcess(next)
		if err != nil {
			return false
		}
	}
	return false
}

func enrollmentPromptKind(request promptRequest) string {
	text := request.Text
	switch {
	case request.Hint == "none" && strings.HasPrefix(text, "Confirm user presence for key "):
		return "notice"
	case request.Hint == "confirm", strings.HasPrefix(text, "The authenticity of host ") &&
		strings.Contains(text, "Are you sure you want to continue connecting"):
		return "confirm"
	case isPasswordPrompt(text),
		strings.HasPrefix(text, "Enter passphrase for "),
		strings.HasPrefix(text, "Enter PIN for "),
		isPasswordChangePrompt(text):
		return "secret"
	}
	// OpenSSH prefixes keyboard-interactive prompts with the remote login.
	login, _, end := strings.Cut(text, ") ")
	if end && strings.HasPrefix(login, "(") && strings.Contains(login, "@") {
		return "secret"
	}
	return ""
}

// SSHAskpass dispatches the helper invoked by OpenSSH. Its environment names the private socket.
func SSHAskpass(args []string, out io.Writer) (code int, handled bool) {
	socket := os.Getenv(enrollmentPromptSocket)
	if socket == "" {
		return 0, false
	}
	return interactiveAskpass(socket, args, out), true
}

func isPasswordPrompt(prompt string) bool {
	login, found := strings.CutSuffix(prompt, "'s password: ")
	return found && isPromptLogin(login)
}

func isPasswordChangePrompt(prompt string) bool {
	verb, text, found := strings.Cut(prompt, " ")
	if !found || verb != "Enter" && verb != "Retype" {
		return false
	}
	login, change, found := strings.Cut(text, "'s ")
	phase, hasSuffix := strings.CutSuffix(change, " password: ")
	return found && hasSuffix && isPromptLogin(login) && (phase == "old" || phase == "new")
}

func isPromptLogin(login string) bool {
	user, host, at := strings.Cut(login, "@")
	return at && user != "" && host != "" && !strings.ContainsAny(login, " \t\r\n\x00")
}

func interactiveAskpass(socket string, args []string, out io.Writer) int {
	if len(args) != 1 || len(args[0]) > maxEnrollmentPrompt {
		return 1
	}
	request := promptRequest{Text: args[0], Hint: os.Getenv("SSH_ASKPASS_PROMPT")}
	if enrollmentPromptKind(request) == "" {
		return 1
	}
	conn, err := net.DialTimeout("unix", socket, askpassTimeout)
	if err != nil {
		return 1
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetWriteDeadline(time.Now().Add(askpassTimeout))
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return 1
	}
	answer, err := io.ReadAll(io.LimitReader(conn, maxEnrollmentAnswer+2))
	defer clear(answer)
	if err != nil || len(answer) == 0 || len(answer) > maxEnrollmentAnswer+1 || answer[len(answer)-1] != '\n' {
		return 1
	}
	if _, err := out.Write(answer); err != nil {
		return 1
	}
	return 0
}
