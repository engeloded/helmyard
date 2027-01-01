//go:build !linux

package tmux

import (
	"os"
	"os/exec"
)

// endWithDaemon does nothing where no kernel tells a process of its parent's end: with its input
// kept open the client would stay for good. So the client of a daemon that is killed sees that end.
func endWithDaemon(*exec.Cmd, *os.File) {}

// unblocked gives the daemon's end of the input back as it is: nothing made it block.
func unblocked(stdin *os.File) (*os.File, error) { return stdin, nil }
