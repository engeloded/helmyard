package tmux

import (
	"os"
	"os/exec"
	"syscall"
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
