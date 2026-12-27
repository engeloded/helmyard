package chat

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

// claudeTasksBelow tells the task that a process below the pane writes the output of, "" for none.
func claudeTasksBelow(int) (func(pid int) string, error) {
	return func(pid int) string {
		task, _ := claudeTaskOf(pid)
		return task
	}, nil
}

// claudeTaskOf is the task that a process writes the output of, and the link to that file.
func claudeTaskOf(pid int) (task, link string) {
	for _, fd := range []string{"1", "2"} {
		link := fmt.Sprintf("/proc/%d/fd/%s", pid, fd)
		if task := claudeTaskAt(link); task != "" {
			return task, link
		}
	}
	return "", ""
}

func claudeTaskAt(link string) string {
	path, err := os.Readlink(link)
	if err != nil {
		return "" // it has ended
	}
	return firstMatch(claudeOutputFile, strings.TrimSuffix(path, " (deleted)"))
}

// claudeOutput opens the very file that the process writes to, so there is no path in which a link
// could lead elsewhere. nil when it has ended.
func claudeOutput(p commandProcess) (*os.File, error) {
	_, link := claudeTaskOf(p.pid)
	if link == "" {
		return nil, nil
	}
	f, err := os.OpenFile(link, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil
	}
	// Another process can have the number by now, or this one another file.
	info, err := f.Stat()
	if err == nil && info.Mode().IsRegular() && claudeTaskAt(fmt.Sprintf("/proc/self/fd/%d", f.Fd())) == p.id {
		return f, nil
	}
	return nil, errors.Join(err, f.Close())
}
