package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/doctor"
)

// stubbed is a home whose PATH holds only stubs of the system's programs, so that doctor and
// the daemon cannot reach the user's systemd.
func stubbed(t *testing.T) (*home, func(args ...string) (*exec.Cmd, *lockedBuffer, *lockedBuffer)) {
	t.Helper()
	h := newHome(t)
	bin := filepath.Join(h.dir, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tmux", "bash", "sh"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range map[string]string{"systemctl": "echo running", "loginctl": "echo yes", "claude": "exit 1", "codex": "exit 1"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return h, func(args ...string) (*exec.Cmd, *lockedBuffer, *lockedBuffer) {
		cmd, out := h.program(args...)
		errs := &lockedBuffer{}
		cmd.Stderr = errs
		for i, kv := range cmd.Env {
			if strings.HasPrefix(kv, "PATH=") {
				cmd.Env[i] = "PATH=" + bin
			}
		}
		cmd.Env = append(cmd.Env, "SESSIONBAY_SESSION_PATH="+bin)
		return cmd, out, errs
	}
}

func TestDoctor(t *testing.T) {
	_, program := stubbed(t)
	doctorRun := func(args ...string) (int, string, string) {
		cmd, out, errs := program(append([]string{"doctor"}, args...)...)
		cmd.Env = append(cmd.Env, "AWS_PROFILE=marker-value")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		code := wait(t, cmd)
		if said := out.String() + errs.String(); strings.Contains(said, "marker-value") {
			t.Errorf("a value is shown: %s", said)
		}
		return code, out.String(), errs.String()
	}
	if code, out, errs := doctorRun(); code != 1 || !strings.Contains(out, "no daemon") || !strings.Contains(out, "tmux: tmux ") {
		t.Errorf("without a daemon: %d %q %q", code, out, errs)
	}
	for _, args := range [][]string{{"extra"}, {"--nope"}, {"--no-agents", "--agent", "claude"}} {
		if code, _, _ := doctorRun(args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}

	daemon, said, errs := program("serve")
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Process.Kill(); _ = daemon.Wait() })
	for deadline := time.Now().Add(30 * time.Second); !strings.Contains(errs.String(), "listening"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no daemon: %s %s", said.String(), errs.String())
		}
	}
	// With no terminal and no --yes no agent is run.
	code, out, _ := doctorRun("--json")
	var checks []doctor.Check
	if err := json.Unmarshal([]byte(out), &checks); err != nil {
		t.Fatalf("%v: %q", err, out)
	}
	found := map[string]doctor.Check{}
	for _, c := range checks {
		found[c.Area] = c
	}
	if code != 0 || found["daemon"].Level != doctor.OK || found["agent claude"].Level != doctor.Warn ||
		!strings.Contains(found["agent claude"].Message, "--yes") || !strings.Contains(found["environment"].Message, "AWS_PROFILE") {
		t.Errorf("%d %s", code, out)
	}
	if code, out, _ := doctorRun("--agent", "nobody"); code != 1 || !strings.Contains(out, "no such agent") {
		t.Errorf("%d %s", code, out)
	}
}
