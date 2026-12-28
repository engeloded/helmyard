package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Self is the running daemon as its own unit sees it.
type Self struct {
	Manager Manager
	PID     int
	// Launchd is set on macOS, in place of Manager.
	Launchd *Launchd
}

// Supervised is nil when this process is the main one of the unit. A daemon that was started by
// hand is not, although a unit may be installed beside it.
func (s Self) Supervised(ctx context.Context) error {
	if s.Launchd != nil {
		if s.PID == 0 || s.Launchd.PID(ctx) != s.PID {
			return errors.New("the daemon does not run as a service")
		}
		return nil
	}
	out, err := s.Manager.Run(ctx, "systemctl", "--user", "show", DaemonName, "--property=MainPID", "--value")
	if err != nil {
		return errors.New("the user's systemd does not answer")
	}
	if strings.TrimSpace(out) != strconv.Itoa(s.PID) {
		return errors.New("the daemon does not run as a service")
	}
	return nil
}

// Restart has systemd restart the unit. It only queues that, since systemd ends this process for
// it. The unit's KillMode=process spares all else, and the sessions are in a tmux server of their own. A stop
// that somebody asked for meanwhile is not replaced by it: then it fails.
func (s Self) Restart(ctx context.Context) error {
	if err := s.Supervised(ctx); err != nil {
		return fmt.Errorf("service: %w", err)
	}
	if s.Launchd != nil {
		return s.Launchd.restartSelf(ctx)
	}
	return s.Manager.systemctl(ctx, "restart", "--no-block", "--job-mode=fail", DaemonName)
}
