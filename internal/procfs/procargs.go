package procfs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"
	"time"
)

// This file has what macOS needs and no call to it, so that it is tested everywhere.

// procargs is what the kernel of macOS tells with kern.procargs2 of a process.
type procargs struct {
	Exec string // the path it was started by, with its links
	Argv []string
	// Env also has the few strings that the kernel adds for the loader. It is empty only when
	// the kernel keeps it back, as it does for the programs that macOS protects.
	Env []string
}

// parseProcargs reads the number of arguments, the program, the arguments and the variables,
// each of them ended by a zero byte. More zero bytes align the first argument.
func parseProcargs(raw []byte) (procargs, error) {
	if len(raw) < 4 {
		return procargs{}, errors.New("process arguments: too short")
	}
	argc := int(binary.LittleEndian.Uint32(raw)) // both kinds of Mac are little-endian
	program, rest, _ := bytes.Cut(raw[4:], []byte{0})
	out := procargs{Exec: string(program)}
	rest = bytes.TrimLeft(rest, "\x00")
	for range argc {
		arg, after, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			return procargs{}, errors.New("process arguments: cut off")
		}
		out.Argv, rest = append(out.Argv, string(arg)), after
	}
	for kv := range bytes.SplitSeq(rest, []byte{0}) {
		if len(kv) > 0 {
			out.Env = append(out.Env, string(kv))
		}
	}
	return out, nil
}

// member is a process in the search for those with a mark in their environment.
type member struct {
	Stat
	session int  // the process that leads its session
	marked  bool // its environment has the mark
	hidden  bool // its environment cannot be read
}

// withMark returns the marked processes, and the hidden ones that must have inherited the
// mark: those below a marked process, and those in a session that a marked one leads, since
// all in a session descend from its leader. A hidden one that left both is not found.
func withMark(all []member, self int) []Process {
	marked := map[int]bool{}
	for _, m := range all {
		if m.marked && !m.Ended {
			marked[m.PID] = true
		}
	}
	for grew := true; grew; {
		grew = false
		for _, m := range all {
			if m.hidden && !m.Ended && !marked[m.PID] && (marked[m.Parent] || marked[m.session]) {
				marked[m.PID], grew = true, true
			}
		}
	}
	var out []Process
	for _, m := range all {
		if marked[m.PID] && m.PID != self {
			out = append(out, m.Process)
		}
	}
	return out
}

// loginBoot adds the user's login to a boot, as a container's start is added on Linux: a
// logout ends the agents too, and what it closed is to come back after the next login. started
// are the starts of the user's loginwindow processes, of which each login has a new one. There
// is none for a user who only came by ssh.
func loginBoot(kernel Boot, started []Process) Boot {
	out := kernel
	var last uint64
	for _, p := range started {
		if p.Start > last {
			last = p.Start
			out = Boot{ID: kernel.ID + "/" + strconv.FormatUint(last, 10), StartedAt: time.UnixMicro(int64(last))}
		}
	}
	return out
}
