package tmux

import (
	"context"
	"fmt"
	"os/exec"
)

// maxSocketPath is what fits in a socket address of macOS, with the zero byte at its end.
const maxSocketPath = 103

// socketOwned asks the kernel whether any process still has the socket. The entry outlives
// the file.
func socketOwned(path string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/netstat", "-an", "-f", "unix").Output()
	if err != nil {
		return false, fmt.Errorf("tmux: look for the server's socket: %w", err)
	}
	return netstatLists(string(out), path)
}
