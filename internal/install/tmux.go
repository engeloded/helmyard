package install

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var tmuxVersion = regexp.MustCompile(`^tmux (?:next-)?(\d+)\.(\d+)`)

// errTmux is a tmux that is missing or too old, which the package manager can mend.
var errTmux = errors.New("tmux 3.2 or later is needed")

func (h *Host) findTmux(ctx context.Context) error {
	if _, err := h.LookPath("tmux"); err != nil {
		return fmt.Errorf("%w: tmux is missing", errTmux)
	}
	out, err := h.Run(ctx, "tmux", "-V")
	if err != nil {
		return fmt.Errorf("tmux -V: %w", err)
	}
	out = strings.TrimSpace(out)
	if v := tmuxVersion.FindStringSubmatch(out); v == nil {
		h.say("warning: cannot read the version of %q: tmux 3.2 or later is needed", out)
	} else if major, _ := strconv.Atoi(v[1]); major < 3 || major == 3 && v[2] < "2" {
		return fmt.Errorf("%w: %s is too old", errTmux, out)
	}
	return nil
}

// tmuxCommand is how brew, apt, dnf or pacman installs or upgrades tmux, and whether this machine
// has one of them. Otherwise it says what to do by hand. Homebrew itself is never installed.
func (h *Host) tmuxCommand(installed bool) (string, bool) {
	command := h.hint("tmux")
	if h.mac() {
		if _, err := h.LookPath("brew"); err != nil {
			return command, false
		}
		return "brew install tmux", true // it upgrades an earlier one too
	}
	// dnf's install leaves an old one as it is.
	if installed && strings.HasPrefix(command, "sudo dnf ") {
		command = "sudo dnf upgrade tmux"
	}
	words := strings.Fields(command)
	return command, len(words) > 1 && words[0] == "sudo" && slices.Contains([]string{"apt", "dnf", "pacman"}, words[1])
}

// needTmux finds a tmux that will do. Without one it shows the command that brings it, and runs
// that only when somebody at the terminal says yes.
func (h *Host) needTmux(ctx context.Context, dryRun bool) error {
	missing := h.findTmux(ctx)
	if !errors.Is(missing, errTmux) {
		return missing
	}
	_, err := h.LookPath("tmux")
	command, runnable := h.tmuxCommand(err == nil)
	refused := fmt.Errorf("%w. To mend it: %s", missing, command)
	if !runnable || dryRun || !h.Terminal || h.Interactive == nil {
		return refused
	}
	h.say("%v. To get it:\n  %s", missing, command)
	yes, err := h.ask("Run it now?", false)
	if err != nil {
		return err
	}
	if !yes {
		return refused
	}
	words := strings.Fields(command)
	if err := h.Interactive(ctx, words[0], words[1:]...); err != nil {
		return fmt.Errorf("%s: %w", command, err)
	}
	return h.findTmux(ctx)
}
