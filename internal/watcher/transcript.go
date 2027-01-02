package watcher

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
)

// facts is what the watcher needs from one transcript. Transcripts grow to many megabytes
// and change every few seconds while an agent works, so each line is read once.
type facts struct {
	// offset is the end of the last whole line that was read.
	offset int64
	size   int64
	mtime  time.Time
	inode  uint64

	activity time.Time // of the last message of the user or the agent
	spoke    time.Time // of the last line of the agent
	stopped  bool      // the user stopped it, and the agent has not answered since
	asked    time.Time // of the last line of the user, a tool's result among them
	asks     []askCall
	calls    []toolCall // of tools, that have no result yet
	last     string     // the last text the agent wrote to the user
	lastAt   time.Time  // of its line
	plan     planLook
	work     backgroundWork
	corrupt  bool // a whole line was not JSON
	subagent bool // the file is a subagent's own
}

// line holds the parts of a transcript line that any of the facts come from.
type line struct {
	Type          string          `json:"type"`
	Timestamp     string          `json:"timestamp"`
	IsSidechain   bool            `json:"isSidechain"`
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	Content       json.RawMessage `json:"content"`
	Message       struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment *struct {
		Type   string          `json:"type"`
		TaskID string          `json:"taskId"`
		Status string          `json:"status"`
		Prompt json.RawMessage `json:"prompt"`
	} `json:"attachment"`
	Payload struct {
		Type             string `json:"type"`
		LastAgentMessage string `json:"last_agent_message"`
	} `json:"payload"`
}

// apply folds one whole line in. What a subagent wrote counts in its own file only.
func (f *facts) apply(raw []byte) {
	var l line
	if err := json.Unmarshal(raw, &l); err != nil {
		var shape *json.UnmarshalTypeError
		if !errors.As(err, &shape) {
			f.corrupt = true
			return
		}
	}
	if l.IsSidechain && !f.subagent {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil {
		at = time.Time{}
	}
	if (l.Type == "user" || l.Type == "assistant") && at.After(f.activity) {
		f.activity = at
	}
	switch l.Type {
	case "assistant":
		f.spoke, f.stopped = latest(f.spoke, at), false
	case "user":
		f.asked = latest(f.asked, at)
		if !bytes.Contains(l.Message.Content, []byte(`"tool_result"`)) {
			f.calls = nil // the user said something else: what was open was given up
		}
		// A command such as /model writes such lines too, and only an answer shows a new turn.
		f.stopped = f.stopped || harness.ClaudeStopped(raw)
	}
	f.applyQuestions(l, at)
	f.applyMessage(l, at)
	f.work.apply(l, at)
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// read brings the facts of a transcript up to date. old can be nil. A file that was replaced
// or cut is read from the start.
func readFacts(path string, old *facts, subagent bool) (*facts, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	inode := inodeOf(info)
	if old != nil && old.inode == inode && old.size == info.Size() && old.mtime.Equal(info.ModTime()) {
		return old, nil
	}
	next := &facts{subagent: subagent}
	if old != nil && old.inode == inode && info.Size() > old.size {
		next = old.clone()
	}
	next.inode, next.size, next.mtime = inode, info.Size(), info.ModTime()
	if _, err := f.Seek(next.offset, io.SeekStart); err != nil {
		return nil, err
	}
	reader := bufio.NewReaderSize(f, 1<<16)
	for {
		raw, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return next, nil // a line still being written waits for the next read
		}
		if err != nil {
			return nil, err
		}
		next.offset += int64(len(raw))
		next.apply(raw)
	}
}

func inodeOf(info fs.FileInfo) uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return stat.Ino
	}
	return 0
}
