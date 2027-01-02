package servers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/engeloded/sessionbay/internal/peer"
)

func TestOpenSSHEnrollmentPromptsForHostAndKeyboardInteractive(t *testing.T) {
	client := must(exec.LookPath("ssh"))
	dir := t.TempDir()
	known := filepath.Join(dir, "known_hosts")
	wrapper := filepath.Join(dir, "ssh")
	if err := os.WriteFile(wrapper, []byte(fmt.Sprintf("#!/bin/sh\nexec %q -F none -o %q -o GlobalKnownHostsFile=none \"$@\"\n", client, "UserKnownHostsFile="+known)), 0o700); err != nil {
		t.Fatal(err)
	}
	signer := must(ssh.ParsePrivateKey(must(NewPair()).private))
	listener := must(net.Listen("tcp", "127.0.0.1:0"))
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().(*net.TCPAddr)
	var attempts atomic.Int32
	const code = "fixture code"
	cfg := ssh.ServerConfig{KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
		attempts.Add(1)
		replies, err := challenge("", "Use the fixture authenticator.", []string{"Verification code: "}, []bool{false})
		if err != nil || len(replies) != 1 || replies[0] != code {
			return nil, errors.New("verification refused by fixture")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	for _, tc := range []struct {
		name     string
		host     string
		trust    bool
		offer    bool
		expected string
	}{
		{"declined", "", false, false, "confirm"},
		{"verified fingerprint", "", true, true, "confirm,secret"},
		{"known host", "known", true, true, "secret"},
		{"changed host", "changed", false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostKey := ""
			switch tc.host {
			case "known":
				hostKey = fmt.Sprintf("[%s]:%d %s", address.IP, address.Port, ssh.MarshalAuthorizedKey(signer.PublicKey()))
			case "changed":
				changed := must(ssh.ParsePrivateKey(must(NewPair()).private))
				hostKey = fmt.Sprintf("[%s]:%d %s", address.IP, address.Port, ssh.MarshalAuthorizedKey(changed.PublicKey()))
			}
			if err := os.WriteFile(known, []byte(hostKey), 0o600); err != nil {
				t.Fatal(err)
			}
			attempts.Store(0)
			asked := make(chan string, 8)
			instructions := make(chan string, 8)
			done := make(chan struct{})
			go func() {
				defer close(done)
				serveSSHEnrollmentTest(listener, &cfg)
			}()
			offer, err := askWithPrompts(t.Context(), wrapper, "ssh://me@"+address.String(), "", "", "", func(_ context.Context, prompt EnrollmentPrompt) ([]byte, error) {
				if prompt.Kind == "notice" {
					instructions <- prompt.Text
					return nil, nil
				}
				asked <- prompt.Kind
				switch prompt.Kind {
				case "confirm":
					fingerprint := ssh.FingerprintSHA256(signer.PublicKey())
					if !strings.Contains(prompt.Text, fingerprint) {
						t.Error("the host question did not include the host key fingerprint")
					}
					if tc.trust {
						return []byte(fingerprint), nil
					}
					return []byte("no"), nil
				case "secret":
					if !strings.Contains(prompt.Text, "Verification code") {
						t.Error("the authentication question was not shown")
					}
					return []byte(code), nil
				}
				return nil, errors.New("unexpected prompt")
			})
			if offer != nil {
				_ = offer.Close()
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("SSH fixture did not end")
			}
			var prompts []string
			for len(asked) > 0 {
				prompts = append(prompts, <-asked)
			}
			if got := strings.Join(prompts, ","); got != tc.expected {
				t.Fatalf("prompt kinds %q, want %q, SSH result %v", got, tc.expected, err)
			}
			if tc.offer {
				found := false
				for len(instructions) > 0 {
					found = found || strings.Contains(<-instructions, "fixture authenticator")
					if found {
						break
					}
				}
				if !found {
					t.Error("keyboard-interactive instructions were not relayed")
				}
				if err != nil || offer == nil || offer.Hello.ServerID != thereID || attempts.Load() != 1 {
					t.Fatalf("enrollment handshake failed: %v", err)
				}
			} else if err == nil || attempts.Load() != 0 {
				t.Fatal("SSH authenticated before the host key was trusted")
			}
		})
	}
}

func TestOpenSSHEnrollmentPromptsForKeyPassphrase(t *testing.T) {
	client := must(exec.LookPath("ssh"))
	dir := t.TempDir()
	known := filepath.Join(dir, "known_hosts")
	identity := filepath.Join(dir, "identity")
	wrapper := filepath.Join(dir, "ssh")
	const phrase = "fixture key phrase"
	key := must(ssh.ParseRawPrivateKey(must(NewPair()).private))
	signer := must(ssh.NewSignerFromKey(key))
	encrypted := must(ssh.MarshalPrivateKeyWithPassphrase(key, "enrollment fixture", []byte(phrase)))
	if err := os.WriteFile(identity, pem.EncodeToMemory(encrypted), 0o600); err != nil {
		t.Fatal(err)
	}
	host := must(ssh.ParsePrivateKey(must(NewPair()).private))
	listener := must(net.Listen("tcp", "127.0.0.1:0"))
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().(*net.TCPAddr)
	hostKey := fmt.Sprintf("[%s]:%d %s", address.IP, address.Port, ssh.MarshalAuthorizedKey(host.PublicKey()))
	if err := os.WriteFile(known, []byte(hostKey), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nexec %q -F none -o %q -o GlobalKnownHostsFile=none -o IdentitiesOnly=yes -i %q \"$@\"\n",
		client, "UserKnownHostsFile="+known, identity)
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, offered ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(offered.Marshal(), signer.PublicKey().Marshal()) {
			return nil, errors.New("wrong fixture key")
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
	done := make(chan struct{})
	go func() {
		defer close(done)
		serveSSHEnrollmentTest(listener, &cfg)
	}()
	asked := make(chan struct{}, 4)
	offer, err := askWithPrompts(t.Context(), wrapper, "ssh://me@"+address.String(), "", "", "", func(_ context.Context, prompt EnrollmentPrompt) ([]byte, error) {
		if prompt.Kind == "notice" {
			return nil, nil
		}
		if prompt.Kind != "secret" || !strings.Contains(prompt.Text, "passphrase") {
			return nil, errors.New("unexpected prompt")
		}
		asked <- struct{}{}
		return []byte(phrase), nil
	})
	if offer != nil {
		_ = offer.Close()
	}
	if err != nil || offer == nil || offer.Hello.ServerID != thereID || len(asked) != 1 {
		t.Fatalf("encrypted SSH identity did not enroll: %v", err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SSH fixture did not end")
	}
}

func TestOpenSSHEnrollmentRetriesPasswordPrompt(t *testing.T) {
	client := must(exec.LookPath("ssh"))
	dir := t.TempDir()
	known := filepath.Join(dir, "known_hosts")
	wrapper := filepath.Join(dir, "ssh")
	host := must(ssh.ParsePrivateKey(must(NewPair()).private))
	listener := must(net.Listen("tcp", "127.0.0.1:0"))
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().(*net.TCPAddr)
	hostKey := fmt.Sprintf("[%s]:%d %s", address.IP, address.Port, ssh.MarshalAuthorizedKey(host.PublicKey()))
	if err := os.WriteFile(known, []byte(hostKey), 0o600); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nexec %q -F none -o %q -o GlobalKnownHostsFile=none \"$@\"\n", client, "UserKnownHostsFile="+known)
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	const fixtureAnswer = " fixture with spaces "
	var attempts atomic.Int32
	cfg := ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, answer []byte) (*ssh.Permissions, error) {
		attempts.Add(1)
		if string(answer) != fixtureAnswer {
			return nil, errors.New("password refused by fixture")
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
	done := make(chan struct{})
	go func() {
		defer close(done)
		serveSSHEnrollmentTest(listener, &cfg)
	}()
	var asked atomic.Int32
	offer, err := askWithPrompts(t.Context(), wrapper, "ssh://me@"+address.String(), "", "", "", func(_ context.Context, prompt EnrollmentPrompt) ([]byte, error) {
		if prompt.Kind == "notice" {
			return nil, nil
		}
		if prompt.Kind != "secret" || !strings.Contains(prompt.Text, "password:") {
			return nil, errors.New("unexpected prompt")
		}
		if asked.Add(1) == 1 {
			return []byte("incorrect fixture"), nil
		}
		return []byte(fixtureAnswer), nil
	})
	if offer != nil {
		_ = offer.Close()
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SSH fixture did not end")
	}
	if err != nil || offer == nil || offer.Hello.ServerID != thereID || asked.Load() != 2 || attempts.Load() != 2 {
		t.Fatalf("password retry failed: %v", err)
	}
}

func TestSSHEnrollmentRejectsAskpassOutsideTheStartedProcessGroup(t *testing.T) {
	prompts, err := newEnrollmentPrompts(t.Context(), func(context.Context, EnrollmentPrompt) ([]byte, error) {
		t.Error("an unrelated process produced an enrollment prompt")
		return nil, errors.New("unexpected request")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer prompts.close()
	t.Setenv(enrollmentPromptSocket, prompts.listener.Addr().String())
	go prompts.serve(os.Getpid())
	var answer bytes.Buffer
	if code, handled := SSHAskpass([]string{"me@box's password: "}, &answer); !handled || code != 1 || answer.Len() != 0 {
		t.Fatal("an unrelated process received an enrollment answer")
	}
}

func TestSSHEnrollmentRecognizesHardwarePrompts(t *testing.T) {
	for _, test := range []struct {
		request promptRequest
		kind    string
	}{
		{promptRequest{Hint: "none", Text: "Confirm user presence for key ED25519-SK SHA256:fixture"}, "notice"},
		{promptRequest{Text: "Enter PIN for ED25519-SK key fixture: "}, "secret"},
		{promptRequest{Text: "Enter me@box's old password: "}, "secret"},
		{promptRequest{Text: "Retype me@box's new password: "}, "secret"},
		{promptRequest{Text: "status"}, ""},
	} {
		if got := enrollmentPromptKind(test.request); got != test.kind {
			t.Errorf("kind %q, want %q", got, test.kind)
		}
	}
}

// The fixture supports one SSH session and the initial, read-only enrollment offer.
func serveSSHEnrollmentTest(listener net.Listener, config *ssh.ServerConfig) {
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
