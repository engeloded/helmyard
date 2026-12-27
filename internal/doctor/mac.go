package doctor

import (
	"cmp"
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/engeloded/helmyard/internal/appdir"
	"github.com/engeloded/helmyard/internal/service"
)

const lookupTimeout = 5 * time.Second

func (h *Host) mac() bool { return cmp.Or(h.OS, runtime.GOOS) == "darwin" }

// restart is the command that restarts the daemon. h can be nil.
func (h *Host) restart() string {
	if h != nil && h.mac() || h == nil && runtime.GOOS == "darwin" {
		return service.LaunchdRestart
	}
	return "systemctl --user restart helmyard"
}

// start is the command that starts it. h can be nil.
func (h *Host) start() string {
	if h != nil && h.mac() || h == nil && runtime.GOOS == "darwin" {
		return service.LaunchdRestart
	}
	return "systemctl --user start helmyard"
}

func (h *Host) getTmux(linux, mac string) string {
	if h.mac() {
		return mac
	}
	return linux
}

func (h *Host) job() service.Launchd { return service.Launchd{Run: h.Run, UID: h.UID} }

// launchd is whether the user's desktop session takes jobs.
func (h *Host) launchd(ctx context.Context) []Check {
	if err := h.job().Reachable(ctx); err != nil {
		return []Check{{"launchd", Warn, err.Error(), "log in at the Mac's desktop and run this in Terminal"}}
	}
	return []Check{{Area: "launchd", Level: OK, Message: "answers; the daemon starts when you log in"}}
}

func (h *Host) agentService(ctx context.Context, running *Running) []Check {
	out := h.otherBuild(running)
	if _, err := os.Stat(h.UnitFile); err != nil {
		return append(out, Check{"service", Warn, "the service is not installed: nothing starts at login", "helmyard install"})
	}
	job := h.job()
	switch {
	case !job.Loaded(ctx):
		out = append(out, Check{"service", Fail, "launchd has not loaded it",
			"launchctl bootstrap gui/$(id -u) " + h.UnitFile})
	case job.PID(ctx) == 0:
		out = append(out, Check{"service", Fail, "it does not run",
			service.LaunchdRestart + ", and see " + filepath.Join(h.DataDir, appdir.LogFile)})
	}
	if len(out) == 0 {
		out = []Check{{Area: "service", Level: OK, Message: "loaded and running"}}
	}
	return out
}

// browserName looks that the system finds the name under which browsers log in. Chrome and
// Firefox know by themselves that it is this machine; Safari before macOS 26 asks the system.
// The name is a secret, so no check says it.
func (h *Host) browserName(ctx context.Context) []Check {
	name, err := appdir.ReadBrowserHost(h.DataDir)
	if err != nil {
		return nil // no daemon has run yet
	}
	lookup := h.Lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupHost
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	found, err := lookup(ctx, name)
	local := func(addr string) bool { ip := net.ParseIP(addr); return ip != nil && ip.IsLoopback() }
	if err != nil || len(found) == 0 || slices.ContainsFunc(found, func(addr string) bool { return !local(addr) }) {
		return []Check{{"browser", Warn, "the system does not find the private name of the login link, so Safari before macOS 26 may not open it",
			"use Chrome or Firefox, or add the line that helmyard login prints to /etc/hosts"}}
	}
	return []Check{{Area: "browser", Level: OK, Message: "the system finds the private name of the login link"}}
}

// tmuxGroup looks that the sessions' tmux server does not end with the service: launchd kills
// a job's process group.
func (h *Host) tmuxGroup(ctx context.Context) Check {
	none := Check{Area: "tmux server", Level: OK, Message: "none runs yet"}
	if _, err := os.Stat(h.Socket); err != nil {
		return none
	}
	out, err := h.ask(ctx, "tmux", "-S", h.Socket, "display-message", "-p", "#{pid}")
	server, bad := strconv.Atoi(out)
	if err != nil || bad != nil {
		return none
	}
	group := func(pid int) string {
		out, _ := h.ask(ctx, "ps", "-o", "pgid=", "-p", strconv.Itoa(pid))
		return out
	}
	own, daemon := group(server), h.job().PID(ctx)
	switch {
	case own == "":
		return Check{Area: "tmux server", Level: Warn, Message: "its process group cannot be read"}
	case daemon != 0 && own == group(daemon):
		return Check{"tmux server", Fail, "it is in the process group of the service, so it can end with it",
			"stop the sessions and end that tmux server, then " + service.LaunchdRestart}
	}
	return Check{Area: "tmux server", Level: OK, Message: "runs in a process group of its own"}
}
