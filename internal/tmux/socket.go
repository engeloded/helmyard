package tmux

import (
	"errors"
	"strings"
)

// listsSocket looks for the path at the end of a line, which is where the kernel's list on
// Linux and the one of netstat on macOS have it.
func listsSocket(table, path string) bool {
	for line := range strings.Lines(table) {
		if strings.HasSuffix(strings.TrimRight(line, "\r\n"), " "+path) {
			return true
		}
	}
	return false
}

// netstatLists reads what netstat prints on macOS. It warns and still succeeds when it cannot
// list the sockets, so only a list with a heading is an answer.
func netstatLists(out, path string) (bool, error) {
	if !strings.HasPrefix(out, "Active LOCAL (UNIX) domain sockets") {
		return false, errors.New("tmux: look for the server's socket: netstat gave no list")
	}
	return listsSocket(out, path), nil
}
