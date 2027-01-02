package editor

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/engeloded/sessionbay/internal/service"
)

// On a Mac the editor is a job of launchd in the user's desktop session, as the daemon is.
const (
	// Label is that job.
	Label = service.Label + ".editor"
	// LaunchdRestart is the command that restarts it, for hints.
	LaunchdRestart = service.LaunchdRestart + ".editor"

	plistBy     = "sessionbay editor install"
	logName     = "editor.log"
	stopTimeout = 20 * time.Second
	listenGrace = 5 * time.Second
	listenPoll  = 200 * time.Millisecond
	// The path of a Unix socket has 103 bytes on macOS. VS Code puts one named "code-" and a UUID
	// into the folder for temporary files.
	maxMacSocket = 103
	innerSocket  = len("/code-") + 36
)

// macScript makes the private folder anew: nobody else removes the sockets of an editor that was killed, and
// VS Code does not start over them. macScriptBefore is what earlier versions had, in a login shell.
const (
	macScript       = `rm -rf -- "$1"; mkdir -p -m 700 -- "$1" || exit 1; exec "$0" ` + ExecCommand + ` "$@"`
	macScriptBefore = `unset ${!SESSIONBAY_@}; export TMPDIR="$1"; rm -rf -- "$1"; mkdir -p -m 700 -- "$1" || exit 1; shift; exec "$0" "$@"`
)

// MacSocketDir is the private folder of the editor's sockets on a Mac, which has no runtime folder and
// cleans the temporary ones away. Its name is short, for the paths in it.
func MacSocketDir(dataDir string) string { return filepath.Join(dataDir, "run", "vs") }

func (e *Editor) socketDir() string {
	if e.mac() {
		return MacSocketDir(e.DataDir)
	}
	return filepath.Join(e.RuntimeDir, runtimeDir)
}

func (e *Editor) log() string { return filepath.Join(Dir(e.DataDir), logName) }

func (e *Editor) launchd() service.Launchd {
	return service.Launchd{Run: e.Run, UID: e.UID, Label: Label}
}

// wantedPlist is the property list that is there, unless more than the environment changed: that is of
// the terminal it was written from, and a restart for it would end what runs in the editor.
func (e *Editor) wantedPlist() ([]byte, error) {
	old, exists, err := e.readUnit()
	if err != nil {
		return nil, err
	}
	if exists {
		env := service.PlistEnvironment(old)
		same, err := e.plist(env)
		if err == nil && bytes.Equal(same, old) {
			return old, nil
		}
		if before, err := e.plistBefore(env); err == nil && bytes.Equal(before, old) {
			return keep(old, before, same), nil
		}
	}
	return e.plist(e.Env)
}

func (e *Editor) plist(env map[string]string) ([]byte, error) {
	program, err := e.program()
	if err != nil {
		return nil, err
	}
	return e.plistOf(env, "/bin/sh", "-c", macScript, program, e.socketDir(), e.code())
}

func (e *Editor) plistBefore(env map[string]string) ([]byte, error) {
	shell := env["SHELL"]
	if base := filepath.Base(shell); !filepath.IsAbs(shell) || base != "zsh" && base != "bash" {
		shell = "/bin/zsh"
	}
	return e.plistOf(env, shell, "-lc", `exec /bin/bash -c "$0" "$@"`, macScriptBefore, e.code(), e.socketDir())
}

// code is the program of VS Code.
func (e *Editor) code() string { return filepath.Join(e.cliDir(), e.Pin.Version, programName) }

func (e *Editor) plistOf(env map[string]string, start ...string) ([]byte, error) {
	dir := Dir(e.DataDir)
	return service.Job{
		Label: Label, By: plistBy, Log: e.log(), Env: env, ExitTimeout: stopTimeout,
		Args: append(start,
			"serve-web", "--socket-path", filepath.Join(e.socketDir(), socketName), "--without-connection-token",
			"--accept-server-license-terms", "--server-base-path", BasePath, "--default-folder", e.Home,
			"--commit-id", e.Pin.Commit, "--cli-data-dir", filepath.Join(dir, "server"), "--server-data-dir", e.serverData(),
			"--disable-telemetry"),
	}.Plist()
}

// ready finds what would keep the service from running, before anything is downloaded.
func (e *Editor) ready(ctx context.Context) error {
	if !e.mac() {
		if !filepath.IsAbs(e.RuntimeDir) {
			return errors.New("XDG_RUNTIME_DIR is not set: log in as the user itself")
		}
		return e.manager().Reachable(ctx)
	}
	if n := len(e.socketDir()) + innerSocket; n > maxMacSocket {
		return fmt.Errorf("the path of the data folder %s is %d bytes too long for the sockets of VS Code on macOS", e.DataDir, n-maxMacSocket)
	}
	if err := e.launchd().Reachable(ctx); err != nil {
		return fmt.Errorf("%w: log in at the Mac's desktop", err)
	}
	return nil
}

// startService starts what the unit says, from now on by itself. One that runs is started anew only
// when its unit changed, or when it does not listen.
func (e *Editor) startService(ctx context.Context, changed bool) error {
	if e.mac() {
		if !changed && e.active(ctx) && e.listens(ctx) {
			return nil
		}
		return e.launchd().Load(ctx, e.unitPath())
	}
	systemd := e.manager()
	if err := systemd.DaemonReload(ctx); err != nil {
		return err
	}
	if err := systemd.Enable(ctx, UnitName); err != nil {
		return err
	}
	if !changed && systemd.Active(ctx, UnitName) && e.listens(ctx) {
		return nil
	}
	return systemd.Restart(ctx, UnitName)
}

// Restart a replacement without making a disabled job start on the next login.
func (e *Editor) restartReplacement(ctx context.Context) error {
	if e.mac() {
		return e.launchd().Reload(ctx, e.unitPath())
	}
	if err := e.manager().DaemonReload(ctx); err != nil {
		return err
	}
	return e.manager().Restart(ctx, UnitName)
}

// listens waits a little for the socket, as the editor may have just started.
func (e *Editor) listens(ctx context.Context) bool {
	state := State{Installed: true, Socket: filepath.Join(e.socketDir(), socketName)}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(e.Grace, listenGrace))
	defer cancel()
	for !state.Running() {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(cmp.Or(e.Poll, listenPoll)):
		}
	}
	return true
}

func (e *Editor) stopService(ctx context.Context) error {
	if e.mac() {
		return e.launchd().Unload(ctx)
	}
	return e.manager().DisableNow(ctx, UnitName)
}

func (e *Editor) active(ctx context.Context) bool {
	if e.mac() {
		return e.launchd().PID(ctx) != 0
	}
	return e.manager().Active(ctx, UnitName)
}

// journal are the last lines that the editor wrote.
func (e *Editor) journal(ctx context.Context) string {
	if e.mac() {
		return service.Tail(e.log(), journalLines)
	}
	return e.manager().Journal(ctx, UnitName, journalLines)
}

// Look is the command that shows why the service does not run.
func (e *Editor) Look() string {
	if e.mac() {
		return "tail -n 50 '" + e.log() + "'"
	}
	return "systemctl --user status " + UnitName
}
