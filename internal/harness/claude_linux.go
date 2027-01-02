package harness

import (
	"strconv"

	"github.com/engeloded/sessionbay/internal/procfs"
)

// ClaudeStart is how Claude writes down when a process started: in clock ticks, as in
// /proc/<pid>/stat.
func ClaudeStart(p procfs.Process) string { return strconv.FormatUint(p.Start, 10) }
