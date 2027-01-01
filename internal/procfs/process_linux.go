package procfs

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ReadStat reads a process's identity and parent.
func ReadStat(pid int) (Stat, error) {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return Stat{}, err
	}
	return parseStat(pid, raw)
}

func parseStat(pid int, raw []byte) (Stat, error) {
	// The name can hold spaces and brackets, so count from its last closing one.
	fields := strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))
	if len(fields) < 20 {
		return Stat{}, fmt.Errorf("process %d: unreadable stat", pid)
	}
	parent, parentErr := strconv.Atoi(fields[1])
	terminal, terminalErr := strconv.ParseInt(fields[4], 10, 32)
	start, startErr := strconv.ParseUint(fields[19], 10, 63) // 63 bits: also a time.Duration
	if err := errors.Join(parentErr, terminalErr, startErr); err != nil {
		return Stat{}, fmt.Errorf("process %d: unreadable stat: %w", pid, err)
	}
	return Stat{
		Process: Process{PID: pid, Start: start}, Parent: parent, Ended: strings.Contains("ZX", fields[0]),
		Terminal: uint64(uint32(terminal)), InFront: terminal != 0 && fields[2] == fields[5],
	}, nil
}

// ticksPerSecond is the unit of the times in /proc. Linux fixes it for programs.
const ticksPerSecond = 100

// StartedAt is when the process started, by the clock as it is set now.
func (p Process) StartedAt() (time.Time, error) {
	var up unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &up); err != nil {
		return time.Time{}, fmt.Errorf("time since the host started: %w", err)
	}
	return time.Now().Add(time.Duration(p.Start)*(time.Second/ticksPerSecond) - time.Duration(up.Nano())), nil
}

// signal sends sig to exactly this process. One that already ended is no error.
func (p Process) signal(sig syscall.Signal) error {
	fd, err := unix.PidfdOpen(p.PID, 0)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open process %d: %w", p.PID, err)
	}
	defer unix.Close(fd)
	// The descriptor now holds the process, so a match here cannot go stale.
	if alive, err := p.Alive(); err != nil || !alive {
		return err
	}
	if err := unix.PidfdSendSignal(fd, sig, nil, 0); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("signal process %d: %w", p.PID, err)
	}
	return nil
}

// WithEnv returns this user's processes that were started with key=value in their
// environment, wherever they are now in the process tree.
func WithEnv(key, value string) ([]Process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	want := []byte(key + "=" + value)
	var out []Process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "environ"))
		if err != nil || !slices.ContainsFunc(bytes.Split(raw, []byte{0}), func(kv []byte) bool { return bytes.Equal(kv, want) }) {
			continue // also one that ended, or that belongs to someone else
		}
		stat, err := ReadStat(pid)
		if Exited(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, stat.Process)
	}
	return out, nil
}
