package tmux

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// endWithDaemon has a control client end well also where the daemon is killed and cannot detach it.
// A tmux up to 3.8b that sees the end of the client's input then keeps the client for good where
// output waits for it, and could end itself, see leave. So the client has the daemon's end of its
// input as well, which then stays open, and the kernel asks the client to end: it takes leave of
// tmux by itself. It must not have the other end of its output too, or it could wait for ever to
// write its last line. The kernel asks when the thread ends that started the client, which in Go is
// the daemon's end: only a goroutine that is locked to its thread ends one before.
func endWithDaemon(cmd *exec.Cmd, stdin *os.File) {
	cmd.ExtraFiles = []*os.File{stdin}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}

// unblocked gives the daemon's end of the input back as a file whose Close ends a write that
// waits, for a tmux that stalls with a full pipe. Handing it to the client made it block, where a
// Close ends no write. It closes the file that it was given.
func unblocked(stdin *os.File) (*os.File, error) {
	defer func() { _ = stdin.Close() }()
	conn, err := stdin.SyscallConn()
	if err != nil {
		return nil, fmt.Errorf("reach the pipe: %w", err)
	}
	fd := -1
	// Not stdin.Fd, which is what makes it block.
	if cerr := conn.Control(func(old uintptr) {
		if fd, err = unix.FcntlInt(old, unix.F_DUPFD_CLOEXEC, 0); err == nil {
			err = unix.SetNonblock(fd, true)
		}
	}); cerr != nil {
		err = cerr
	}
	if err != nil {
		if fd >= 0 {
			_ = unix.Close(fd)
		}
		return nil, fmt.Errorf("unblock the pipe: %w", err)
	}
	return os.NewFile(uintptr(fd), stdin.Name()), nil
}
