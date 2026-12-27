package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// ErrHostStopping means the host is shutting down, so an agent that ended proves nothing
// about its session.
var ErrHostStopping = errors.New("supervisor: the host is shutting down")

// systemdTimeout bounds the question to systemd, which answers at once unless it is busy.
//
//nolint:unused // macOS has no systemd
const systemdTimeout = 5 * time.Second

// checkHostUp fails while the host shuts down, or when that cannot be found out. A shutdown
// ends the agents too, and on record that would look like a crash, which recovery does not
// reopen. Call it after the end was seen: systemd says that it is stopping before it ends
// anything, so an end that it caused is always recognized.
func (s *Supervisor) checkHostUp(ctx context.Context) error {
	stopping, err := s.cfg.HostStopping(ctx)
	if err != nil {
		return err
	}
	if stopping {
		return ErrHostStopping
	}
	return nil
}

// systemdStopping is false on a host without systemd, which nothing can be asked.
//
//nolint:unused // macOS has no systemd
func systemdStopping(ctx context.Context) (bool, error) {
	if _, err := os.Stat("/run/systemd/system"); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, systemdTimeout)
	defer cancel()
	// It also exits with an error for a host that runs with a failed service.
	out, err := exec.CommandContext(ctx, "systemctl", "is-system-running").Output()
	return parseSystemState(string(out), err)
}

func parseSystemState(out string, cause error) (stopping bool, err error) {
	state := strings.TrimSpace(out)
	if state == "stopping" {
		return true, nil
	}
	if slices.Contains([]string{"initializing", "starting", "running", "degraded", "maintenance"}, state) {
		return false, nil
	}
	return false, fmt.Errorf("supervisor: is the host shutting down: systemd says %q: %w", state, cause)
}
