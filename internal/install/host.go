package install

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/tailscale"
)

// API calls a running daemon.
type API interface {
	Do(ctx context.Context, method, path string, in any) (json.RawMessage, error)
}

// Editor installs and removes VS Code. A nil one means that the program has none.
type Editor interface {
	Installed() bool
	// License shows the license and returns the user's answer, or an error when nobody can be
	// asked. It writes nothing.
	License(accept bool) (bool, error)
	Install(ctx context.Context, acceptLicense bool) error
	BeginUninstall(ctx context.Context) (remove func(context.Context, bool) error, release func(), err error)
}

// Tasks removes the ticket engine. A nil one means that the program has none.
type Tasks interface {
	Uninstall(ctx context.Context) error
}

// Host is the user and the machine that are installed on.
type Host struct {
	// OS is the system, as runtime.GOOS names it; "" is this one.
	OS         string
	Home, User string
	UID        int
	// Env holds those of Variables that are set.
	Env map[string]string
	// LoginEnv is what the user's login shell says of the agents' folders, as the sessions get it. A nil
	// one is not asked.
	LoginEnv func() (map[string]string, error)
	Run      service.Runner
	LookPath func(string) (string, error)
	// FindAgent looks for a program as the sessions of a daemon with this PATH would. Only
	// macOS needs it.
	FindAgent func(name, path string) error
	// OSRelease is the content of /etc/os-release, for the hint of how to install a program.
	OSRelease string
	// Interactive runs a command at the user's terminal, which it may ask at.
	Interactive func(ctx context.Context, name string, args ...string) error
	// InEditor says that this process runs in the app's VS Code.
	InEditor bool
	// LegacyEnv are the names, never the values, of the variables of the earlier name that are set.
	LegacyEnv []string
	// OpenEarlier finds the daemon of an install under the earlier name.
	OpenEarlier func(dataDir string) (API, error)
	In          io.Reader
	Out         io.Writer
	// Terminal says that somebody can be asked.
	Terminal bool
	// Open finds the daemon of the data folder.
	Open   func(dataDir string) (API, error)
	Editor Editor
	// Browser provisions the optional native Chromium runtime.
	Browser func(context.Context, string) error
	Tasks   Tasks
	// Tailscale takes away what it serves for SessionBay. With nil the user is told the command.
	Tailscale *tailscale.Program
	// Cloudflared deletes a tunnel that SessionBay made, and Tunnel is the service that runs the one whose
	// files are in a folder. With nil the user is told what to do.
	Cloudflared *cloudflared.Program
	Tunnel      func(folder string) *cloudflared.Service

	lines *bufio.Reader
}

func (h *Host) say(format string, args ...any) { fmt.Fprintf(h.Out, format+"\n", args...) }

func (h *Host) mac() bool { return cmp.Or(h.OS, runtime.GOOS) == "darwin" }

func (h *Host) resolve(env map[string]string) (paths, error) {
	return resolve(cmp.Or(h.OS, runtime.GOOS), h.Home, env)
}

func (h *Host) launchd() service.Launchd { return service.Launchd{Run: h.Run, UID: h.UID} }

// serviceRuns says that the daemon runs as the service.
func (h *Host) serviceRuns(ctx context.Context, p paths) bool {
	if h.mac() {
		return h.launchd().PID(ctx) != 0
	}
	return h.manager().Active(ctx, unitName(p))
}

func (h *Host) manager() service.Manager { return service.Manager{Run: h.Run} }

// RestartDaemon has the service manager start the daemon anew, also one that is down.
func (h *Host) RestartDaemon(ctx context.Context) error {
	p, err := h.resolve(h.Env)
	if err != nil {
		return err
	}
	if h.mac() {
		return h.launchd().Load(ctx, p.unit)
	}
	return h.manager().Restart(ctx, unitName(p))
}

// ownLine is one of the daemon in the journal, after the time and the machine. The unit starts it through
// bash, whose name it keeps there. The lines of systemd itself say less.
var ownLine = regexp.MustCompile(`^\S+ \S+ \S+ \S+ (?:bash|` + appName + `)\[[0-9]+\]: (.*\S)`)

// DaemonFailed is why the service ended instead of starting, "" while that is not certain. launchd does not
// tell an earlier failure from one of now, so on a Mac it never is.
func (h *Host) DaemonFailed(ctx context.Context) string {
	p, err := h.resolve(h.Env)
	if err != nil || h.mac() || !h.manager().Failed(ctx, unitName(p)) {
		return ""
	}
	why := "it ended right after its start"
	for line := range strings.Lines(h.manager().Journal(ctx, unitName(p), journalLines)) {
		if found := ownLine.FindStringSubmatch(line); found != nil {
			why = found[1]
		}
	}
	return why
}

// StartCommand is what starts the service of this user, "" when there is none.
func StartCommand(goos, home string) string {
	if _, err := os.Stat(appdir.UnitFileOn(goos, home)); err != nil {
		return ""
	}
	if goos == "darwin" {
		return service.LaunchdRestart
	}
	return service.SystemdStart
}

// Line reads one answer, in lower case. The editor asks through it too, since both read the
// same input.
func (h *Host) Line() (string, error) { return h.line() }

func (h *Host) line() (string, error) {
	if h.lines == nil {
		h.lines = bufio.NewReader(h.In)
	}
	line, err := h.lines.ReadString('\n')
	if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
		return "", fmt.Errorf("no answer: %w", err)
	}
	return strings.ToLower(strings.TrimSpace(line)), nil
}

// ask asks a yes or no question until it gets an answer.
func (h *Host) ask(question string, fallback bool) (bool, error) {
	choice := "[y/N]"
	if fallback {
		choice = "[Y/n]"
	}
	for {
		fmt.Fprintf(h.Out, "%s %s ", question, choice)
		line, err := h.line()
		switch {
		case err != nil:
			return false, err
		case line == "":
			return fallback, nil
		case line == "y" || line == "yes":
			return true, nil
		case line == "n" || line == "no":
			return false, nil
		}
	}
}

// daemon is the running daemon of the data folder, if one runs.
func daemon(p paths) (appdir.Info, bool) {
	info, err := appdir.ReadInfo(p.data)
	if err != nil {
		return info, false
	}
	alive, err := info.Alive()
	return info, err == nil && alive
}

// step lets a test cut an install or uninstall off.
func step(after func(string) error, name string) error {
	if after == nil {
		return nil
	}
	return after(name)
}

// OutsideEditor is an error in a terminal of the app's VS Code: what stops or restarts that would end
// itself halfway.
func (h *Host) OutsideEditor() error {
	if h.InEditor {
		return errors.New("this runs inside SessionBay's VS Code, which it could end halfway: run it in another terminal")
	}
	return nil
}
