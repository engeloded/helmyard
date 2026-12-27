package procfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
	"time"
)

// Exited reports that a read failed because the process or thread is gone.
// An entry looked up after the exit is missing (ENOENT); one already open when
// the process exits answers ESRCH, which os.ErrNotExist does not match.
func Exited(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH)
}

// maxTree bounds how much of a process tree is read.
const maxTree = 4096

// Process names one process for good: the kernel reuses a pid, but not with the same start.
type Process struct {
	PID int
	// Start is in clock ticks since the host started, on macOS in microseconds since 1970.
	Start uint64
}

// Stat is what the system says of a process, as far as it is needed here.
type Stat struct {
	Process
	Parent int
	// Ended marks a process that exited and waits for its parent to notice.
	Ended bool
	// Terminal is the device of its terminal, 0 for none. InFront says that its group is the one
	// that gets what is typed there.
	Terminal uint64
	InFront  bool
}

// Alive reports whether exactly this process still runs.
func (p Process) Alive() (bool, error) {
	stat, err := ReadStat(p.PID)
	if Exited(err) {
		return false, nil
	}
	return err == nil && stat.Start == p.Start && !stat.Ended, err
}

// Tree returns the process and everything below it, parents first. A process that ends
// meanwhile is left out.
func Tree(pid int) ([]Process, error) {
	var out []Process
	seen := map[int]bool{}
	for queue := []int{pid}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		if at <= 0 || seen[at] {
			continue
		}
		if seen[at] = true; len(seen) > maxTree {
			return nil, errors.New("process tree too large")
		}
		stat, err := ReadStat(at)
		if Exited(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, stat.Process)
		children, err := ReadChildren(at)
		if err != nil && !Exited(err) {
			return nil, err
		}
		queue = append(queue, children...)
	}
	return out, nil
}

const (
	endPoll = 25 * time.Millisecond
	// killWait is how long a killed process may take to disappear.
	killWait = 5 * time.Second
)

// End stops every process that find returns: asked first, and killed after grace. It looks
// again until nothing is left, since a process can start another while it ends. One that was
// asked counts until it is gone, also when find lost it along with its parent.
func End(ctx context.Context, grace time.Duration, find func() ([]Process, error)) error {
	asked := map[Process]bool{}
	started := time.Now()
	for {
		left, err := find()
		if err != nil {
			return err
		}
		for p := range asked {
			if slices.Contains(left, p) {
				continue
			}
			alive, err := p.Alive()
			if err != nil {
				return err
			}
			if alive {
				left = append(left, p)
			}
		}
		if len(left) == 0 {
			return nil
		}
		overdue := time.Since(started) > grace
		if time.Since(started) > grace+killWait {
			return fmt.Errorf("%d processes did not end, one is %d", len(left), left[0].PID)
		}
		for _, p := range left {
			sig := syscall.SIGTERM
			if overdue {
				sig = syscall.SIGKILL
			} else if asked[p] {
				continue
			}
			asked[p] = true
			if err := p.signal(sig); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(endPoll):
		}
	}
}

// StillAlive keeps the processes that still run.
func StillAlive(all []Process) ([]Process, error) {
	var out []Process
	for _, p := range all {
		alive, err := p.Alive()
		if err != nil {
			return nil, err
		}
		if alive {
			out = append(out, p)
		}
	}
	return out, nil
}
