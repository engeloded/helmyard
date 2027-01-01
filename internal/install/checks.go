package install

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"syscall"

	"github.com/engeloded/sessionbay/internal/config"
)

// installCommands are how a distribution of this ID or ID_LIKE installs a package.
var installCommands = map[string]string{
	"debian": "sudo apt install", "ubuntu": "sudo apt install", "fedora": "sudo dnf install",
	"rhel": "sudo dnf install", "arch": "sudo pacman -S", "suse": "sudo zypper install",
	"opensuse": "sudo zypper install", "alpine": "sudo apk add",
}

func (h *Host) hint(program string) string {
	if h.mac() {
		return "brew install " + program + " (Homebrew, https://brew.sh)"
	}
	for _, key := range []string{"ID=", "ID_LIKE="} {
		for line := range strings.Lines(h.OSRelease) {
			value, ok := strings.CutPrefix(strings.TrimSpace(line), key)
			if !ok {
				continue
			}
			for _, id := range strings.Fields(strings.Trim(value, `"'`)) {
				if command := installCommands[id]; command != "" {
					return command + " " + program
				}
			}
		}
	}
	return "install " + program + " with your system's package manager"
}

// check finds what would keep the app from running. It changes nothing; tmux is seen to by needTmux.
func (h *Host) check(ctx context.Context, p paths, withService bool) error {
	if h.UID == 0 {
		return errors.New("do not run this as root: it installs for the user who runs it")
	}
	if _, err := h.LookPath("bash"); err != nil {
		return fmt.Errorf("bash is missing: %s", h.hint("bash"))
	}
	if withService && h.mac() {
		if err := h.launchd().Reachable(ctx); err != nil {
			return fmt.Errorf("%w. Run this in Terminal while logged in at the Mac's desktop. "+
				"Without that only --no-service works, and then nothing starts by itself", err)
		}
	} else if withService {
		if err := h.manager().Reachable(ctx); err != nil {
			return fmt.Errorf("%w. A shell of su or sudo has none: log in as the user itself. "+
				"Without systemd only --no-service works, and then nothing starts at boot", err)
		}
	}
	if withService {
		if info, alive := daemon(p); alive && !h.serviceRuns(ctx, p) {
			return fmt.Errorf("a daemon that was not started by the service runs (pid %d): stop it first", info.PID)
		}
	}
	h.lookForAgents(ctx, p)
	return portFree(p)
}

// lookForAgents warns of the agents that sessions would not find. One of the two that nobody
// configured is enough.
func (h *Host) lookForAgents(ctx context.Context, p paths) {
	missing := func(name string) bool { return !h.hasAgent(ctx, name, p) }
	var configured []string
	if c, err := config.Load(p.config, h.Home); err == nil { // a file that is refused is the daemon's to complain about
		for _, a := range c.Agents {
			if program := append(slices.Clone(a.Command), string(a.Harness))[0]; c.Names(a.Name) && !slices.Contains(configured, program) {
				configured = append(configured, program)
			}
		}
	}
	for _, name := range configured {
		if missing(name) {
			h.say("warning: %s is not in the PATH of the login shell", name)
		}
	}
	if len(configured) == 0 && missing("claude") && missing("codex") {
		h.say("warning: neither claude nor codex is in the PATH of the login shell: install one of them and log in to it")
	}
}

// hasAgent looks where the sessions will: in the PATH of the login shell. On a Mac that is the
// user's own one, started with the PATH that the service gets.
func (h *Host) hasAgent(ctx context.Context, name string, p paths) bool {
	if h.mac() {
		return h.FindAgent(name, agentEnv(h, p)["PATH"]) == nil
	}
	_, err := h.Run(ctx, "bash", "-lc", "command -v '"+strings.ReplaceAll(name, "'", `'\''`)+"'")
	return err == nil
}

// portFree refuses an address that another program has on it or on either loopback.
func portFree(p paths) error {
	host, port, err := net.SplitHostPort(p.addr)
	if err != nil {
		return fmt.Errorf("the address %q: %w", p.addr, err)
	}
	if info, alive := daemon(p); port == "0" || alive && strings.HasSuffix(info.Address, ":"+port) {
		return nil
	}
	for _, host := range []string{"127.0.0.1", "::1", host} {
		address := net.JoinHostPort(host, port)
		l, err := net.Listen("tcp", address)
		switch {
		case err == nil:
			if err := l.Close(); err != nil {
				return err
			}
		case errors.Is(err, syscall.EADDRNOTAVAIL), errors.Is(err, syscall.EAFNOSUPPORT):
		default:
			return fmt.Errorf("%s is taken: end the program there, or set SESSIONBAY_ADDR to another port: %w", address, err)
		}
	}
	return nil
}
