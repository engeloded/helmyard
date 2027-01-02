package install

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/browser/hostgraphics"
)

func gpuPackage(name string) []string {
	return []string{"/usr/bin/apt-get", "--no-remove", "--no-upgrade", "--no-install-recommends", "install", name}
}

var localAccount = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]*[$]?$`)

func gpuGroup(account string) []string {
	return []string{"/usr/sbin/usermod", "--append", "--groups", "render", "--", account}
}

// SetupBrowserGraphics offers host provisioning from a local terminal.
func (h *Host) SetupBrowserGraphics(ctx context.Context) error {
	if h.UID == 0 {
		return errors.New("run Browser setup as the account that runs SessionBay")
	}
	if cmp.Or(h.OS, runtime.GOOS) != "linux" {
		h.say("Chromium uses the system graphics driver on this platform.")
		return nil
	}
	device, ok := hostgraphics.FindDevice(ctx, h.Run)
	if ok {
		return h.setupBrowserGPU(ctx, device, hostgraphics.PackageInstalled)
	}
	h.say("No supported, accessible AMD or Intel render device found. Chromium can use software rendering.")
	return nil
}

func (h *Host) setupBrowserGPU(ctx context.Context, device hostgraphics.Device, packageInstalled func(string) (bool, error)) error {
	name := hostgraphics.MesaPackage(h.OSRelease)
	if name == "" || !device.Accessible && !device.RenderGroup {
		h.say("Automatic graphics setup is unavailable for this system. Chromium uses the available system drivers.")
		return nil
	}
	installed, err := packageInstalled(name)
	if err != nil {
		return fmt.Errorf("check the installed Vulkan driver: %w", err)
	}
	var steps [][]string
	if !installed {
		steps = append(steps, gpuPackage(name))
	}
	if !device.Accessible {
		needsGroup, err := h.needsRenderGroup(ctx)
		if err != nil {
			return err
		}
		if needsGroup {
			steps = append(steps, gpuGroup(h.User))
		}
	}
	if len(steps) == 0 {
		if !device.Accessible {
			h.say("This process still lacks render access. Start a fresh login and user service session, or reboot when convenient.")
		}
		return nil
	}
	if !h.Terminal || h.Interactive == nil {
		h.say("For optional GPU setup, run sessionbay browser setup from a terminal on this host.")
		return nil
	}
	h.say("SessionBay can prepare this host for Chromium hardware acceleration:")
	for _, step := range steps {
		h.say("  sudo %s", strings.Join(step, " "))
	}
	yes, err := h.ask("Apply these graphics changes?", false)
	if err != nil || !yes {
		return err
	}
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := h.Interactive(ctx, "/usr/bin/sudo", step...); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(step[0]), err)
		}
	}
	if !device.Accessible {
		h.say("GPU access takes effect when the user service starts with refreshed group membership. Reboot when convenient.")
	}
	return nil
}

func (h *Host) needsRenderGroup(ctx context.Context) (bool, error) {
	if !localAccount.MatchString(h.User) {
		return false, errors.New("could not identify the local SessionBay account")
	}
	uid, err := h.Run(ctx, "/usr/bin/id", "-u", "--", h.User)
	if err != nil || strings.TrimSpace(uid) != strconv.Itoa(h.UID) {
		return false, errors.New("the SessionBay account name does not match the current user ID")
	}
	groups, err := h.Run(ctx, "/usr/bin/id", "-nG", "--", h.User)
	if err != nil {
		return false, fmt.Errorf("check SessionBay account groups: %w", err)
	}
	return !slices.Contains(strings.Fields(groups), "render"), nil
}
