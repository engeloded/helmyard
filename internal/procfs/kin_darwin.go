package procfs

import (
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// kinPause bounds the work while a build starts processes without end.
	kinPause = 50 * time.Millisecond
	// kinEvery is how often to look without any sign, well within kinMemory.
	kinEvery = 5 * time.Second
)

func kinSnapshot() ([]member, error) {
	found, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Geteuid())
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	all := make([]member, 0, len(found))
	for i := range found {
		m := member{Stat: statOf(&found[i])}
		m.session, _ = unix.Getsid(m.PID) // 0, which leads nothing, when it just ended
		all = append(all, m)
	}
	return all, nil
}

func kinClassify(pid int, key, value string) (marked, hidden bool) {
	args, err := readProcargs(pid)
	if err != nil || len(args.Env) == 0 {
		return false, true
	}
	return slices.Contains(args.Env, key+"="+value), false
}

// watch looks whenever a known process starts another. An agent's shell can be over within
// milliseconds, and only while it runs can be seen whose it is.
func (k *Kin) watch() {
	kq, err := unix.Kqueue()
	if err != nil {
		log.Printf("watch for new processes: %v", err)
		return // Reconcile still looks now and then
	}
	unix.CloseOnExec(kq)
	var wake unix.Kevent_t
	unix.SetKevent(&wake, 0, unix.EVFILT_USER, unix.EV_ADD|unix.EV_CLEAR)
	if _, err := unix.Kevent(kq, []unix.Kevent_t{wake}, nil, nil); err != nil {
		log.Printf("watch for new processes: %v", err)
		_ = unix.Close(kq)
		return
	}
	// The queue stays open for as long as the daemon runs, so nudge never meets another file.
	k.nudge = func() {
		wake := wake
		wake.Flags, wake.Fflags = 0, unix.NOTE_TRIGGER
		_, _ = unix.Kevent(kq, []unix.Kevent_t{wake}, nil, nil)
	}
	go func() {
		watched := map[Process]bool{}
		for {
			var added bool
			watched, added = k.register(kq, watched)
			every := unix.NsecToTimespec(int64(kinEvery))
			if added { // it may have started others before it was watched
				every = unix.Timespec{}
			}
			if err := await(kq, every); err != nil {
				log.Printf("watch for new processes: %v", err)
				return
			}
			k.mu.Lock()
			if len(k.runs) > 0 {
				if _, err := k.observe(time.Now()); err != nil {
					log.Printf("watch for new processes: %v", err)
				}
			}
			k.mu.Unlock()
			time.Sleep(kinPause)
		}
	}()
}

// await waits for an event and takes all there are. The kernel drops the request for a process
// that ended once its exit is taken, and one left behind would hide the next with that pid.
func await(kq int, every unix.Timespec) error {
	events := make([]unix.Kevent_t, 64)
	for {
		n, err := unix.Kevent(kq, nil, events, &every)
		if err != nil && !errors.Is(err, unix.EINTR) {
			return err
		}
		if n < len(events) {
			return nil
		}
		every = unix.Timespec{}
	}
}

// register asks for the forks and the end of the processes that are new. Without the end, the
// kernel would keep the request for a dead process.
func (k *Kin) register(kq int, watched map[Process]bool) (now map[Process]bool, added bool) {
	now = map[Process]bool{}
	for _, p := range k.living() {
		if now[p] = true; watched[p] {
			continue
		}
		added = true
		var change unix.Kevent_t
		unix.SetKevent(&change, p.PID, unix.EVFILT_PROC, unix.EV_ADD|unix.EV_CLEAR)
		change.Fflags = unix.NOTE_FORK | unix.NOTE_EXIT
		_, _ = unix.Kevent(kq, []unix.Kevent_t{change}, nil, nil) // it may just have ended
	}
	return now, added
}
