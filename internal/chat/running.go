package chat

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
)

// RunningCommand is a command that goes on while its agent does something else, or nothing.
type RunningCommand struct {
	// ID is the agent's own for the call or the task.
	ID string `json:"id"`
	// Command is what a conversation says of it, or only the name of the program where none does.
	Command string `json:"command"`
	// NameOnly says that Command is no more than such a name.
	NameOnly  bool      `json:"name_only,omitempty"`
	StartedAt time.Time `json:"started_at"`
	// BySubagent says that not the main agent started it.
	BySubagent bool `json:"by_subagent,omitempty"`
	// Output is the last part of what it wrote so far.
	Output string `json:"output,omitempty"`
	// NotText says that it wrote something else.
	NotText bool `json:"not_text,omitempty"`
	// OutputWith names the agent that keeps the output to itself until the command ends.
	OutputWith string `json:"output_with,omitempty"`
}

const (
	// longRunning is how long a command runs before it is listed, so that none only flickers by.
	longRunning = 10 * time.Second
	maxRunning  = 50
	// startPrecision is how exactly the system tells when a process started.
	startPrecision = 10 * time.Millisecond
)

// commandReader is what differs between the agents.
type commandReader struct {
	// callOf names the call that a process below the agent was started for, false when it is none
	// of a command, such as a helper of the agent. pane is the process of the terminal.
	callOf func(pane int) (func(pid int) (commandCall, bool), error)
	// find looks for the call in the conversations that the agent has had, whichever it is in now.
	// It returns false while the agent waits for the command, and for one of another agent.
	find func(r *Running, root File, p commandProcess) (RunningCommand, bool, error)
	// output is what the command wrote, nil when the agent does not let anybody see it.
	output func(p commandProcess) (*os.File, error)
	// name is that of the agent, for a reader without output.
	name string
}

var commandReaders = map[harness.TranscriptFormat]commandReader{
	harness.TranscriptFormatClaude: {callOf: claudeCallOf, find: findClaudeCommand, output: claudeOutput},
	harness.TranscriptFormatCodex:  {callOf: codexCallOf, find: findCodexCommand, name: "Codex"},
}

// commandCall is what a process shows about the call that it was started for.
type commandCall struct {
	id string
	// talk is the conversation in which it was made, "" when the process does not say.
	talk string
}

type commandProcess struct {
	commandCall
	pid     int
	ticks   uint64 // when it started, for the order
	started time.Time
}

// inOrder puts the oldest first. Two that started at once keep their places from look to look.
func inOrder(a, b commandProcess) int {
	return cmp.Or(cmp.Compare(a.ticks, b.ticks), cmp.Compare(a.pid, b.pid))
}

// commandLog is what one conversation says about commands.
type commandLog struct {
	// waited are the calls that the agent has no answer to yet.
	waited map[string]waitedCall
	tasks  map[string]string // the commands that went to the background
	// said has for each command, as its hash, the latest calls that it stands in.
	said map[uint64][]saidIn
}

type waitedCall struct {
	at      time.Time
	command string
}

type saidIn struct {
	call string // "" where it stands in no call
	at   time.Time
}

// startDelay is how much earlier than its call a command can seem to start.
const startDelay = time.Second

// agentStart is since when the agent of a command runs. What it asked for before has nobody who waits.
func agentStart(pid int) time.Time {
	command, err := procfs.ReadStat(pid)
	if err != nil {
		return time.Time{}
	}
	agent, err := procfs.ReadStat(command.Parent)
	if err != nil {
		return time.Time{}
	}
	started, _ := agent.StartedAt()
	return started
}

// waitsSince says that the agent waits for the answer to a call which can have started a process.
func (l commandLog) waitsSince(from, started time.Time) bool {
	for _, call := range l.waited {
		if !call.at.Before(from) && !call.at.After(started.Add(startDelay)) {
			return true
		}
	}
	return false
}

// Running lists the commands of sessions. It remembers how far it has read.
type Running struct {
	logs follower[commandLog]
	// now is the clock, nil for the real one.
	now func() time.Time
}

// List has the commands that run below the process of a terminal, the oldest first. root is the
// conversation that the agent is in now. The same rule holds for every agent: a command is listed
// when its call has been answered while it goes on, and it has run for longRunning. Only what runs
// now is ever looked at, so nothing has to be known of an end, a restart or a resume.
func (r *Running) List(root File, pane int, withOutput bool) ([]RunningCommand, error) {
	reader, ok := commandReaders[root.Format]
	if !ok {
		return nil, nil
	}
	now := time.Now
	if r.now != nil {
		now = r.now
	}
	processes, err := r.below(reader, pane, now, longRunning)
	if err != nil {
		return nil, err
	}
	var list []RunningCommand
	for _, p := range processes {
		if len(list) == maxRunning {
			break
		}
		command, ok, err := reader.find(r, root, p)
		if err != nil {
			return nil, fmt.Errorf("chat: running commands: %w", err)
		}
		if !ok {
			continue
		}
		command.ID, command.StartedAt, command.OutputWith = p.id, p.started, reader.name
		command.Command, _ = head(command.Command, maxOutput)
		if withOutput && reader.output != nil {
			if command.Output, command.NotText, err = endOf(reader.output(p)); err != nil {
				return nil, fmt.Errorf("chat: output of a running command: %w", err)
			}
		}
		list = append(list, command)
	}
	return list, nil
}

// Left reports that any command runs that List would show, however short it has run.
func (r *Running) Left(root File, pane int) (bool, error) {
	reader, ok := commandReaders[root.Format]
	if !ok {
		return false, nil
	}
	processes, err := r.below(reader, pane, time.Now, 0)
	if err != nil {
		return false, err
	}
	for _, p := range processes {
		if _, ok, err := reader.find(r, root, p); err != nil {
			return false, fmt.Errorf("chat: running commands: %w", err)
		} else if ok {
			return true, nil
		}
	}
	return false, nil
}

// below are the processes under the pane that were started for a command and have run for at least
// that long, the oldest first.
func (r *Running) below(reader commandReader, pane int, now func() time.Time, atLeast time.Duration) ([]commandProcess, error) {
	var processes []commandProcess
	callOf, err := reader.callOf(pane)
	if err != nil {
		return nil, fmt.Errorf("chat: running commands: %w", err)
	}
	err = procfs.Walk(pane, func(pid int) bool {
		call, ok := callOf(pid)
		if !ok {
			return true
		}
		stat, err := procfs.ReadStat(pid)
		if err != nil || stat.Ended {
			return false // it has ended
		}
		started, err := stat.StartedAt()
		// A start is not known to the moment, so one just now can seem to be ahead of the clock.
		if err == nil && (atLeast == 0 || now().Sub(started) >= atLeast) {
			// The clock is read anew each time, so no start is known better than this.
			started = started.Round(startPrecision).UTC()
			processes = append(processes, commandProcess{commandCall: call, pid: pid, ticks: stat.Start, started: started})
		}
		return false // whatever is below is of the same command
	})
	if err != nil {
		return nil, fmt.Errorf("chat: running commands: %w", err)
	}
	slices.SortFunc(processes, inOrder)
	return processes, nil
}

// log shows what a conversation says by now. All that was written counts: a command goes on when
// the user takes back the message that led to it. next takes over what one more line says.
func (r *Running) log(file File, next func(commandLog, []byte) commandLog, look func(commandLog)) error {
	file.written = true
	first := func() commandLog {
		return commandLog{waited: map[string]waitedCall{}, tasks: map[string]string{}, said: map[uint64][]saidIn{}}
	}
	return r.logs.read(file, first, next, look)
}

// endOf reads the last part of an output, and says when it is no text.
func endOf(f *os.File, err error) (string, bool, error) {
	if f == nil || err != nil {
		return "", false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", false, err
	}
	// One byte more tells whether something is before it.
	raw, err := io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-maxOutput-1), maxOutput+1))
	if err != nil {
		return "", false, err
	}
	if slices.Contains(raw, 0) {
		return "", true, nil
	}
	text, _ := tail(string(raw), maxOutput)
	return strings.TrimRight(strings.ToValidUTF8(text, "\uFFFD"), "\r\n"), false, nil
}

// wrappers are the programs around a command that say nothing about it.
var wrappers = []string{"bash", "sh", "dash", "zsh", "fish", "bwrap", "codex", "codex-linux-sandbox", "env", "timeout"}

// programOf names what a command runs, without its arguments: those can hold a secret.
func programOf(pid int) string {
	name := ""
	look := func(pid int) bool {
		program, err := procfs.Program(pid)
		if err != nil {
			return false
		}
		if name == "" || slices.Contains(wrappers, name) {
			name = program
		}
		return slices.Contains(wrappers, name)
	}
	if look(pid) {
		// What cannot be looked at has no name.
		_ = procfs.Walk(pid, look)
	}
	return cmp.Or(name, "A command")
}
