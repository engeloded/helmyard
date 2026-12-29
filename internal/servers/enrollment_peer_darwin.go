package servers

import (
	"net"
	"strings"

	"golang.org/x/sys/unix"
)

func promptPeerPID(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var pid int
	var lookup error
	err = raw.Control(func(fd uintptr) {
		pid, lookup = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	})
	if err != nil {
		return 0, err
	}
	return pid, lookup
}

func promptProcess(pid int) (int, string, error) {
	process, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, "", err
	}
	return int(process.Eproc.Ppid), strings.TrimRight(string(process.Proc.P_comm[:]), "\x00"), nil
}
