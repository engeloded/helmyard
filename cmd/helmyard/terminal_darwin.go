package main

import "golang.org/x/sys/unix"

// isTerminal reports whether somebody can be asked at this file.
func isTerminal(fd uintptr) bool {
	_, err := unix.IoctlGetTermios(int(fd), unix.TIOCGETA)
	return err == nil
}
