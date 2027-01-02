package tmux

import (
	"errors"
	"io/fs"
	"strings"
	"syscall"
	"testing"
)

func TestNoTerminalLeftIsNoFullDisk(t *testing.T) {
	err := notAttached(&fs.PathError{Op: "open", Path: "/dev/ptmx", Err: syscall.ENOSPC})
	if errors.Is(err, syscall.ENOSPC) || !strings.Contains(err.Error(), "no pseudo-terminal left") {
		t.Errorf("%v", err)
	}
	if err := notAttached(syscall.EACCES); !errors.Is(err, syscall.EACCES) {
		t.Errorf("%v", err)
	}
}
