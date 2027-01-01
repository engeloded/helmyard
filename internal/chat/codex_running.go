package chat

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"hash/maphash"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/procfs"
)

// The variables that Codex starts each command with. Nothing else of an environment is kept.
const (
	codexThread = "CODEX_THREAD_ID"
	codexCall   = "CODEX_TOOL_CALL_ID"
)

// codexCallOf goes by what Codex tells each command. Its helpers and MCP servers get none of it,
// but for a Codex that was itself started by one: then all of them have the same.
func codexCallOf(pane int) (func(int) (commandCall, bool), error) {
	outer, _ := codexCallAt(pane)
	return func(pid int) (commandCall, bool) {
		call, ok := codexCallAt(pid)
		return call, ok && call != outer
	}, nil
}

func codexCallAt(pid int) (commandCall, bool) {
	told, err := procfs.Variables(pid, codexThread, codexCall)
	if err != nil {
		return commandCall{}, false // it has ended, or is somebody else's
	}
	call := commandCall{id: told[codexCall], talk: told[codexThread]}
	return call, claudeAgentID.MatchString(call.id) && claudeAgentID.MatchString(call.talk)
}

const (
	// maxSaid bounds the commands of a conversation that are remembered, and maxSaidIn the calls of one.
	maxSaid   = 100_000
	maxSaidIn = 4
)

var commandSeed = maphash.MakeSeed()

func (l commandLog) say(command string, in saidIn) {
	if len(l.said) >= maxSaid {
		clear(l.said)
	}
	key := maphash.String(commandSeed, command)
	calls := append(l.said[key], in)
	l.said[key] = calls[max(0, len(calls)-maxSaidIn):]
}

// codexCommandWords stand in the lines that say something about commands.
var codexCommandWords = [][]byte{[]byte(`"custom_tool_call"`), []byte(`"function_call"`), []byte(`_call_output"`), []byte(`"CommandExecution"`), []byte(`"task_started"`), []byte(`"task_complete"`), []byte(`"turn_aborted"`)}

// codexCommands notes each command that the agent wrote out, and which calls it waits for.
func codexCommands(l commandLog, raw []byte) commandLog {
	if !slices.ContainsFunc(codexCommandWords, func(word []byte) bool { return bytes.Contains(raw, word) }) {
		return l
	}
	var line struct {
		Timestamp string `json:"timestamp"`
		Payload   struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Input     string `json:"input"`
			Arguments any    `json:"arguments"`
			Item      struct {
				Command []string `json:"command"`
			} `json:"item"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &line) != nil {
		return l
	}
	at := parseTime(line.Timestamp)
	if at == nil {
		return l
	}
	switch p := line.Payload; p.Type {
	case "custom_tool_call":
		l.waited[p.CallID] = waitedCall{at: *at}
		for command := range scriptTexts(p.Input) {
			l.say(command, saidIn{p.CallID, *at})
		}
	case "function_call":
		l.waited[p.CallID] = waitedCall{at: *at}
		var in struct {
			Cmd string `json:"cmd"`
		}
		if text, _ := p.Arguments.(string); json.Unmarshal([]byte(text), &in) == nil && in.Cmd != "" {
			l.say(in.Cmd, saidIn{p.CallID, *at})
		}
	case "item_completed":
		if n := len(p.Item.Command); n > 0 {
			l.say(p.Item.Command[n-1], saidIn{at: *at})
		}
	case "custom_tool_call_output", "function_call_output":
		delete(l.waited, p.CallID)
	case "task_started", "task_complete", "turn_aborted":
		clear(l.waited)
	}
	return l
}

// waitsFor says whether the agent waits for a command that is one of texts, and which of them the
// conversation has. The call that has it counts, or when none does, any that can have started it.
func (l commandLog) waitsFor(p commandProcess, from time.Time, texts []string) (said string, isWaited bool) {
	id := ""
	for _, text := range texts {
		calls, isSaid := l.said[maphash.String(commandSeed, text)]
		if !isSaid {
			continue
		}
		said = text
		for _, c := range calls {
			if c.call != "" && id != p.id && !c.at.After(p.started.Add(startDelay)) {
				id = c.call
			}
		}
		break
	}
	if id == "" {
		return said, l.waitsSince(from, p.started)
	}
	call, isWaited := l.waited[id]
	return said, isWaited && !call.at.Before(from)
}

// findCodexCommand goes by the thread that the process names. Codex writes a command down only when
// it has ended. Until then it shows as the agent wrote it in a call, and where that was put
// together, only the program's name does.
func findCodexCommand(r *Running, root File, p commandProcess) (out RunningCommand, ok bool, err error) {
	files, err := codexFiles(root, p.talk)
	if err != nil || len(files) == 0 {
		return out, false, err
	}
	from, texts := agentStart(p.pid), codexTexts(p.pid)
	for _, file := range files {
		isWaited := false
		err := r.log(file, codexCommands, func(l commandLog) {
			said := ""
			said, isWaited = l.waitsFor(p, from, texts)
			out.Command = cmp.Or(out.Command, said)
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return out, false, err
		}
		if isWaited {
			return out, false, nil
		}
		out.BySubagent = file.subagent
	}
	if out.Command == "" {
		out.Command, out.NameOnly = programOf(p.pid), true
	}
	return out, true, nil
}

// codexFiles are the files of the thread that a process names: the conversation, one that it goes on
// with, or a subagent. None for another thread: a server that several Codex share has the commands
// of all of them, and one alone ends its commands when it goes to another conversation.
func codexFiles(root File, thread string) (files []File, err error) {
	err = codexPartsOf(root.Path, func(path, conversation, part string) {
		if thread == conversation || thread == part || path == root.Path && thread == root.ID {
			files = append(files, File{ID: thread, Path: path, Format: root.Format})
		}
	})
	if err != nil || len(files) > 0 {
		return files, err
	}
	file, err := codexSubagentFile(root, thread)
	if errors.Is(err, ErrNoEntry) {
		return nil, nil
	}
	return []File{file}, err
}

// codexTexts are what the command of a process can be in the conversation, below the sandbox if
// there is one: what the shell was given, or the program with its arguments, which takes the place
// of a shell that has nothing else to do. They are only compared with the conversation.
func codexTexts(pid int) (texts []string) {
	look := func(pid int) bool {
		args, err := procfs.Args(pid)
		if err != nil || texts != nil {
			return false
		}
		program, err := procfs.Program(pid)
		if err != nil {
			return false
		}
		if strings.HasPrefix(program, "codex") || program == "bwrap" {
			return true
		}
		if len(args) == 3 && strings.HasPrefix(args[1], "-") && strings.HasSuffix(args[1], "c") {
			texts = append(texts, args[2])
		}
		texts = append(texts, strings.Join(args, " "))
		return false
	}
	if look(pid) {
		// Without it the name of the program shows.
		_ = procfs.Walk(pid, look)
	}
	return texts
}

// scriptTexts gives the texts that are written out in a JavaScript program, which is how Codex
// calls its tools. One with something put into it is left out.
func scriptTexts(script string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for i := 0; i < len(script); {
			rest := script[i:]
			switch {
			case strings.HasPrefix(rest, "//"):
				i += skipTo(rest, "\n")
			case strings.HasPrefix(rest, "/*"):
				i += skipTo(rest, "*/")
			case strings.IndexByte("\"'`", rest[0]) >= 0:
				text, size, isWhole := scriptText(rest)
				if isWhole && !yield(text) {
					return
				}
				i += size
			default:
				i++
			}
		}
	}
}

func skipTo(text, end string) int {
	if at := strings.Index(text, end); at >= 0 {
		return at + len(end)
	}
	return len(text)
}

var scriptEscapes = map[byte]string{'n': "\n", 't': "\t", 'r': "\r", 'b': "\b", 'f': "\f", 'v': "\v", '0': "\x00", '\n': ""}

// scriptText reads the text that starts with a quote, and how long it is with both of them. It is
// not whole when something is put into it, or when it was no text but, say, part of a pattern.
func scriptText(from string) (text string, size int, isWhole bool) {
	var out strings.Builder
	quote := from[0]
	isWhole = true
	for i := 1; i < len(from); i++ {
		switch c := from[i]; {
		case c == quote:
			return out.String(), i + 1, isWhole
		case c == '\n' && quote != '`':
			return "", 1, false
		case c == '$' && quote == '`' && strings.HasPrefix(from[i+1:], "{"):
			isWhole = false
			i += putIn(from[i:]) - 1
		case c != '\\':
			out.WriteByte(c)
		case i+1 == len(from):
			return "", 1, false
		default:
			i++
			digits := map[byte]int{'x': 2, 'u': 4}[from[i]]
			if digits > 0 && i+digits < len(from) {
				if code, err := strconv.ParseUint(from[i+1:i+1+digits], 16, 31); err == nil && utf8.ValidRune(rune(code)) {
					out.WriteRune(rune(code))
					i += digits
					continue
				}
			}
			if escaped, known := scriptEscapes[from[i]]; known {
				out.WriteString(escaped)
			} else {
				out.WriteByte(from[i])
			}
		}
	}
	return "", len(from), false // looked at once, however many there are
}

// putIn is how long the "${…}" is that a text starts with.
func putIn(from string) int {
	depth := 0
	for i := 1; i < len(from); i++ {
		switch from[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i + 1
			}
		case '"', '\'', '`':
			_, size, _ := scriptText(from[i:])
			i += size - 1
		}
	}
	return len(from)
}
