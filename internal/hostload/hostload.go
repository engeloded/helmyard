// Package hostload tells how busy the machine is, from the kernel's own numbers. It starts nothing.
package hostload

import "syscall"

// Load is what the machine does now. A part that could not be read is zero.
type Load struct {
	// Load is the average of the last 1, 5 and 15 minutes, in processors.
	Load [3]float64 `json:"load"`
	CPUs int        `json:"cpus"`
	// The sizes are in bytes. The disk is the one that the home folder is on.
	MemoryUsed    uint64 `json:"memory_used"`
	MemoryTotal   uint64 `json:"memory_total"`
	DiskUsed      uint64 `json:"disk_used"`
	DiskTotal     uint64 `json:"disk_total"`
	UptimeSeconds int64  `json:"uptime_seconds"`
}

// addDisk leaves the sizes at zero when the system does not tell them.
func (l *Load) addDisk(home string) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(home, &disk); err == nil && disk.Blocks >= disk.Bfree {
		used := disk.Blocks - disk.Bfree
		// As df counts it: what only root may use is neither used nor there.
		l.DiskUsed, l.DiskTotal = used*uint64(disk.Bsize), (used+disk.Bavail)*uint64(disk.Bsize)
	}
}
