// Package hostgraphics checks Linux prerequisites for Chromium hardware rendering.
package hostgraphics

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

type Runner = func(context.Context, string, ...string) (string, error)

type Device struct {
	Accessible  bool
	RenderGroup bool
}

type Setup string

const (
	NeedsDriver Setup = "driver"
	NeedsAccess Setup = "access"
	NeedsBoth   Setup = "driver_and_access"
)

func advice(device Device, driverMissing bool) Setup {
	if device.Accessible {
		if driverMissing {
			return NeedsDriver
		}
	} else if device.RenderGroup {
		if driverMissing {
			return NeedsBoth
		}
		return NeedsAccess
	}
	return ""
}

// Check only inspects the host. An unknown package status is never reported as missing.
func Check(ctx context.Context, run Runner) Setup {
	if runtime.GOOS != "linux" {
		return ""
	}
	release, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	name := MesaPackage(string(release))
	if name == "" {
		return ""
	}
	device, ok := FindDevice(ctx, run)
	if !ok {
		return ""
	}
	installed, err := PackageInstalled(ctx, run, name)
	return advice(device, err == nil && !installed)
}

func FindDevice(ctx context.Context, run Runner) (Device, bool) {
	devices, _ := filepath.Glob("/dev/dri/renderD*")
	var groupDevice Device
	for _, path := range devices {
		driver, err := filepath.EvalSymlinks(filepath.Join("/sys/class/drm", filepath.Base(path), "device/driver"))
		if err != nil || !slices.Contains([]string{"amdgpu", "i915", "xe"}, filepath.Base(driver)) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			continue
		}
		if file, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			_ = file.Close()
			return Device{Accessible: true}, true
		}
		if group, err := run(ctx, "/usr/bin/stat", "-c", "%G", "--", path); err == nil && strings.TrimSpace(group) == "render" {
			groupDevice = Device{RenderGroup: true}
		}
	}
	return groupDevice, groupDevice.RenderGroup
}

func PackageInstalled(ctx context.Context, run Runner, name string) (bool, error) {
	pkg, err := run(ctx, "/usr/bin/dpkg-query", "-W", "-f=${db:Status-Status}", name)
	if err != nil {
		status, ok := errors.AsType[interface {
			error
			ExitCode() int
		}](err)
		if !ok || status.ExitCode() != 1 {
			return false, fmt.Errorf("check the installed Vulkan driver: %w", err)
		}
	}
	return strings.TrimSpace(pkg) == "installed", nil
}

func MesaPackage(release string) string {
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
