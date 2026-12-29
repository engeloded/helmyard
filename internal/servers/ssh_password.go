package servers

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	sshPasswordSocket = "HELMYARD_SSH_ASKPASS_SOCKET"
	maxSSHPassword    = 1024
	askpassTimeout    = 2 * time.Second
)

// sshPassword gives the OpenSSH helper one answer over a private, local socket.
type sshPassword struct {
	dir      string
	listener *net.UnixListener
	done     chan struct{}
}

func newSSHPassword(password []byte) (*sshPassword, error) {
	if len(password) == 0 || len(password) > maxSSHPassword || bytes.IndexAny(password, "\x00\r\n") >= 0 {
		return nil, errors.New("invalid SSH password")
	}
	// Unix socket paths are short on both supported systems.
	dir, err := os.MkdirTemp("/tmp", "helmyard-askpass-")
	if err != nil {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "answer"), Net: "unix"})
	if err != nil {
		_ = os.Remove(dir)
		return nil, err
	}
	prompt := &sshPassword{dir: dir, listener: listener, done: make(chan struct{})}
	secret := make([]byte, len(password)+1)
	copy(secret, password)
	secret[len(password)] = '\n'
	go prompt.answer(secret)
	return prompt, nil
}

func (p *sshPassword) answer(secret []byte) {
	defer close(p.done)
	defer clear(secret)
	conn, err := p.listener.AcceptUnix()
	// Unlink the socket before answering to prevent a second use.
	_ = p.listener.Close()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetWriteDeadline(time.Now().Add(askpassTimeout))
	_, _ = conn.Write(secret)
}

func (p *sshPassword) close() {
	_ = p.listener.Close()
	<-p.done
	_ = os.Remove(p.dir)
}

// SSHAskpass handles an OpenSSH askpass invocation. The environment only names
// the one-shot socket. The helper writes the password exclusively to SSH's pipe.
func SSHAskpass(args []string, out io.Writer) (code int, handled bool) {
	address := os.Getenv(sshPasswordSocket)
	if address == "" {
		return 0, false
	}
	if len(args) != 1 || !isPasswordPrompt(args[0]) {
		return 1, true
	}
	conn, err := net.DialTimeout("unix", address, askpassTimeout)
	if err != nil {
		return 1, true
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(askpassTimeout))
	answer, err := io.ReadAll(io.LimitReader(conn, maxSSHPassword+2))
	defer clear(answer)
	if err != nil || len(answer) < 2 || len(answer) > maxSSHPassword+1 || answer[len(answer)-1] != '\n' {
		return 1, true
	}
	if _, err := out.Write(answer); err != nil {
		return 1, true
	}
	return 0, true
}

func isPasswordPrompt(prompt string) bool {
	login, ok := strings.CutSuffix(prompt, "'s password: ")
	user, host, at := strings.Cut(login, "@")
	return ok && at && user != "" && host != "" && !strings.ContainsAny(login, " \t\r\n\x00")
}

func passwordArguments(args []string) []string {
	// Ignore executable SSH configuration (including Match exec, jump hosts,
	// proxies and KnownHostsCommand) while the password socket exists.
	// OpenSSH keeps the first value of each -o option.
	return append([]string{
		"-F", "none",
		"-o", "BatchMode=no",
		"-o", "PreferredAuthentications=password",
		"-o", "PasswordAuthentication=yes",
		"-o", "KbdInteractiveAuthentication=no",
		"-o", "PubkeyAuthentication=no",
		"-o", "NumberOfPasswordPrompts=1",
		"-o", "VerifyHostKeyDNS=no",
		"-o", "NoHostAuthenticationForLocalhost=no",
	}, args...)
}
