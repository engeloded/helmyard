package chat

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/gitview"
	"github.com/engeloded/sessionbay/internal/guard"
	runtime "github.com/engeloded/sessionbay/internal/harness"
)

const (
	// StartPlan is what the user says to have the agent begin with its plan, and OnPlan how a
	// comment on it begins. They are the words of Claude Code's own pane.
	StartPlan = "Start the plan"
	OnPlan    = "On the plan: "

	// sideFileAge is how long nobody has to ask for the file beside a conversation before it is
	// looked for anew.
	sideFileAge = 10 * time.Minute
)

// SideFile is the text file that an agent has put beside the conversation, for the user to read:
// a plan, mostly.
type SideFile struct {
	// Version is another one for each text, "" when there is no file.
	Version string `json:"version"`
	Name    string `json:"name,omitempty"`
	Title   string `json:"title,omitempty"`
	Text    string `json:"text,omitempty"`
	// Markdown says that the text is written in it.
	Markdown bool `json:"markdown,omitempty"`
	// Plan says that it is a plan.
	Plan bool `json:"plan,omitempty"`
	// Waiting says that the user has not told the agent to begin with the plan.
	Waiting bool `json:"waiting,omitempty"`
}

// beside is what a conversation says about the file beside it.
type beside struct {
	folder string // the file has to be in it
	name   string // from there, or absolute
	plan   bool
	// waiting is as in SideFile.
	waiting bool
	cwd     string
	// answered is when the user last had something to say to each plan but a comment.
	answered map[string]time.Time
}

// path is where the file is.
func (b beside) path() string {
	if filepath.IsAbs(b.name) {
		return filepath.Clean(b.name)
	}
	return filepath.Join(b.folder, b.name)
}

// besideReaders take over what one more line of a transcript says.
var besideReaders = map[runtime.TranscriptFormat]func(beside, []byte) beside{
	runtime.TranscriptFormatClaude: claudeBeside,
	runtime.TranscriptFormatCodex:  codexBeside,
}

// SideFiles finds the file beside each conversation. It remembers how far it has read, since a
// conversation can be hundreds of megabytes long and only grows.
type SideFiles struct{ besides follower[beside] }

// Read is the file beside the conversation as it is now, empty when there is none to show.
func (s *SideFiles) Read(file File) (SideFile, error) {
	at, err := s.find(file)
	if err != nil || at.name == "" {
		return SideFile{}, err
	}
	if isSecret(at.path()) {
		return SideFile{}, nil // as in the changes of a folder
	}
	text, written, err := readWithin(at.folder, at.name)
	if err != nil || strings.TrimSpace(text) == "" {
		return SideFile{}, err
	}
	name := filepath.Base(at.name)
	return SideFile{
		Version:  fmt.Sprintf("%x", sha256.Sum256([]byte(at.name+"\x00"+text))),
		Name:     name,
		Title:    cmp.Or(titleOf(text), name),
		Text:     text,
		Markdown: slices.Contains([]string{".md", ".markdown"}, strings.ToLower(filepath.Ext(name))),
		Plan:     at.plan,
		Waiting:  at.plan && at.waiting && written.After(at.answered[at.path()]),
	}, nil
}

// isSecret goes by the name of the file, and by that of the one that a link leads to.
func isSecret(path string) bool {
	target, err := filepath.EvalSymlinks(path)
	return gitview.IsSecret(path) || err == nil && gitview.IsSecret(target)
}

func (s *SideFiles) find(file File) (out beside, err error) {
	next := besideReaders[file.Format]
	if next == nil {
		return beside{}, nil
	}
	if err := s.besides.read(file, func() beside { return firstBeside(file) }, next, func(at beside) { out = at }); err != nil {
		return beside{}, fmt.Errorf("chat: file beside the conversation: %w", err)
	}
	return out, nil
}

// firstBeside is what is known before a line was read.
func firstBeside(file File) beside {
	if file.Format != runtime.TranscriptFormatClaude || file.ID != filepath.Base(file.ID) {
		return beside{}
	}
	return beside{folder: filepath.Join(claudePlans(file.Path), file.ID+"-drafts"), name: "plan-for-review.md", plan: true}
}

// linesFrom gives the whole lines between two offsets and returns where the first one begins that
// is not whole yet. A start within a line gives the rest of that line, which is no JSON. A line that
// next panics on is passed over.
func linesFrom(f io.ReaderAt, start, end int64, next func([]byte)) (int64, error) {
	var rest []byte
	for at := start; at < end; {
		chunk := make([]byte, min(searchChunk, end-at))
		if n, err := f.ReadAt(chunk, at); err != nil && (n < len(chunk) || !errors.Is(err, io.EOF)) {
			return start, err
		}
		at += int64(len(chunk))
		whole := bytes.LastIndexByte(chunk, '\n') + 1
		if whole == 0 {
			rest = append(rest, chunk...)
			continue
		}
		for line := range bytes.Lines(append(rest, chunk[:whole]...)) {
			_ = guard.Do("reading a line for the side panel", func() error { next(line); return nil })
			start += int64(len(line))
		}
		rest = chunk[whole:]
	}
	return start, nil
}

// readWithin reads a text file of a folder, "" when it is anything else, and says when it was
// written. No link leads out of the folder, which is no link itself.
func readWithin(folder, name string) (string, time.Time, error) {
	none := time.Time{}
	if filepath.IsAbs(name) {
		var err error
		if name, err = filepath.Rel(folder, name); err != nil {
			return "", none, nil
		}
	}
	if !filepath.IsLocal(name) {
		return "", none, nil
	}
	if info, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return "", none, nil
	} else if err != nil {
		return "", none, fmt.Errorf("chat: folder of the file beside: %w", err)
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return "", none, fmt.Errorf("chat: folder of the file beside: %w", err)
	}
	defer root.Close()
	// Whatever keeps the file from being read here, the user still has it in the terminal.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", none, nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", none, fmt.Errorf("chat: file beside: %w", err)
	}
	text, err := readText(f)
	if strings.ContainsRune(text, 0) {
		return "", none, err
	}
	return text, info.ModTime(), err
}

// readText reads a regular file of a size that can be shown, "" when it is anything else.
func readText(f *os.File) (string, error) {
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("chat: text file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxPlanFile+1))
	if err != nil {
		return "", fmt.Errorf("chat: text file: %w", err)
	}
	if len(raw) > maxPlanFile || !utf8.Valid(raw) {
		return "", nil
	}
	return string(raw), nil
}

var heading = regexp.MustCompile(`(?m)^#{1,3}[ \t]+(.+?)[ \t#]*$`)

// titleOf is the first heading of a text.
func titleOf(text string) string {
	if m := heading.FindStringSubmatch(text); m != nil {
		return shorten(m[1], 200)
	}
	return ""
}

func shorten(text string, most int) string {
	if runes := []rune(text); len(runes) > most {
		return string(runes[:most]) + "…"
	}
	return text
}
