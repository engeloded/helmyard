package procfs

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// CurrentBoot reads the boot the system is in now.
func CurrentBoot() (Boot, error) { return readBoot("/proc") }

// readBoot names a boot by the kernel's id and the start of the first process. A container has
// its host's boot id, but a first process of its own.
func readBoot(proc string) (Boot, error) {
	raw, err := os.ReadFile(filepath.Join(proc, "sys/kernel/random/boot_id"))
	if err != nil {
		return Boot{}, fmt.Errorf("boot id: %w", err)
	}
	kernel := string(bytes.TrimSpace(raw))
	if kernel == "" {
		return Boot{}, errors.New("boot id: empty")
	}
	raw, err = os.ReadFile(filepath.Join(proc, "1/stat"))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		// /proc is mounted with hidepid. Then a container that starts again is not noticed.
		started, err := kernelStart(proc)
		return Boot{ID: kernel, StartedAt: started}, err
	}
	if err != nil {
		return Boot{}, fmt.Errorf("first process: %w", err)
	}
	first, err := parseStat(1, raw)
	if err != nil {
		return Boot{}, fmt.Errorf("first process: %w", err)
	}
	// Not the btime of /proc/stat: in a container that can be the host's.
	started, err := first.StartedAt()
	if err != nil {
		return Boot{}, fmt.Errorf("first process: %w", err)
	}
	return Boot{ID: kernel + "/" + strconv.FormatUint(first.Start, 10), StartedAt: started}, nil
}

func kernelStart(proc string) (time.Time, error) {
	stat, err := os.ReadFile(filepath.Join(proc, "stat"))
	if err != nil {
		return time.Time{}, fmt.Errorf("boot time: %w", err)
	}
	for line := range strings.Lines(string(stat)) {
		value, ok := strings.CutPrefix(line, "btime ")
		if !ok {
			continue
		}
		seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return time.Time{}, fmt.Errorf("boot time: %w", err)
		}
		return time.Unix(seconds, 0), nil
	}
	return time.Time{}, errors.New("boot time: /proc/stat has no btime")
}
