package hostload

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRead(t *testing.T) {
	proc := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proc, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(proc, proc); got != nil {
		t.Errorf("without a loadavg: %+v", got)
	}
	put("loadavg", "0.50 1.25 2.00 1/234 5678\n")
	got := read(proc, proc)
	if got == nil || got.Load != [3]float64{0.5, 1.25, 2} || got.CPUs < 1 || got.MemoryTotal != 0 || got.DiskTotal == 0 || got.DiskUsed > got.DiskTotal {
		t.Errorf("only the load: %+v", got)
	}
	put("meminfo", "MemTotal:       1000 kB\nMemFree:         100 kB\nMemAvailable:    400 kB\n")
	put("uptime", "3601.77 9999.00\n")
	if got = read(proc, proc); got.MemoryTotal != 1000<<10 || got.MemoryUsed != 600<<10 || got.UptimeSeconds != 3601 {
		t.Errorf("all: %+v", got)
	}
	put("loadavg", "nonsense")
	if got := read(proc, proc); got != nil {
		t.Errorf("nonsense: %+v", got)
	}
}
