package chat

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	// maxPlanFile is the longest plan that is shown.
	maxPlanFile = 256 << 10
	// maxPlanSearch is how far from its end a conversation is searched for the name of its plan's
	// file. Claude names it again after each compaction.
	maxPlanSearch = 64 << 20
	// maxAnswerSearch bounds what is searched for an answer, and for the request before it.
	maxAnswerSearch = 4 << 20

	searchChunk = 1 << 20
)

// claudePlanLine is what a line of a Claude transcript says about plans.
type claudePlanLine struct {
	// file is where Claude writes the plan. It says so when plan mode starts and when it ends.
	file string
	// left says that plan mode ended.
	left bool
	at   string
	// refused says that the user said no to something, which ends the request before it.
	refused bool
	// asks are the calls that ask for the approval of a plan.
	asks []string
	// said has the user's words for each call that they answered with some.
	said map[string]string
}

// readClaudePlanLine leaves out what is a subagent's.
func readClaudePlanLine(raw []byte) (out claudePlanLine) {
	if !bytes.Contains(raw, []byte("plan_mode")) && !bytes.Contains(raw, []byte("ExitPlanMode")) && !bytes.Contains(raw, []byte(claudeRefused)) {
		return out
	}
	var l struct {
		claudeLine
		Attachment struct {
			Type         string `json:"type"`
			IsSubAgent   bool   `json:"isSubAgent"`
			PlanFilePath string `json:"planFilePath"`
		} `json:"attachment"`
	}
	if json.Unmarshal(raw, &l) != nil || l.IsSidechain {
		return out
	}
	out.at = l.Timestamp
	switch l.Type {
	case "attachment":
		if a := l.Attachment; !a.IsSubAgent && (a.Type == "plan_mode" || a.Type == "plan_mode_exit") {
			out.file, out.left = a.PlanFilePath, a.Type == "plan_mode_exit"
		}
	case "assistant":
		for _, b := range claudeBlocks(l.Message.Content) {
			if b.Type == "tool_use" && b.Name == "ExitPlanMode" {
				out.asks = append(out.asks, b.ID)
			}
		}
	case "user":
		for _, b := range claudeBlocks(l.Message.Content) {
			if b.Type != "tool_result" || !b.IsError || !slices.ContainsFunc(claudeBlocks(b.Content), func(c claudeBlock) bool { return strings.HasPrefix(c.Text, claudeRefused) }) {
				continue
			}
			out.refused = true
			if words := claudeInstead(b); words != "" {
				if out.said == nil {
					out.said = map[string]string{}
				}
				out.said[b.ToolUseID] = words
			}
		}
	}
	return out
}

// claudeProposed reads the plan from the file that the conversation names: the call that asks for
// its approval can be missing there until the user has answered.
func claudeProposed(file File) (Proposal, error) {
	var (
		name string
		asks = int64(-1) // the last line that ended a request or started plan mode
	)
	err := linesBack(file.Path, func(offset int64, raw []byte) bool {
		l := readClaudePlanLine(raw)
		if asks < 0 && (l.refused || l.file != "") {
			asks = offset
		}
		name = l.file
		return name == ""
	})
	if err != nil || name == "" {
		return Proposal{}, err
	}
	text, err := readPlanFile(claudePlans(file.Path), name)
	if err != nil || strings.TrimSpace(text) == "" {
		return Proposal{}, err
	}
	return Proposal{ID: fmt.Sprintf("%s~%d~%x", file.ID, asks, sha256.Sum256([]byte(name+"\x00"+text))), Text: text, File: name}, nil
}

// claudeAnswerTo goes by the last request in the conversation. The call of a newer one can be missing.
func claudeAnswerTo(file File, plan Proposal) (PlanAnswer, error) {
	var (
		call     string
		answered string // when
		again    bool   // plan mode went on, or started anew, after that
	)
	err := linesBack(file.Path, func(_ int64, raw []byte) bool {
		l := readClaudePlanLine(raw)
		if l.left {
			answered = l.at
			return false
		}
		again = again || l.file != ""
		if len(l.asks) > 0 {
			call = l.asks[len(l.asks)-1]
		}
		return call == ""
	})
	if err != nil {
		return PlanAnswerUnknown, err
	}
	if call != "" {
		again = false
		err := linesBack(file.Path, func(_ int64, raw []byte) bool {
			if bytes.Contains(raw, []byte(call)) {
				if answered = claudeResultAt(raw, call); answered != "" {
					return false
				}
			}
			l := readClaudePlanLine(raw)
			again = again || l.file != ""
			return !slices.Contains(l.asks, call)
		})
		if err != nil {
			return PlanAnswerUnknown, err
		}
	}
	if answered == "" {
		return PlanOpen, nil
	}
	at, err := time.Parse(time.RFC3339, answered)
	if err != nil {
		return PlanAnswerUnknown, nil
	}
	info, err := os.Lstat(plan.File)
	switch {
	case err != nil:
		return PlanAnswerUnknown, fmt.Errorf("chat: plan: %w", err)
	case info.ModTime().After(at):
		return PlanOpen, nil // the answer was to another text
	case again:
		return PlanAnswerUnknown, nil
	default:
		return PlanAnswered, nil
	}
}

// claudeResultAt is when a line gave the result of the call, "" when it does not.
func claudeResultAt(raw []byte, call string) string {
	var l claudeLine
	if json.Unmarshal(raw, &l) != nil || l.Type != "user" {
		return ""
	}
	if !slices.ContainsFunc(claudeBlocks(l.Message.Content), func(b claudeBlock) bool { return b.Type == "tool_result" && b.ToolUseID == call }) {
		return ""
	}
	return cmp.Or(l.Timestamp, "unknown")
}

// claudePlans is the folder for plans of the Claude that has this transcript, which is in
// projects/<directory>/ beside it.
func claudePlans(transcript string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(transcript))), "plans")
}

// readPlanFile reads a regular file right in the folder, "" when it is anything else.
func readPlanFile(folder, name string) (string, error) {
	if filepath.Dir(name) != folder {
		return "", nil
	}
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ELOOP) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("chat: plan: %w", err)
	}
	defer f.Close()
	return readText(f)
}

func claudeSentBack(file File, offset int64, words string) (bool, error) {
	f, err := os.Open(file.Path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	from := max(0, offset-maxAnswerSearch)
	raw, err := io.ReadAll(io.NewSectionReader(f, from, offset-from+maxAnswerSearch))
	if err != nil {
		return false, err
	}
	var asks []string
	for line := range bytes.Lines(raw) {
		l := readClaudePlanLine(line)
		asks = append(asks, l.asks...)
		if from >= offset {
			for call, said := range l.said {
				if slices.Contains(asks, call) && slices.Equal(strings.Fields(said), strings.Fields(words)) {
					return true, nil
				}
			}
		}
		from += int64(len(line))
	}
	return false, nil
}

// linesBack gives the whole lines of a file from the last one on, until next returns false.
func linesBack(path string, next func(offset int64, line []byte) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	return linesBefore(f, info.Size(), next)
}

// linesBefore is linesBack for what stands before end, as far as maxPlanSearch from there.
func linesBefore(f io.ReaderAt, end int64, next func(offset int64, line []byte) bool) error {
	var (
		start = end
		stop  = max(0, start-maxPlanSearch)
		buf   []byte // from start on, up to the line that was given last
		whole bool   // buf ends with a line's end
	)
	for start > stop {
		chunk := make([]byte, min(searchChunk, start-stop), min(searchChunk, start-stop)+int64(len(buf)))
		start -= int64(len(chunk))
		if _, err := f.ReadAt(chunk, start); err != nil {
			return err
		}
		buf = append(chunk, buf...)
		if !whole { // the last line can be half written
			end := bytes.LastIndexByte(buf, '\n') + 1
			buf, whole = buf[:end], end > 0
		}
		for len(buf) > 0 {
			from := bytes.LastIndexByte(buf[:len(buf)-1], '\n') + 1
			if from == 0 && start > 0 {
				break
			}
			if !next(start+int64(from), buf[from:]) {
				return nil
			}
			buf = buf[:from]
		}
	}
	return nil
}
