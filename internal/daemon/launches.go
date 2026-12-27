package daemon

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/envelope"
	"github.com/engeloded/helmyard/internal/procfs"
	"github.com/engeloded/helmyard/internal/supervisor"
)

const tmutilTimeout = 10 * time.Second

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
		log.Printf("Time Machine may back up %s, which can hold secrets for a moment: %v", tmuxDir, err)
	}
	return nil
}

func tmutil(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), tmutilTimeout)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "/usr/bin/tmutil", "addexclusion", dir).CombinedOutput(); err != nil {
		return fmt.Errorf("tmutil: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
