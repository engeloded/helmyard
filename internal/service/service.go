// Package service writes what starts the daemon (systemd user units, on macOS a launchd
// agent) and asks systemd, logind or launchd for what they
// need. How commands are run is the caller's.
package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// DaemonName is the daemon's unit.
const DaemonName = "sessionbay.service"

// AskLoginEnv has "sessionbay serve" ask the login shell before all else. It is no flag, since a service
// file can outlive its version: an older program that is put back does not know it, and runs nevertheless.
const AskLoginEnv = "SESSIONBAY_ASK_LOGIN"

// With these statuses "sessionbay serve" says that starting it again does not help, and the unit names
// them for that. Neither may be 2, with which Go ends a program that panics.
const (
	// ExitRefused is for a configuration or an address that is refused.
	ExitRefused = 78
	// ExitInUse is for a data folder that another daemon has.
	ExitInUse = 69
)

// Runner runs a command and returns all that it printed.
type Runner func(ctx context.Context, name string, args ...string) (string, error)

// Run is the Runner of the host.
func Run(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// RunWithout is Run for the daemon: the program and what it starts get none of the variables with these names,
// such as the tokens that the configuration names.
func RunWithout(names []string) Runner {
	return func(ctx context.Context, name string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
			key, _, _ := strings.Cut(kv, "=")
			return slices.Contains(names, key)
		})
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
}

const daemonUnit = `# Written by sessionbay install, which replaces it. Changes belong in
# systemctl --user edit sessionbay
[Unit]
Description=SessionBay

[Service]
Type=exec
# The daemon asks the user's login shell for what a terminal has, which the agents get too.
ExecStart=/bin/sh -c 'export ` + AskLoginEnv + `=1; exec "$$0" serve' "%%h/.local/bin/sessionbay"
Restart=on-failure
RestartSec=5
RestartPreventExitStatus=78 69
KillMode=process
TimeoutStopSec=90
OOMPolicy=continue
%s
[Install]
WantedBy=default.target
`

const environment = `Environment="`

var (
	escape   = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`)
	unescape = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `%%`, `%`)
)

// DaemonUnit is the daemon's unit with the variables that it needs.
func DaemonUnit(env map[string]string) ([]byte, error) {
	var lines strings.Builder
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if strings.ContainsAny(env[name], "\r\n\x00") {
			return nil, fmt.Errorf("service: $%s holds a line break", name)
		}
		lines.WriteString(environment + name + "=" + escape.Replace(env[name]) + "\"\n")
	}
	return fmt.Appendf(nil, daemonUnit, lines.String()), nil
}

// Environment are the variables that a unit of DaemonUnit or a LaunchAgent sets.
func Environment(unit []byte) map[string]string {
	if bytes.HasPrefix(unit, []byte("<?xml")) {
		return PlistEnvironment(unit)
	}
	env := map[string]string{}
	for line := range strings.Lines(string(unit)) {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), environment)
		if rest, closed := strings.CutSuffix(rest, `"`); ok && closed {
			if name, value, found := strings.Cut(rest, "="); found {
				env[name] = unescape.Replace(value)
			}
		}
	}
	return env
}

// Manager is the user's systemd and logind.
type Manager struct{ Run Runner }

func (m Manager) do(ctx context.Context, name string, args ...string) error {
	out, err := m.Run(ctx, name, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out))
	}
	return nil
}

func (m Manager) systemctl(ctx context.Context, args ...string) error {
	return m.do(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

// Reachable is nil when the user's systemd answers. It does also when some unit has failed,
// for which the command itself fails.
func (m Manager) Reachable(ctx context.Context) error {
	out, _ := m.Run(ctx, "systemctl", "--user", "is-system-running")
	switch strings.TrimSpace(out) {
	case "running", "degraded", "starting", "initializing", "maintenance":
		return nil
	}
	return errors.New("the user's systemd does not answer: " + strings.TrimSpace(out))
}

// DaemonReload makes systemd read the unit files again.
func (m Manager) DaemonReload(ctx context.Context) error { return m.systemctl(ctx, "daemon-reload") }

// Enable starts the unit with the user's systemd from now on.
func (m Manager) Enable(ctx context.Context, unit string) error {
	return m.systemctl(ctx, "enable", unit)
}

// Restart starts the unit, also when it runs.
func (m Manager) Restart(ctx context.Context, unit string) error {
	return m.systemctl(ctx, "restart", unit)
}

// Stop stops the unit, which starts again at the next login or boot.
func (m Manager) Stop(ctx context.Context, unit string) error {
	return m.systemctl(ctx, "stop", unit)
}

// DisableNow stops the unit and no longer starts it.
func (m Manager) DisableNow(ctx context.Context, unit string) error {
	return m.systemctl(ctx, "disable", "--now", unit)
}

// Active reports whether the unit runs.
func (m Manager) Active(ctx context.Context, unit string) bool {
	_, err := m.Run(ctx, "systemctl", "--user", "is-active", unit)
	return err == nil
}

// Failed reports whether the unit ended with an error, also when systemd is about to try again.
func (m Manager) Failed(ctx context.Context, unit string) bool {
	out, err := m.Run(ctx, "systemctl", "--user", "show", unit, "--property=ActiveState,SubState")
	return err == nil && (strings.Contains(out, "ActiveState=failed") || strings.Contains(out, "SubState=auto-restart"))
}

// Journal are the unit's last lines.
func (m Manager) Journal(ctx context.Context, unit string, lines int) string {
	out, err := m.Run(ctx, "journalctl", "--user", "--unit", unit, "--lines", strconv.Itoa(lines), "--no-pager")
	if err != nil {
		out += "journalctl: " + err.Error() + "\n"
	}
	return out
}

// Linger reports whether the user's services run without a login. logind knows no user who
// has neither a session nor linger, so a failure means no.
func (m Manager) Linger(ctx context.Context, uid int) bool {
	out, err := m.Run(ctx, "loginctl", "show-user", strconv.Itoa(uid), "--property=Linger", "--value")
	return err == nil && strings.TrimSpace(out) == "yes"
}

// SetLinger turns linger of the calling user on or off, which normally needs no root.
func (m Manager) SetLinger(ctx context.Context, on bool) error {
	verb := "disable-linger"
	if on {
		verb = "enable-linger"
	}
	return m.do(ctx, "loginctl", verb)
}
