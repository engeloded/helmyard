package install

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

type browserRenderDevice struct {
	accessible  bool
	renderGroup bool
}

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
		return errors.New("run Browser setup as the account that runs Helmyard")
	}
	if cmp.Or(h.OS, runtime.GOOS) != "linux" {
		h.say("Chromium uses the system graphics driver on this platform.")
		return nil
	}
	devices, err := filepath.Glob("/dev/dri/renderD*")
	if err != nil {
		return err
	}
	var groupDevice browserRenderDevice
	for _, path := range devices {
		driver, err := filepath.EvalSymlinks(filepath.Join("/sys/class/drm", filepath.Base(path), "device/driver"))
		if err != nil || !slices.Contains([]string{"amdgpu", "i915", "xe"}, filepath.Base(driver)) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			continue
		}
		// Use the normal device access rules. Never change ownership or mode.
		device := browserRenderDevice{}
		if file, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			device.accessible = true
			_ = file.Close()
		}
		if group, err := h.Run(ctx, "/usr/bin/stat", "-c", "%G", "--", path); err == nil {
			device.renderGroup = strings.TrimSpace(group) == "render"
		}
		if device.accessible {
			return h.setupBrowserGPU(ctx, device)
		}
		if device.renderGroup {
			groupDevice = device
		}
	}
	if groupDevice.renderGroup {
		return h.setupBrowserGPU(ctx, groupDevice)
	}
	h.say("No supported, accessible AMD or Intel render device found. Chromium can use software rendering.")
	return nil
}

func (h *Host) setupBrowserGPU(ctx context.Context, device browserRenderDevice) error {
	name := mesaPackage(h.OSRelease)
	if name == "" || !device.accessible && !device.renderGroup {
		h.say("Automatic graphics setup is unavailable for this system. Chromium uses the available system drivers.")
		return nil
	}
	pkg, err := h.Run(ctx, "/usr/bin/dpkg-query", "-W", "-f=${db:Status-Status}", name)
	if err != nil {
		status, ok := errors.AsType[interface {
			error
			ExitCode() int
		}](err)
		if !ok || status.ExitCode() != 1 {
			return fmt.Errorf("check the installed Vulkan driver: %w", err)
		}
	}
	var steps [][]string
	if strings.TrimSpace(pkg) != "installed" {
		steps = append(steps, gpuPackage(name))
	}
	if !device.accessible {
		needsGroup, err := h.needsRenderGroup(ctx)
		if err != nil {
			return err
		}
		if needsGroup {
			steps = append(steps, gpuGroup(h.User))
		}
	}
	if len(steps) == 0 {
		if !device.accessible {
			h.say("This process still lacks render access. Start a fresh login and user service session, or reboot when convenient.")
		}
		return nil
	}
	if !h.Terminal || h.Interactive == nil {
		h.say("For optional GPU setup, run helmyard browser setup from a terminal on this host.")
		return nil
	}
	h.say("Helmyard can prepare this host for Chromium hardware acceleration:")
	for _, step := range steps {
		h.say("  sudo %s", strings.Join(step, " "))
	}
	yes, err := h.ask("Apply these graphics changes?", false)
	if err != nil || !yes {
		return err
	}
	for _, step := range steps {
		if err := h.Interactive(ctx, "/usr/bin/sudo", step...); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(step[0]), err)
		}
	}
	if !device.accessible {
		h.say("GPU access takes effect when the user service starts with refreshed group membership. Reboot when convenient.")
	}
	return nil
}

func (h *Host) needsRenderGroup(ctx context.Context) (bool, error) {
	if !localAccount.MatchString(h.User) {
		return false, errors.New("could not identify the local Helmyard account")
	}
	uid, err := h.Run(ctx, "/usr/bin/id", "-u", "--", h.User)
	if err != nil || strings.TrimSpace(uid) != strconv.Itoa(h.UID) {
		return false, errors.New("the Helmyard account name does not match the current user ID")
	}
	groups, err := h.Run(ctx, "/usr/bin/id", "-nG", "--", h.User)
	if err != nil {
		return false, fmt.Errorf("check Helmyard account groups: %w", err)
	}
	return !slices.Contains(strings.Fields(groups), "render"), nil
}

func mesaPackage(release string) string {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return ""
	}
	for line := range strings.Lines(release) {
		if id, ok := strings.CutPrefix(line, "ID="); ok {
			switch strings.Trim(strings.TrimSpace(id), `"'`) {
			case "debian", "ubuntu":
				return "mesa-vulkan-drivers:" + runtime.GOARCH
			}
			return ""
		}
	}
	return ""
}
