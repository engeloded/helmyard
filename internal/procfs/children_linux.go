package procfs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ReadChildren returns immediate child PIDs across every thread of a process.
// It retries an incomplete thread snapshot and preserves first-seen child order.
// A changing live process returns uncertainty rather than an empty snapshot.
//
// A program that starts up adds threads for some milliseconds, so it waits a little for a
// quiet moment.
func ReadChildren(pid int) ([]int, error) {
	for try := 1; ; try++ {
		children, err := (reader{}).ReadChildren(pid)
		if !errors.Is(err, errThreadsChanged) || try == quietTries {
			return children, err
		}
		time.Sleep(quietPause)
	}
}

const (
	quietTries = 20
	quietPause = 10 * time.Millisecond
)

var errThreadsChanged = errors.New("process threads changed during observation")

type reader struct {
	readDir func(string) ([]os.DirEntry, error)
}

func (p reader) ReadChildren(pid int) ([]int, error) {
	if p.readDir == nil {
		p.readDir = os.ReadDir
	}
	task := filepath.Join("/proc", strconv.Itoa(pid), "task")
	// A task can exit between listing its TID and reading its children while
	// the process remains alive. Discard that incomplete snapshot and retry.
	for range 3 {
		children, err := p.snapshot(task)
		if err == nil {
			return children, nil
		}
		if !Exited(err) && !errors.Is(err, errThreadsChanged) {
			return nil, err
		}
	}
	// Only the process directory's absence proves process exit. A vanished
	// thread must not authorize absence of a still-running producer.
	if _, err := os.Stat(filepath.Dir(task)); err != nil {
		return nil, err
	}
	return nil, errThreadsChanged
}

// snapshot reads the children of all threads, and fails when the threads change meanwhile.
func (p reader) snapshot(task string) ([]int, error) {
	threads, err := p.readDir(task)
	if err != nil {
		return nil, err
	}
	var children []int
	for _, thread := range threads {
		raw, err := os.ReadFile(filepath.Join(task, thread.Name(), "children"))
		if err != nil {
			return nil, err
		}
		for _, field := range strings.Fields(string(raw)) {
			child, err := strconv.Atoi(field)
			if err != nil || child <= 0 {
				return nil, errors.New("invalid process child identity")
			}
			if !slices.Contains(children, child) {
				children = append(children, child)
			}
		}
	}
	after, err := p.readDir(task)
	if err != nil {
		return nil, err
	}
	if !slices.EqualFunc(threads, after, func(a, b os.DirEntry) bool { return a.Name() == b.Name() }) {
		return nil, errThreadsChanged
	}
	return children, nil
}
