package chat

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/helmyard/internal/procfs"
)

// claudeOutputFile is where Claude Code has a command write, named after the task.
var claudeOutputFile = regexp.MustCompile(`/[0-9a-f]{8}-[0-9a-f-]{27}/tasks/([0-9A-Za-z_-]{1,72})\.output$`)

// claudeSession is the variable in which Claude Code tells each command the conversation it is of.
// Nothing else of an environment is kept.
const claudeSession = "CLAUDE_CODE_SESSION_ID"

// claudeCallOf goes by the file that a command writes to: Claude Code opens it for the shell. Its
// monitors, helpers and MCP servers have none.
func claudeCallOf(int) func(int) (commandCall, bool) {
	return func(pid int) (commandCall, bool) {
		task, _ := claudeTaskOf(pid)
		if task == "" {
			return commandCall{}, false
		}
		told, err := procfs.Variables(pid, claudeSession)
		if err != nil {
			return commandCall{}, false // it has ended
		}
		return commandCall{id: task, talk: told[claudeSession]}, true
	}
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

// claudeAnswered finds the call that a line answers. The result itself can be large.
var claudeAnswered = regexp.MustCompile(`"tool_use_id":"([^"\\]+)"`)

// claudeCommands notes the commands that Claude waits for, and those that went to the background,
// at once or later.
func claudeCommands(file File) func(commandLog, []byte) commandLog {
	parse := file.parser()
	return func(l commandLog, raw []byte) commandLog {
		if bytes.Contains(raw, []byte(`"name":"Bash"`)) {
			said := parse(raw)
			for _, e := range said.entries {
				if e.Tool != nil && e.Tool.Verb == VerbRun && said.at != nil {
					command, _ := head(cmp.Or(e.Tool.Input, e.Tool.Target), maxOutput)
					l.waited[e.Tool.ID] = waitedCall{at: *said.at, command: command}
				}
			}
		}
		if len(l.waited) == 0 || !bytes.Contains(raw, []byte(`"tool_result"`)) {
			return l
		}
		if bytes.Contains(raw, []byte(`"backgroundTaskId"`)) {
			for _, e := range parse(raw).entries {
				if r := e.Result; r != nil && r.Status == StatusRunning && l.waited[r.For].command != "" {
					l.tasks[r.Task] = l.waited[r.For].command
				}
			}
		}
		for _, m := range claudeAnswered.FindAllSubmatch(raw, -1) {
			delete(l.waited, string(m[1]))
		}
		return l
	}
}

// findClaudeCommand looks into the conversation that the process names and the one that Claude is
// in now. One that none of them has as a background task is waited for, or was started in a way that
// Claude writes nothing of: then only the program's name is known.
func findClaudeCommand(r *Running, root File, p commandProcess) (out RunningCommand, ok bool, err error) {
	from := agentStart(p.pid)
	talks := []File{root}
	if claudeAgentID.MatchString(p.talk) && p.talk != root.ID {
		talks = append(talks, File{ID: p.talk, Path: filepath.Join(filepath.Dir(root.Path), p.talk+".jsonl"), Format: root.Format})
	}
	isWaited := false
	for _, talk := range talks {
		files, err := claudeFilesSince(talk, from)
		if err != nil {
			return out, false, err
		}
		for _, file := range files {
			err := r.log(file, claudeCommands(file), func(l commandLog) {
				out.Command, ok = l.tasks[p.id]
				isWaited = isWaited || l.waitsSince(from, p.started)
			})
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return out, false, err
			}
			if ok {
				out.BySubagent = file.subagent
				return out, true, nil
			}
		}
	}
	if isWaited {
		return out, false, nil
	}
	out.Command, out.NameOnly = programOf(p.pid), true
	return out, true, nil
}

// claudeFilesSince are a conversation and those of its subagents that wrote something since then,
// the latest first. A call can wait long for a permission before its command starts.
func claudeFilesSince(talk File, since time.Time) ([]File, error) {
	folder := claudeAgents(talk)
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("conversations of subagents: %w", err)
	}
	type agentFile struct {
		File
		at time.Time
	}
	var agents []agentFile
	for _, entry := range entries {
		id, isTalk := strings.CutSuffix(strings.TrimPrefix(entry.Name(), "agent-"), ".jsonl")
		info, err := entry.Info()
		if isTalk && err == nil && info.Mode().IsRegular() && !info.ModTime().Before(since) {
			agents = append(agents, agentFile{File{ID: id, Path: filepath.Join(folder, entry.Name()), Format: talk.Format, subagent: true}, info.ModTime()})
		}
	}
	slices.SortFunc(agents, func(a, b agentFile) int { return b.at.Compare(a.at) })
	files := []File{talk}
	for _, agent := range agents {
		files = append(files, agent.File)
	}
	return files, nil
}
