package servers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/engeloded/helmyard/internal/peer"
)

func TestSSHPasswordIsReadOnce(t *testing.T) {
	password := []byte(" fixture with spaces ")
	prompt, err := newSSHPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	defer prompt.close()
	t.Setenv(sshPasswordSocket, prompt.listener.Addr().String())
	dir := filepath.Dir(prompt.listener.Addr().String())
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatal("password socket directory is not private")
	}
	var answer bytes.Buffer
	if code, handled := SSHAskpass([]string{"Enter a key passphrase"}, &answer); !handled || code != 1 || answer.Len() != 0 {
		t.Fatal("a different SSH prompt returned data")
	}
	promptArgs := []string{"me@box's password: "}
	if code, handled := SSHAskpass(promptArgs, &answer); !handled || code != 0 || !bytes.Equal(answer.Bytes(), append(password, '\n')) {
		t.Fatal("first askpass call did not receive the password")
	}
	answer.Reset()
	if code, handled := SSHAskpass(promptArgs, &answer); !handled || code != 1 || answer.Len() != 0 {
		t.Fatal("a second askpass call returned data")
	}
	prompt.close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("password socket directory was left behind")
	}
}

func TestSSHPasswordCleanupWithoutPrompt(t *testing.T) {
	prompt, err := newSSHPassword([]byte("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(prompt.listener.Addr().String())
	prompt.close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("closed password socket still exists")
	}
}

func TestOpenSSHPasswordRequiresAKnownHost(t *testing.T) {
	client, err := exec.LookPath("ssh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	private := must(NewPair()).private
	signer := must(ssh.ParsePrivateKey(private))
	// These are stand-in passwords for a private SSH server.
	password := []byte("fixture SSH pass")
	var attempts atomic.Int32
	cfg := ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, supplied []byte) (*ssh.Permissions, error) {
		attempts.Add(1)
		if !bytes.Equal(supplied, password) {
			return nil, errors.New("refused by fixture")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	listener := must(net.Listen("tcp", "127.0.0.1:0"))
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().(*net.TCPAddr)
	known := filepath.Join(dir, "known_hosts")
	wrapper := filepath.Join(dir, "ssh")
	if err := os.WriteFile(wrapper, []byte(fmt.Sprintf("#!/bin/sh\nexec %q -o %q -o GlobalKnownHostsFile=none \"$@\"\n", client, "UserKnownHostsFile="+known)), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name             string
		known            bool
		password         []byte
		reason           string
		passwordAttempts int32
	}{
		{"unknown host", false, password, ReasonHostKey, 0},
		{"wrong password", true, []byte("another fixture"), ReasonPasswordRefused, 1},
		{"known host", true, password, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts.Store(0)
			hostKey := ""
			if tc.known {
				hostKey = fmt.Sprintf("[%s]:%d %s", address.IP, address.Port, ssh.MarshalAuthorizedKey(signer.PublicKey()))
			}
			if err := os.WriteFile(known, []byte(hostKey), 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				serveSSHPasswordTest(listener, &cfg)
			}()
			offer, err := askInBackground(t.Context(), wrapper, "ssh://me@"+address.String(), "", "", "", tc.password)
			if offer != nil {
				_ = offer.Close()
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("SSH fixture did not end")
			}
			var problem *Problem
			if tc.reason == "" {
				if err != nil || offer == nil || offer.Hello.ServerID != thereID {
					t.Fatalf("enrollment handshake failed: %v", err)
				}
			} else if !errors.As(err, &problem) || problem.Reason != tc.reason {
				t.Fatalf("wrong reason for refused connection: %v", err)
			}
			if n := attempts.Load(); n != tc.passwordAttempts {
				t.Fatalf("password attempted %d times, want %d", n, tc.passwordAttempts)
			}
		})
	}
}

// The fixture supports one SSH session and the initial, read-only enrollment offer.
func serveSSHPasswordTest(listener net.Listener, config *ssh.ServerConfig) {
	client, err := listener.Accept()
	if err != nil {
		return
	}
	defer func() { _ = client.Close() }()
	_ = client.SetDeadline(time.Now().Add(10 * time.Second))
	conn, channels, requests, err := ssh.NewServerConn(client, config)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	go ssh.DiscardRequests(requests)
	incoming := <-channels
	if incoming == nil {
		return
	}
	channel, requests, err := incoming.Accept()
	if err != nil {
		return
	}
	defer func() { _ = channel.Close() }()
	for request := range requests {
		if request.Type != "exec" {
			_ = request.Reply(false, nil)
			continue
		}
		_ = request.Reply(true, nil)
		reader := bufio.NewReader(channel)
		if _, err := reader.ReadString('\n'); err != nil {
			return
		}
		body, _ := json.Marshal(answered{Hello: &peer.Hello{Level: peer.APILevel, ServerID: thereID}})
		_, _ = fmt.Fprintf(channel, "%s%s\n", acceptMark, body)
		_, _ = io.Copy(io.Discard, reader)
		return
	}
}
