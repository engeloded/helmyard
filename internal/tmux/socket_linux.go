package tmux

import (
	"fmt"
	"os"
)

// maxSocketPath is what fits in a Linux socket address.
const maxSocketPath = 107

// socketOwned asks the kernel whether any process still has the socket. The entry outlives
// the file.
func socketOwned(path string) (bool, error) {
	raw, err := os.ReadFile("/proc/net/unix")
	if err != nil {
		return false, fmt.Errorf("tmux: look for the server's socket: %w", err)
	}
	return listsSocket(string(raw), path), nil
}
