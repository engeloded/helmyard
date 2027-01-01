package servers

import (
	"errors"
	"net"
	"os"
	"strconv"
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
		var cred *unix.Ucred
		cred, lookup = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		if lookup == nil {
			pid = int(cred.Pid)
		}
	})
	if err != nil {
		return 0, err
	}
	return pid, lookup
}

var errPromptPeer = errors.New("cannot identify the SSH prompt process")

func promptProcess(pid int) (int, string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, "", err
	}
	text := string(data)
	start, end := strings.IndexByte(text, '('), strings.LastIndexByte(text, ')')
	if start < 0 || end <= start {
		return 0, "", errPromptPeer
	}
	fields := strings.Fields(text[end+1:])
	if len(fields) < 2 {
		return 0, "", errPromptPeer
	}
	parent, err := strconv.Atoi(fields[1])
	return parent, text[start+1 : end], err
}
