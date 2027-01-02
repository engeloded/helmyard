package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fake records the commands and answers them by their first words.
type fake struct {
	calls   []string
	answers map[string]string
	fails   map[string]bool
}

func (f *fake) run(_ context.Context, name string, args ...string) (string, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, call)
	if f.fails[call] {
		return f.answers[call], errors.New("exit status 1")
	}
	return f.answers[call], nil
}

func TestDaemonUnit(t *testing.T) {
	unit, err := DaemonUnit(map[string]string{"SESSIONBAY_ADDR": "127.0.0.1:7000", "XDG_DATA_HOME": `/a b/100%/"q"\`})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"[Unit]", "Description=SessionBay", "Type=exec", `ExecStart=/bin/sh -c 'export SESSIONBAY_ASK_LOGIN=1; exec "$$0" serve' "%h/.local/bin/sessionbay"`,
		"Restart=on-failure", "RestartSec=5", fmt.Sprintf("RestartPreventExitStatus=%d %d", ExitRefused, ExitInUse), "KillMode=process", "TimeoutStopSec=90",
		"OOMPolicy=continue", "WantedBy=default.target", `Environment="SESSIONBAY_ADDR=127.0.0.1:7000"`,
		`Environment="XDG_DATA_HOME=/a b/100%%/\"q\"\\"`,
	} {
		if !slices.Contains(strings.Split(string(unit), "\n"), line) {
			t.Errorf("no line %q in\n%s", line, unit)
		}
	}
	// These would delete the tmux socket or reach the agents.
	for _, word := range []string{"RuntimeDirectory", "PrivateTmp", "ProtectHome", "NoNewPrivileges"} {
		if strings.Contains(string(unit), word) {
			t.Errorf("the unit has %s", word)
		}
	}
	got := Environment(unit)
	if got["XDG_DATA_HOME"] != `/a b/100%/"q"\` || got["SESSIONBAY_ADDR"] != "127.0.0.1:7000" || len(got) != 2 {
		t.Errorf("read back: %q", got)
	}
	if _, err := DaemonUnit(map[string]string{"SESSIONBAY_CONFIG": "/a\nExecStart=/bin/false"}); err == nil {
		t.Error("a line break was taken")
	}
}

// A Go program that panics ends with 2, and one that fails otherwise with 1: those are started again.
func TestACrashIsNoRefusal(t *testing.T) {
	for _, status := range []int{ExitRefused, ExitInUse} {
		if status <= 2 || status >= 126 { // from there on they are the shell's
			t.Errorf("%d also has another meaning", status)
		}
	}
}

func TestSystemdReadsTheUnit(t *testing.T) {
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("no systemd-analyze")
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".local/bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".local/bin/sessionbay"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	unit, err := DaemonUnit(map[string]string{"SESSIONBAY_DATA_DIR": "/a b"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, DaemonName)
	if err := os.WriteFile(path, unit, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(analyze, "--user", "verify", path)
	cmd.Env = []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + t.TempDir(), "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), DaemonName) {
		t.Errorf("%v: %s", err, out)
	}
}

func TestReachable(t *testing.T) {
	for answer, want := range map[string]bool{
		"running\n": true, "degraded\n": true, "starting\n": true, "offline\n": false,
		"Failed to connect to bus: No medium found\n": false, "": false,
	} {
		f := &fake{answers: map[string]string{"systemctl --user is-system-running": answer},
			fails: map[string]bool{"systemctl --user is-system-running": answer != "running\n"}}
		if err := (Manager{Run: f.run}).Reachable(context.Background()); (err == nil) != want {
			t.Errorf("%q: %v", answer, err)
		}
	}
}

func TestCommandsAndLinger(t *testing.T) {
	ctx := context.Background()
	f := &fake{answers: map[string]string{"loginctl show-user 1000 --property=Linger --value": "yes\n"}}
	m := Manager{Run: f.run}
	if !m.Linger(ctx, 1000) || m.Linger(ctx, 1001) {
		t.Error("linger is read wrongly")
	}
	for _, err := range []error{
		m.DaemonReload(ctx), m.Enable(ctx, "u"), m.Restart(ctx, "u"), m.DisableNow(ctx, "u"),
		m.SetLinger(ctx, true), m.SetLinger(ctx, false),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	m.Active(ctx, "u")
	m.Journal(ctx, "u", 20)
	want := []string{
		"loginctl show-user 1000 --property=Linger --value", "loginctl show-user 1001 --property=Linger --value",
		"systemctl --user daemon-reload", "systemctl --user enable u", "systemctl --user restart u",
		"systemctl --user disable --now u", "loginctl enable-linger", "loginctl disable-linger",
		"systemctl --user is-active u", "journalctl --user --unit u --lines 20 --no-pager",
	}
	if !slices.Equal(f.calls, want) {
		t.Errorf("%q", f.calls)
	}
	failing := &fake{fails: map[string]bool{"systemctl --user enable u": true}, answers: map[string]string{"systemctl --user enable u": "why\n"}}
	if err := (Manager{Run: failing.run}).Enable(ctx, "u"); err == nil || !strings.Contains(err.Error(), "why") {
		t.Errorf("%v", err)
	}
}

func TestRunWithoutSomeVariables(t *testing.T) {
	t.Setenv("HY_RUN_TOKEN", "made up")
	t.Setenv("HY_RUN_OTHER", "kept")
	const ask = `echo "${HY_RUN_TOKEN-unset} ${HY_RUN_OTHER-unset}"`
	if out, err := RunWithout([]string{"HY_RUN_TOKEN"})(t.Context(), "sh", "-c", ask); err != nil || out != "unset kept\n" {
		t.Errorf("%q %v", out, err)
	}
}
