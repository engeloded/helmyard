package servers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestOpenSSHEnrollmentPromptsThroughConfiguredJump(t *testing.T) {
	client := must(exec.LookPath("ssh"))
	dir := t.TempDir()
	jump := must(net.Listen("tcp", "127.0.0.1:0"))
	target := must(net.Listen("tcp", "127.0.0.1:0"))
	t.Cleanup(func() { _ = jump.Close(); _ = target.Close() })
	jumpAddress := jump.Addr().(*net.TCPAddr)
	targetAddress := target.Addr().(*net.TCPAddr)
	signer := must(ssh.ParsePrivateKey(must(NewPair()).private))
	const jumpAnswer, targetAnswer = "fixture jump answer", "fixture destination answer"
	known := filepath.Join(dir, "known_hosts")
	knownEntries := fmt.Sprintf("[127.0.0.1]:%d %s[127.0.0.1]:%d %s",
		jumpAddress.Port, ssh.MarshalAuthorizedKey(signer.PublicKey()), targetAddress.Port, ssh.MarshalAuthorizedKey(signer.PublicKey()))
	if err := os.WriteFile(known, []byte(knownEntries), 0o600); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf("Host jump-box\n HostName 127.0.0.1\n Port %d\n User jump-user\nHost target-box\n HostName 127.0.0.1\n Port %d\n User target-user\n ProxyJump jump-box\nHost *\n UserKnownHostsFile %s\n GlobalKnownHostsFile none\n",
		jumpAddress.Port, targetAddress.Port, known)
	configPath := filepath.Join(dir, "ssh_config")
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "ssh")
	script := fmt.Sprintf("#!/bin/sh\nexec %q -F %q \"$@\"\n", client, configPath)
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	var prompts atomic.Int32
	targetConfig := enrollmentPasswordFixture(targetAnswer, signer)
	jumpConfig := enrollmentPasswordFixture(jumpAnswer, signer)
	targetDone, jumpDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(targetDone)
		serveSSHEnrollmentTest(target, targetConfig)
	}()
	go func() {
		defer close(jumpDone)
		serveEnrollmentJump(jump, jumpConfig, targetAddress)
	}()
	offer, err := askWithPrompts(t.Context(), wrapper, "target-box", "", "", "", func(_ context.Context, prompt EnrollmentPrompt) ([]byte, error) {
		if prompt.Kind == "notice" {
			return nil, nil
		}
		prompts.Add(1)
		switch {
		case strings.HasPrefix(prompt.Text, "jump-user@"):
			return []byte(jumpAnswer), nil
		case strings.HasPrefix(prompt.Text, "target-user@"):
			return []byte(targetAnswer), nil
		}
		return nil, errors.New("unexpected fixture SSH prompt")
	})
	if offer != nil {
		_ = offer.Close()
	}
	if err != nil || offer == nil || offer.Hello.ServerID != thereID || prompts.Load() != 2 {
		t.Fatalf("configured SSH jump enrollment failed: %v, with %d prompts", err, prompts.Load())
	}
	for _, done := range []<-chan struct{}{targetDone, jumpDone} {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("SSH fixture did not end")
		}
	}
}

func enrollmentPasswordFixture(want string, signer ssh.Signer) *ssh.ServerConfig {
	config := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, got []byte) (*ssh.Permissions, error) {
		if string(got) != want {
			return nil, errors.New("fixture authentication refused")
		}
		return nil, nil
	}}
	config.AddHostKey(signer)
	return config
}

// The test jump only opens the loopback destination that belongs to this test.
func serveEnrollmentJump(listener net.Listener, config *ssh.ServerConfig, target *net.TCPAddr) {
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
	if incoming == nil || incoming.ChannelType() != "direct-tcpip" {
		return
	}
	var address struct {
		Host     string
		Port     uint32
		From     string
		FromPort uint32
	}
	if err := ssh.Unmarshal(incoming.ExtraData(), &address); err != nil ||
		net.JoinHostPort(address.Host, strconv.FormatUint(uint64(address.Port), 10)) != target.String() {
		_ = incoming.Reject(ssh.Prohibited, "unexpected fixture destination")
		return
	}
	remote, err := net.DialTCP("tcp", nil, target)
	if err != nil {
		return
	}
	defer func() { _ = remote.Close() }()
	channel, requests, err := incoming.Accept()
	if err != nil {
		return
	}
	defer func() { _ = channel.Close() }()
	go ssh.DiscardRequests(requests)
	go func() { _, _ = io.Copy(remote, channel); _ = remote.CloseWrite() }()
	_, _ = io.Copy(channel, remote)
}
