package chat

import (
	"errors"
	"os"
	"syscall"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
)

// claudeTasksBelow tells the task that a process below the pane writes the output of, "" for none.
// It asks for all of them at once, since each lsof takes a while.
func claudeTasksBelow(pane int) (func(pid int) string, error) {
	tree, err := procfs.Tree(pane)
	if err != nil {
		return nil, err
	}
	outputs, err := harness.StandardOutputs(tree)
	if err != nil {
		return nil, err
	}
	tasks := map[int]string{}
	for _, one := range outputs {
		if task := firstMatch(claudeOutputFile, one.Path); task != "" && tasks[one.PID] == "" {
			tasks[one.PID] = task
		}
	}
	return func(pid int) string { return tasks[pid] }, nil
}

// claudeOutput opens the file that the process writes to, nil when it has ended. macOS has no link to
// an open file, so it goes by the path, and takes only the same file: a link in its place could lead
// elsewhere.
func claudeOutput(p commandProcess) (*os.File, error) {
	outputs, err := harness.StandardOutputs([]procfs.Process{{PID: p.pid, Start: p.ticks}})
	if err != nil {
		return nil, err
	}
	for _, one := range outputs {
		if firstMatch(claudeOutputFile, one.Path) != p.id {
			continue
		}
		f, err := os.OpenFile(one.Path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return nil, nil
		}
		info, err := f.Stat()
		if err == nil && info.Mode().IsRegular() {
			if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Ino == one.Inode {
				return f, nil
			}
		}
		return nil, errors.Join(err, f.Close())
	}
	return nil, nil
}
