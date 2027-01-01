package harness

import "github.com/engeloded/sessionbay/internal/procfs"

// ClaudeStart is how Claude writes down when a process started: as ps does.
func ClaudeStart(p procfs.Process) string { return psStart(p.Start) }
