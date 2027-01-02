package servers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/peer"
)

// bridgeEnv makes the test program a bridge to the daemon at that address.
const bridgeEnv = "SESSIONBAY_TEST_BRIDGE"

func TestMain(m *testing.M) {
	if code, handled := SSHAskpass(os.Args[1:], os.Stdout); handled {
		os.Exit(code)
	}
	if file := os.Getenv(enrollmentKeysEnv); file != "" {
		os.Exit(testAcceptOverSSH(file))
	}
	if to := os.Getenv(bridgeEnv); to != "" {
		stream := struct {
			io.ReadCloser
			io.Writer
		}{os.Stdin, os.Stdout}
		_ = peer.Serve(context.Background(), stream, peer.Daemon{Address: to, TokenHeader: "X"}, "me")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// realSSH is an SSH server of this test on a free port, with keys, a configuration and a client of
// its own. Nothing of the user's is read or written.
type realSSH struct {
	t                 *testing.T
	dir, keys, client string
}

func (r *realSSH) write(name, text string, mode os.FileMode) string {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		r.t.Fatal(err)
	}
	return path
}

// key makes a pair, and returns the private file and the public line.
func (r *realSSH) key(name string) (string, string) {
	r.t.Helper()
	pair, err := NewPair()
	if err != nil {
		r.t.Fatal(err)
	}
	return r.write(name, string(pair.private), 0o600), pair.Public
}

func newRealSSH(t *testing.T) *realSSH {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the SSH server of macOS does not run as a user's program")
	}
	// The folder of an unpacked package will do too.
	root := os.Getenv("SESSIONBAY_TEST_SSHD_ROOT")
	program := filepath.Join(cmp.Or(root, "/"), "usr/sbin/sshd")
	if _, err := os.Stat(program); err != nil {
		t.Skip("there is no SSH server: install openssh-server, or name an unpacked one in SESSIONBAY_TEST_SSHD_ROOT")
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	r := &realSSH{t: t, dir: t.TempDir()}
	r.keys = filepath.Join(r.dir, ".ssh", "authorized_keys")
	host, public := r.key("host")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	config := fmt.Sprintf("ListenAddress 127.0.0.1:%d\nHostKey %s\nAuthorizedKeysFile %s\nStrictModes no\nUsePAM no\nPasswordAuthentication no\n"+
		"KbdInteractiveAuthentication no\nPidFile none\n", port, host, r.keys)
	if root != "" {
		config += "SshdSessionPath " + filepath.Join(root, "usr/lib/openssh/sshd-session") + "\nSshdAuthPath " + filepath.Join(root, "usr/lib/openssh/sshd-auth") + "\n"
	}
	var said tail
	server := exec.Command(program, "-D", "-e", "-f", r.write("sshd_config", config, 0o600))
	server.Stderr = &said
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Process.Kill(); _ = server.Wait() })
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no SSH server: %s", said.String())
		}
	}
	r.write("known_hosts", fmt.Sprintf("[127.0.0.1]:%d %s\n", port, public), 0o600)
	r.write("ssh_config", fmt.Sprintf("Host box\n HostName 127.0.0.1\n Port %d\n User %s\n UserKnownHostsFile %s\n GlobalKnownHostsFile none\nInclude %s/more*\n",
		port, me.Username, filepath.Join(r.dir, "known_hosts"), r.dir), 0o600)
	r.client = r.write("ssh", "#!/bin/sh\nexec /usr/bin/ssh -F "+filepath.Join(r.dir, "ssh_config")+" \"$@\"\n", 0o700)
	return r
}

func (r *realSSH) reason(through SSH) string {
	r.t.Helper()
	link, err := Connect(r.t.Context(), through)
	if err == nil {
		_ = link.Close()
		return "connected"
	}
	var problem *Problem
	if !errors.As(err, &problem) {
		r.t.Fatal(err)
	}
	return problem.Reason
}

func TestWithARealSSHServer(t *testing.T) {
	r := newRealSSH(t)
	t.Run("browser enrollment", testBrowserEnrollmentOverSSH)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == peer.ConnectPath {
			_, _ = io.WriteString(w, `{"secret":"s","hello":{"level":1,"server_id":"`+thereID+`"}}`+"\n")
			_ = http.NewResponseController(w).Flush()
			<-q.Context().Done()
			return
		}
		_, _ = io.WriteString(w, "from there")
	}))
	t.Cleanup(daemon.Close)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A path with a space, which two shells read.
	if err := os.Mkdir(filepath.Join(r.dir, "a folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	program := r.write("a folder/sessionbay", fmt.Sprintf("#!/bin/sh\n[ \"$*\" = 'bridge --peer 0123456789abcdef' ] || exit 9\n%s=%s exec %s\n",
		bridgeEnv, daemon.Listener.Addr(), self), 0o700)
	key, public := r.key("key")
	through := SSH{Program: r.client, Address: "box", KeyFile: key}
	if got := r.reason(through); got != ReasonKeyRefused {
		t.Errorf("before the line is there: %s", got)
	}
	line, err := authkeys.Line(program, authkeys.Entry{ID: "0123456789abcdef", Name: "laptop"}, public)
	if err != nil {
		t.Fatal(err)
	}
	if err := authkeys.Add(r.keys, line); err != nil {
		t.Fatal(err)
	}

	link, err := Connect(t.Context(), through)
	if err != nil {
		t.Fatal(err)
	}
	response, err := (&http.Client{Transport: link.Transport()}).Get("http://server/api/sessions")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	if _ = response.Body.Close(); string(body) != "from there" {
		t.Errorf("%q", body)
	}
	_ = link.Close()

	// The key opens nothing but the bridge.
	plain := func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, r.client, append([]string{"-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-i", key}, args...)...).CombinedOutput()
		return string(out)
	}
	if out := plain("box", "echo a-shell-of-$((40+2))"); strings.Contains(out, "a-shell-of-42") || !strings.Contains(out, "sessionbay-bridge: ") {
		t.Errorf("a command: %s", out)
	}
	if out := plain("-tt", "box"); !strings.Contains(out, "PTY allocation request failed") {
		t.Errorf("a terminal: %s", out)
	}
	if out := plain("-W", daemon.Listener.Addr().String(), "box"); !strings.Contains(out, "prohibited") {
		t.Errorf("a forwarding: %s", out)
	}

	// Another key of the user, with a shell, does not open the bridge again.
	other, otherPublic := r.key("other")
	r.write("more", "IdentityFile "+other+"\n", 0o600)
	if err := authkeys.Remove(r.keys, "0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.keys, []byte(otherPublic+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := plain("box", "echo a-shell-of-$((40+2))"); !strings.Contains(out, "a-shell-of-42") {
		t.Fatalf("the test is worth nothing: the other key opens no shell: %s", out)
	}
	if got := r.reason(through); got != ReasonKeyRefused {
		t.Errorf("revoked: %s", got)
	}

	known := filepath.Join(r.dir, "known_hosts")
	at, _, _ := strings.Cut(string(must(os.ReadFile(known))), " ")
	r.write("known_hosts", at+" "+otherPublic+"\n", 0o600)
	if got := r.reason(through); got != ReasonHostKey {
		t.Errorf("another host key: %s", got)
	}
	r.write("known_hosts", "", 0o600)
	if got := r.reason(through); got != ReasonHostKey {
		t.Errorf("an unknown host key: %s", got)
	}
	if after := must(os.ReadFile(known)); len(after) > 0 {
		t.Errorf("accepted by itself: %s", after)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
