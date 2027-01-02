package doctor

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tailscale"
)

var tmuxVersion = regexp.MustCompile(`^tmux (?:next-)?(\d+)\.(\d+)`)

// Host is what is looked at on this machine.
type Host struct {
	// OS is the system, as runtime.GOOS names it; "" is this one.
	OS  string
	Run service.Runner
	UID int
	// User is the name for the commands that are shown.
	User string
	// DataDir, ConfigFile, Socket (tmux's) and UnitFile are where the app keeps these.
	DataDir, ConfigFile, Socket, UnitFile string
	// Lookup resolves a name as the system does; nil is the system's own.
	Lookup func(ctx context.Context, host string) ([]string, error)
	// ProcDir is /proc.
	ProcDir string
	// Program is the one the hooks have to run, Version and Commit are this program's.
	Program, Version, Commit string
	HookFiles                []hooks.File
	SkillFiles               []agentskill.File
	// Found says whether an agent is on this machine, nil that all are, and Codex finds its program.
	Found func(store.Harness) bool
	Codex func() (hooks.Codex, error)
	// Tasks is nil in a program without the ticket engine. TasksOff says that the configuration
	// turns the board off.
	Tasks    TasksStatus
	TasksOff bool
	// Tailscale is the program that serves an address of the remote access, nil to leave it alone.
	// TailscaleWait bounds what is asked of it; 0 is the usual time.
	Tailscale     *tailscale.Program
	TailscaleWait time.Duration
	// Cloudflared and Tunnel are the program and the service of a tunnel, nil to leave it alone.
	Cloudflared *cloudflared.Program
	Tunnel      *cloudflared.Service
}

// Checks looks at the host. running is nil without a daemon.
func (h *Host) Checks(ctx context.Context, running *Running) []Check {
	out := []Check{h.tmux(ctx)}
	if h.mac() {
		out = append(out, h.launchd(ctx)...)
		out = append(out, h.config()...)
		out = append(out, h.agentService(ctx, running)...)
		out = append(out, h.tmuxGroup(ctx))
		out = append(out, h.browserName(ctx)...)
		out = append(out, h.hooks(ctx)...)
		out = append(out, h.skill()...)
		out = append(out, h.vsCode(ctx)...)
		out = append(out, h.tailscaleEntry(ctx)...)
		out = append(out, h.tunnel(ctx, running)...)
		return append(out, h.tasks()...)
	}
	out = append(out, h.systemd(ctx)...)
	out = append(out, h.config()...)
	out = append(out, h.service(ctx, running)...)
	out = append(out, h.tmuxServer(ctx))
	out = append(out, h.hooks(ctx)...)
	out = append(out, h.skill()...)
	out = append(out, h.vsCode(ctx)...)
	out = append(out, h.tailscaleEntry(ctx)...)
	out = append(out, h.tunnel(ctx, running)...)
	return append(out, h.tasks()...)
}

func (h *Host) ask(ctx context.Context, name string, args ...string) (string, error) {
	out, err := h.Run(ctx, name, args...)
	return strings.TrimSpace(out), err
}

func (h *Host) tmux(ctx context.Context) Check {
	out, err := h.ask(ctx, "tmux", "-V")
	if err != nil {
		return Check{"tmux", Fail, "tmux is missing", h.getTmux("install tmux 3.2 or later with your package manager", "brew install tmux")}
	}
	v := tmuxVersion.FindStringSubmatch(out)
	if v == nil {
		return Check{"tmux", Warn, "cannot read the version of " + out, "tmux 3.2 or later is needed"}
	}
	if major, _ := strconv.Atoi(v[1]); major < 3 || major == 3 && v[2] < "2" {
		return Check{"tmux", Fail, out + " is too old, 3.2 or later is needed",
			h.getTmux("upgrade tmux with your package manager", "brew upgrade tmux")}
	}
	return Check{Area: "tmux", Level: OK, Message: out}
}

// systemd is the version, whether the user's manager answers, and linger.
func (h *Host) systemd(ctx context.Context) []Check {
	version, _ := h.ask(ctx, "systemctl", "--version")
	version, _, _ = strings.Cut(version, "\n")
	check := Check{Area: "systemd", Level: OK, Message: version}
	if err := (service.Manager{Run: h.Run}).Reachable(ctx); err != nil {
		check = Check{"systemd", Warn, err.Error(), "log in as the user itself, not through su or sudo"}
	}
	linger := Check{Area: "linger", Level: OK, Message: "on: the daemon starts at boot"}
	if !(service.Manager{Run: h.Run}).Linger(ctx, h.UID) {
		linger = Check{"linger", Warn, "off: SessionBay and its sessions stop when you log out of this machine, and nothing starts at boot",
			"sudo loginctl enable-linger " + cmp.Or(h.User, `"$USER"`)}
	}
	return []Check{check, linger}
}

// config is nothing without a daemon that could have read an older file.
func (h *Host) config() []Check {
	file, err := os.Stat(h.ConfigFile)
	if err != nil {
		return nil
	}
	started, err := os.Stat(filepath.Join(h.DataDir, "daemon.json")) // written at the daemon's start
	if err != nil {
		return nil
	}
	if file.ModTime().After(started.ModTime()) {
		return []Check{{"config", Warn, "the file changed since the daemon started", h.restart()}}
	}
	return []Check{{Area: "config", Level: OK, Message: "unchanged since the daemon started"}}
}

func (h *Host) service(ctx context.Context, running *Running) []Check {
	restart := h.restart()
	out := h.otherBuild(running)
	if _, err := os.Stat(h.UnitFile); err != nil {
		return append(out, Check{"service", Warn, "the service is not installed: nothing starts at boot", "sessionbay install"})
	}
	if _, err := h.ask(ctx, "systemctl", "--user", "is-enabled", service.DaemonName); err != nil {
		out = append(out, Check{"service", Fail, "the unit is not enabled", "systemctl --user enable sessionbay"})
	}
	if !(service.Manager{Run: h.Run}).Active(ctx, service.DaemonName) {
		out = append(out, Check{"service", Fail, "the unit does not run", restart})
	}
	if len(out) == 0 {
		out = []Check{{Area: "service", Level: OK, Message: "enabled and active"}}
	}
	return out
}

// otherBuild says when the daemon that runs is not this program.
func (h *Host) otherBuild(running *Running) []Check {
	if running == nil || running.Version == h.Version && running.Commit == h.Commit {
		return nil
	}
	return []Check{{"service", Fail,
		"the daemon is version " + running.Version + " (" + running.Commit + "), this program " + h.Version + " (" + h.Commit + ")",
		h.restart()}}
}

// tmuxServer looks that the sessions' tmux server does not end with the service.
func (h *Host) tmuxServer(ctx context.Context) Check {
	none := Check{Area: "tmux server", Level: OK, Message: "none runs yet"}
	if _, err := os.Stat(h.Socket); err != nil {
		return none
	}
	out, err := h.ask(ctx, "tmux", "-S", h.Socket, "display-message", "-p", "#{pid}")
	pid, bad := strconv.Atoi(out)
	if err != nil || bad != nil {
		return none
	}
	cgroup, err := os.ReadFile(filepath.Join(h.ProcDir, strconv.Itoa(pid), "cgroup"))
	switch {
	case err != nil:
		return Check{Area: "tmux server", Level: Warn, Message: "its control group cannot be read: " + err.Error()}
	case strings.Contains(string(cgroup), service.DaemonName):
		return Check{"tmux server", Fail, "it runs inside the service, not in a scope of its own",
			"stop the sessions and end that tmux server, then systemctl --user restart sessionbay"}
	}
	return Check{Area: "tmux server", Level: OK, Message: "runs outside the service"}
}

// hooks says of each agent on this machine whether installing its hooks again for this program
// would change nothing, and of Codex also whether it approved them.
func (h *Host) hooks(ctx context.Context) []Check {
	const byHand = "start codex and type /hooks"
	setup := &hooks.Setup{Files: h.HookFiles, Program: h.Program, Found: h.Found, Codex: h.Codex}
	var out []Check
	for _, one := range setup.Status(ctx) {
		area := "hooks " + string(one.Harness)
		switch one.State {
		case hooks.StateBroken:
			out = append(out, Check{area, Warn, one.Why, "sessionbay hooks install"})
		case hooks.StateMissing:
			out = append(out, Check{area, Warn, `not installed for this program, so "needs you" does not work`, "sessionbay hooks install"})
		case hooks.StateUnapproved:
			out = append(out, Check{area, Warn, `installed, but not approved in Codex, so "needs you" does not work`, "sessionbay hooks approve"})
		case hooks.StateOff:
			out = append(out, Check{area, Warn, `installed, but turned off in Codex, so "needs you" does not work`, byHand})
		case hooks.StateUnknown:
			out = append(out, Check{area, Warn, "installed, but whether Codex approved them is not known: " + one.Why, byHand})
		default:
			message := "installed"
			if one.Harness == store.HarnessCodex {
				message = "installed and approved"
			}
			out = append(out, Check{Area: area, Level: OK, Message: message})
		}
	}
	return out
}

// skill is nothing while the optional skill is not installed, or is as this version has it.
func (h *Host) skill() []Check {
	var out []Check
	for _, f := range h.SkillFiles {
		if agentskill.Of(f).State == agentskill.StateOld {
			out = append(out, Check{"skill " + string(f.Harness), Warn, "the skill is from another version of SessionBay", "sessionbay skill install " + string(f.Harness)})
		}
	}
	return out
}

// vsCode is nothing while VS Code is not installed.
func (h *Host) vsCode(ctx context.Context) []Check {
	state, err := editor.Read(h.DataDir)
	switch {
	case err != nil:
		return []Check{{"vs code", Fail, err.Error(), "sessionbay editor install"}}
	case !state.Installed:
		return nil
	}
	restart, active := "systemctl --user restart sessionbay-editor", func() bool { return service.Manager{Run: h.Run}.Active(ctx, editor.UnitName) }
	if h.mac() {
		restart, active = editor.LaunchdRestart, func() bool { return service.Launchd{Run: h.Run, UID: h.UID, Label: editor.Label}.PID(ctx) != 0 }
	}
	var out []Check
	if state.Version != editor.Pinned.Version {
		out = append(out, Check{"vs code", Warn,
			"version " + state.Version + " is installed, this program pins " + editor.Pinned.Version, "sessionbay editor install"})
	}
	switch {
	case !active():
		out = append(out, Check{"vs code", Fail, "its service does not run", restart})
	case !state.Running():
		out = append(out, Check{"vs code", Fail, "its socket does not answer", restart})
	case len(out) == 0:
		out = append(out, Check{Area: "vs code", Level: OK, Message: "runs, version " + state.Version})
	}
	return out
}
