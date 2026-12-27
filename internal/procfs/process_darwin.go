package procfs

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// zombie is SZOMB of sys/proc.h.
const zombie = 5

// ReadStat reads a process's identity and parent.
func ReadStat(pid int) (Stat, error) {
	found, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil {
		return Stat{}, fmt.Errorf("process %d: %w", pid, err)
	}
	for i := range found {
		if int(found[i].Proc.P_pid) == pid {
			return statOf(&found[i]), nil
		}
	}
	return Stat{}, fmt.Errorf("process %d: %w", pid, os.ErrNotExist)
}

func statOf(k *unix.KinfoProc) Stat {
	start := k.Proc.P_starttime
	terminal := uint64(0)
	if k.Eproc.Tdev != -1 { // NODEV
		terminal = uint64(uint32(k.Eproc.Tdev))
	}
	return Stat{
		Process: Process{PID: int(k.Proc.P_pid), Start: uint64(start.Sec)*1e6 + uint64(start.Usec)},
		Parent:  int(k.Eproc.Ppid),
		Ended:   k.Proc.P_stat == zombie,

		Terminal: terminal,
		InFront:  terminal != 0 && k.Eproc.Pgid == k.Eproc.Tpgid,
	}
}

// StartedAt is when the process started, by the clock as it was set then.
func (p Process) StartedAt() (time.Time, error) { return time.UnixMicro(int64(p.Start)), nil }

// signal sends sig to exactly this process. One that already ended is no error.
//
// macOS has no handle that holds a process, so the pid could in theory change hands between
// the check and the signal. It gives pids out in turn, so for that all others would have to
// be used up within these microseconds.
func (p Process) signal(sig syscall.Signal) error {
	if alive, err := p.Alive(); err != nil || !alive {
		return err
	}
	if err := unix.Kill(p.PID, sig); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("signal process %d: %w", p.PID, err)
	}
	return nil
}

// ReadChildren returns immediate child PIDs, the oldest first.
func ReadChildren(pid int) ([]int, error) {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	var children []Process
	found := false
	for i := range all {
		stat := statOf(&all[i])
		found = found || stat.PID == pid
		if stat.Parent == pid && stat.PID != pid {
			children = append(children, stat.Process)
		}
	}
	if !found {
		return nil, fmt.Errorf("process %d: %w", pid, os.ErrNotExist)
	}
	slices.SortFunc(children, func(a, b Process) int { return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.PID, b.PID)) })
	var pids []int
	for _, child := range children {
		pids = append(pids, child.PID)
	}
	return pids, nil
}

func readProcargs(pid int) (procargs, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return procargs{}, fmt.Errorf("arguments of process %d: %w", pid, err)
	}
	return parseProcargs(raw)
}

// WithEnv returns this user's processes that were started with key=value in their
// environment, wherever they are now in the process tree. macOS keeps back the environment of
// its own programs, such as /bin/sh: see withMark for which of those are found.
func WithEnv(key, value string) ([]Process, error) {
	found, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Geteuid())
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	all := make([]member, 0, len(found))
	for i := range found {
		m := member{Stat: statOf(&found[i])}
		args, err := readProcargs(m.PID)
		if err != nil || len(args.Env) == 0 {
			m.hidden = true
			m.session, _ = unix.Getsid(m.PID) // 0, which leads nothing, when it just ended
		} else {
			m.marked = slices.Contains(args.Env, key+"="+value)
		}
		all = append(all, m)
	}
	return withMark(all, os.Getpid()), nil
}
