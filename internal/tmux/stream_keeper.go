package tmux

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

// keeper becomes a control client, and leaves a small process behind that has the client end well
// also where the daemon is killed. A tmux up to 3.8b can end, and every session with it, where it
// sees the end of a client's input while output still waits for that client (tmux issue 5905). A
// control client that gets a signal does not take leave of tmux either: it exits, which is the end
// of its input. So the keeper has the daemon's ends of both pipes too, and outlives the daemon.
// Once that is gone it kills the client, and holds the pipes until tmux has let go of them: tmux
// then learns of the client's end by its socket alone, and forgets all of it at once.
//
// It waits at 3: a line says that the client has ended, and the end of it that the client is to be
// ended. 4 and 5 are the daemon's ends of the client's input and output. The output does not
// block, so cat can fail before its end.
const keeper = `(
exec </dev/null >/dev/null 2>&1
read -r _ <&3 && exit
kill -9 $$
until cat <&5; do sleep 0.1; done
) &
exec "$@" 3<&- 4>&- 5<&-`

// streamClient is a control client with a keeper, and the daemon's ends of its pipes.
type streamClient struct {
	cmd           *exec.Cmd
	stdin, stdout *os.File
	life          *os.File // what the keeper waits at
}

// startControl starts a control client. It takes the client's command, environment included.
func startControl(client *exec.Cmd) (*streamClient, error) {
	var opened []*os.File
	pipe := func() (r, w *os.File, err error) {
		if r, w, err = os.Pipe(); err != nil {
			return nil, nil, fmt.Errorf("make a pipe: %w", err)
		}
		opened = append(opened, r, w)
		return r, w, nil
	}
	defer func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}()
	in, stdin, err := pipe()
	if err != nil {
		return nil, err
	}
	stdout, out, err := pipe()
	if err != nil {
		return nil, err
	}
	alive, life, err := pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", keeper, "sessionbay-viewer"}, client.Args...)...)
	cmd.Env, cmd.Stdin, cmd.Stdout = client.Env, in, out
	cmd.ExtraFiles = []*os.File{alive, stdin, stdout}
	// What ends the daemon's process group, as Ctrl+C in a terminal does, is not to end these.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start the control client: %w", err)
	}
	c := &streamClient{cmd: cmd}
	if c.stdin, err = unblocked(stdin); err == nil {
		c.stdout, err = unblocked(stdout)
	}
	if err == nil {
		c.life, err = unblocked(life)
	}
	if err != nil {
		c.release() // the pipes close here, and the keeper ends the client
		go func() { _ = cmd.Wait() }()
		return nil, fmt.Errorf("keep the control client's pipes: %w", err)
	}
	return c, nil
}

// ended lets go of a client that has ended, and of its keeper.
func (c *streamClient) ended() {
	_, _ = c.life.Write([]byte("\n")) // nobody reads it after a release
	c.release()
	_ = c.cmd.Wait()
}

// release has the keeper end the client, and closes the daemon's ends of its pipes. It does not
// wait, and can be called more than once.
func (c *streamClient) release() {
	for _, f := range []*os.File{c.life, c.stdin, c.stdout} {
		if f != nil {
			_ = f.Close()
		}
	}
}

// unblocked gives another file for the same end of a pipe, whose Close ends a read or write that
// waits, for a tmux that stalls. Handing a file to a process makes it block, where a Close ends
// neither.
func unblocked(f *os.File) (*os.File, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		return nil, fmt.Errorf("reach the pipe: %w", err)
	}
	fd := -1
	// Not f.Fd, which is what makes it block.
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
	return os.NewFile(uintptr(fd), f.Name()), nil
}
