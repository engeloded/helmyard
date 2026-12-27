package hostload

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Read is the load now, nil where the system does not tell it.
func Read(home string) *Load { return read("/proc", home) }

func read(proc, home string) *Load {
	raw, err := os.ReadFile(filepath.Join(proc, "loadavg"))
	fields := strings.Fields(string(raw))
	if err != nil || len(fields) < 3 {
		return nil
	}
	out := &Load{CPUs: runtime.NumCPU()}
	for i := range out.Load {
		if out.Load[i], err = strconv.ParseFloat(fields[i], 64); err != nil {
			return nil
		}
	}
	if raw, err := os.ReadFile(filepath.Join(proc, "meminfo")); err == nil {
		total, available := kilobytes(string(raw), "MemTotal:"), kilobytes(string(raw), "MemAvailable:")
		if total >= available {
			out.MemoryTotal, out.MemoryUsed = total, total-available
		}
	}
	if raw, err := os.ReadFile(filepath.Join(proc, "uptime")); err == nil {
		first, _, _ := strings.Cut(string(raw), " ")
		if seconds, err := strconv.ParseFloat(first, 64); err == nil {
			out.UptimeSeconds = int64(seconds)
		}
	}
	out.addDisk(home)
	return out
}

// kilobytes is the value of a line of meminfo, in bytes.
func kilobytes(meminfo, name string) uint64 {
	for line := range strings.Lines(meminfo) {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == name {
			n, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return 0
			}
			return n << 10
		}
	}
	return 0
}
