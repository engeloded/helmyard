package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// screen says whether the output is a terminal, and how many columns it has, 0 when it does not tell.
var screen = func() (int, bool) {
	if !isTerminal(os.Stdout.Fd()) {
		return 0, false
	}
	size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, true
	}
	return int(size.Col), true
}
