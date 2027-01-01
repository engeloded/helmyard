package daemon

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// tmutil can wait long for Time Machine, which is why nothing waits for it.
const tmutilTimeout = 5 * time.Minute

func warnBackup(dir string, err error) {
	log.Printf("Time Machine may back up %s, which can hold secrets for a moment: %v", dir, err)
}

// guardLaunches keeps the secrets in launches off the disk as far as it can where the runtime
// folder is on one: it removes those that a reboot left, and has Time Machine leave the folder
// out. exclude is tmutil.
func guardLaunches(tmuxDir string, boot procfs.Boot, exclude func(dir string) error) error {
	if boot.ID == "" {
		var err error
		if boot, err = procfs.CurrentBoot(); err != nil {
			return err
		}
	}
	if err := envelope.RemoveBefore(supervisor.LaunchDir(tmuxDir), boot.StartedAt); err != nil {
		return err
	}
	if err := os.MkdirAll(tmuxDir, 0o700); err != nil {
		return fmt.Errorf("daemon: %w", err)
	}
	if err := exclude(tmuxDir); err != nil {
		warnBackup(tmuxDir, err)
	}
	return nil
}

// tmutil has Time Machine leave the folder out, beside the start.
func tmutil(dir string) error {
	go func() {
		run := func(ctx context.Context, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, "/usr/bin/tmutil", args...).CombinedOutput()
		}
		if err := excludeFromBackup(run, dir); err != nil {
			warnBackup(dir, err)
		}
	}()
	return nil
}

// excludeFromBackup adds the folder to what Time Machine leaves out, unless it is there.
func excludeFromBackup(run func(ctx context.Context, args ...string) ([]byte, error), dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), tmutilTimeout)
	defer cancel()
	if out, err := run(ctx, "isexcluded", dir); err == nil && strings.Contains(string(out), "[Excluded]") {
		return nil
	}
	if out, err := run(ctx, "addexclusion", dir); err != nil {
		return fmt.Errorf("tmutil: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
