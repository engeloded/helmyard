package chat

import (
	"errors"
	"os"
	"slices"
	"sync"
	"syscall"
	"time"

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
	claudeTaskLooks.Lock()
	defer claudeTaskLooks.Unlock()
	look, known := claudeTaskLooks.of[pane]
	if !known || !slices.Equal(look.tree, tree) || time.Since(look.at) >= claudeTaskAge {
		outputs, err := harness.StandardOutputs(tree)
		if err != nil {
			return nil, err
		}
		look = claudeTaskLook{tree: tree, at: time.Now(), tasks: map[int]string{}}
		for _, one := range outputs {
			if task := firstMatch(claudeOutputFile, one.Path); task != "" && look.tasks[one.PID] == "" {
				look.tasks[one.PID] = task
			}
		}
		if len(claudeTaskLooks.of) >= maxClaudeTaskLooks {
			clear(claudeTaskLooks.of)
		}
		claudeTaskLooks.of[pane] = look
	}
	return func(pid int) string { return look.tasks[pid] }, nil
}

// claudeTaskAge is how long what lsof said stands while the same processes run: one can open its
// output a moment after its start.
const (
	claudeTaskAge      = 10 * time.Second
	maxClaudeTaskLooks = 1000
)

type claudeTaskLook struct {
	tree  []procfs.Process
	at    time.Time
	tasks map[int]string
}

// claudeTaskLooks remembers them by pane: the daemon asks every second, and each lsof takes a while.
var claudeTaskLooks = struct {
	sync.Mutex
	of map[int]claudeTaskLook
}{of: map[int]claudeTaskLook{}}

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
