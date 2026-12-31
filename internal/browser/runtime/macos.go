package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const chromiumMacTeam = "B9A88FL5XJ"

type macCommand func(context.Context, string, ...string) ([]byte, error)

func installMac(ctx context.Context, r release, archive, destination string, run macCommand) (err error) {
	image := archive + ".dmg"
	if err := os.Rename(archive, image); err != nil {
		return err
	}
	// Keep the mountpoint outside directories subject to recursive cleanup.
	mount, err := os.MkdirTemp(filepath.Dir(destination), "mount-")
	if err != nil {
		return err
	}
	attached := false
	defer func() {
		if !attached && os.Remove(mount) == nil {
			return
		}
		err = errors.Join(err, detachMacImage(mount, run))
	}()

	if _, err := run(ctx, "/usr/bin/hdiutil", "attach", image, "-readonly", "-nobrowse", "-mountpoint", mount); err != nil {
		return err
	}
	attached = true
	app := filepath.Join(destination, "Chromium.app")
	if _, err := run(ctx, "/usr/bin/ditto", "--norsrc", filepath.Join(mount, "Chromium.app"), app); err != nil {
		return err
	}
	if err := checkExecutable(filepath.Join(destination, r.executable)); err != nil {
		return err
	}
	return verifyMacApp(ctx, app, run)
}

func detachMacImage(mount string, run macCommand) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := run(ctx, "/usr/bin/hdiutil", "detach", mount)
	if err != nil {
		ctxForce, cancelForce := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancelForce()
		if _, forceErr := run(ctxForce, "/usr/bin/hdiutil", "detach", "-force", mount); forceErr != nil {
			return errors.Join(err, forceErr)
		}
	}
	if err := os.Remove(mount); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func verifyMacApp(ctx context.Context, app string, run macCommand) error {
	// The leaf OID identifies an Apple Developer ID Application certificate.
	requirement := `anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "` + chromiumMacTeam + `"`
	if _, err := run(ctx, "/usr/bin/codesign", "--verify", "--strict", "--deep", "-R", "="+requirement, app); err != nil {
		return err
	}
	output, err := run(ctx, "/usr/sbin/spctl", "--assess", "--type", "execute", "--verbose=4", app)
	if err != nil {
		return fmt.Errorf("assess Chromium with Gatekeeper: %w", err)
	}
	for line := range strings.Lines(string(output)) {
		if strings.TrimSpace(line) == "source=Notarized Developer ID" {
			return nil
		}
	}
	return errors.New("Gatekeeper did not confirm Chromium notarization")
}

func runMacCommand(ctx context.Context, tool string, args ...string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("Chromium provisioning: %s %s: %w", filepath.Base(tool), args[0], err)
	}
	return output, nil
}
