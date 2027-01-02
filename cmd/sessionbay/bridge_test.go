package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/servers"
)

// pipes is a program's input and output as one stream.
type pipes struct {
	io.Reader
	io.WriteCloser
}

// serve runs a daemon of this home and returns what ends it.
func (h *home) serve() (stop func()) {
	h.t.Helper()
	cmd, out := h.program("serve")
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = cmd.Process.Kill() })
	for deadline := time.Now().Add(30 * time.Second); !strings.Contains(out.String(), "listening"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			h.t.Fatalf("no daemon: %s", out.String())
		}
	}
	return func() {
		h.t.Helper()
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if code := wait(h.t, cmd); code != 0 {
			h.t.Errorf("the daemon: exit %d: %s", code, out.String())
		}
	}
}

// bridge starts one as SSH would.
func (h *home) bridge() (*exec.Cmd, pipes) { h.t.Helper(); return h.piped("bridge") }

// piped starts a program whose input and output the test holds.
func (h *home) piped(args ...string) (*exec.Cmd, pipes) {
	h.t.Helper()
	cmd, _ := h.program(args...)
	cmd.Stdout = nil
	in, err := cmd.StdinPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd, pipes{out, in}
}

func TestBridge(t *testing.T) {
	h := newHome(t)
	stop := h.serve()
	ask := func(link *peer.Link, path string) (int, string) {
		t.Helper()
		response, err := (&http.Client{Transport: link.Transport()}).Get("http://server" + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(body)
	}

	cmd, stream := h.bridge()
	link, err := peer.Open(t.Context(), stream)
	if err != nil {
		t.Fatal(err)
	}
	id, err := os.ReadFile(filepath.Join(h.dir, "data", "server-id"))
	if err != nil || link.Hello.ServerID != string(id) || link.Hello.Level != peer.APILevel || !link.Hello.Alerts {
		t.Errorf("%+v %v", link.Hello, err)
	}
	if status, body := ask(link, "/api/sessions"); status != 200 || !strings.Contains(body, `"items":[]`) {
		t.Errorf("%d %s", status, body)
	}
	if status, _ := ask(link, "/api/config"); status != 403 {
		t.Errorf("the configuration: %d", status)
	}
	if err := link.Close(); err != nil { // as when the hub or SSH ends
		t.Error(err)
	}
	if code := wait(t, cmd); code != 0 {
		t.Errorf("the bridge: exit %d", code)
	}

	// The daemon does not wait for its bridges, and they end with it.
	cmd, stream = h.bridge()
	if link, err = peer.Open(t.Context(), stream); err != nil {
		t.Fatal(err)
	}
	stop()
	if code := wait(t, cmd); code != 0 {
		t.Errorf("the bridge after its daemon: exit %d", code)
	}
	<-link.Done()

	cmd, stream = h.bridge()
	var refusal *peer.Refusal
	if _, err := peer.Open(t.Context(), stream); !errors.As(err, &refusal) || refusal.Reason != peer.NotRunning {
		t.Errorf("without a daemon: %v", err)
	}
	if code := wait(t, cmd); code != exitNoDaemon {
		t.Errorf("exit %d", code)
	}
}

// SSH does not end a login when its key is taken away, and that login can start the bridge again.
func TestARevokedBridge(t *testing.T) {
	h := newHome(t)
	h.serve()
	refused := func(reason string) {
		t.Helper()
		_, stream := h.piped("bridge", "--peer", "0123456789abcdef")
		var refusal *peer.Refusal
		if _, err := peer.Open(t.Context(), stream); !errors.As(err, &refusal) || refusal.Reason != reason {
			t.Errorf("%v, not %s", err, reason)
		}
	}
	refused(peer.Revoked)
	pair, err := servers.NewPair()
	if err != nil {
		t.Fatal(err)
	}
	line, err := authkeys.Line("/bin/sessionbay", authkeys.Entry{ID: "0123456789abcdef", Name: "laptop"}, pair.Public)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(h.keysFile()), 0o700), os.WriteFile(h.keysFile(), []byte("pty,"+line+"\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	refused(peer.LineChanged)
}
