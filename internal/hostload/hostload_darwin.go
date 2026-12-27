package hostload

import (
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

// Read is the load now, nil where the system does not tell it.
func Read(home string) *Load {
	raw, err := unix.SysctlRaw("vm.loadavg")
	if err != nil {
		return nil
	}
	load, ok := parseLoadavg(raw)
	if !ok {
		return nil
	}
	out := &Load{Load: load, CPUs: runtime.NumCPU()}
	// The share that memory_pressure shows as free. The count of free pages would leave out what the
	// system only keeps for later.
	total, totalErr := unix.SysctlUint64("hw.memsize")
	available, availableErr := unix.SysctlUint32("kern.memorystatus_level")
	if totalErr == nil && availableErr == nil {
		if used, ok := usedMemory(total, available); ok {
			out.MemoryUsed, out.MemoryTotal = used, total
		}
	}
	if started, err := unix.SysctlTimeval("kern.boottime"); err == nil {
		out.UptimeSeconds = max(0, int64(time.Since(time.Unix(started.Unix())).Seconds()))
	}
	out.addDisk(home)
	return out
}
