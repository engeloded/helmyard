package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/store"
)

// maxTranscripts bounds how many files are listed: the oldest are left out.
var maxTranscripts = 20000

// TranscriptFile is the file of one conversation, whoever started that.
type TranscriptFile struct {
	ID, Path string
	Size     int64
	Written  time.Time
}

// Transcripts lists the conversations that the agent keeps in its folder, the last written first.
// It reads none of them, and follows no link in there.
func Transcripts(h store.Harness, dir string) ([]TranscriptFile, error) {
	var out []TranscriptFile
	var err error
	switch h {
	case store.HarnessClaude:
		err = listTranscripts(claudeProjects(dir), 1, claudeFileID, &out)
	case store.HarnessCodex:
		if err = listTranscripts(codexSessions(dir), 3, codexFileID, &out); err == nil {
			out = lastRollouts(out)
		}
	default:
		return nil, fmt.Errorf("harness: %q keeps no conversations", h)
	}
	if err != nil {
		return nil, fmt.Errorf("harness: list conversations: %w", err)
	}
	slices.SortStableFunc(out, func(a, b TranscriptFile) int { return b.Written.Compare(a.Written) })
	return out[:min(len(out), maxTranscripts)], nil
}

// listTranscripts adds the files that are depth folders below dir.
func listTranscripts(dir string, depth int, idOf func(name string) string, out *[]TranscriptFile) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if depth > 0 {
			if entry.IsDir() {
				// A folder of somebody else hides only what is in it.
				if err := listTranscripts(path, depth-1, idOf, out); err != nil && !errors.Is(err, fs.ErrPermission) {
					return err
				}
			}
			continue
		}
		id := idOf(entry.Name())
		if id == "" || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		*out = append(*out, TranscriptFile{ID: id, Path: path, Size: info.Size(), Written: info.ModTime()})
	}
	return nil
}

// ConversationID reports whether the text is an id as the agents write them. Nothing else may
// become part of a path or of a command line.
func ConversationID(text string) bool {
	id, err := uuid.Parse(text)
	return err == nil && id.String() == text
}

func claudeFileID(name string) string {
	if id, ok := strings.CutSuffix(name, ".jsonl"); ok && ConversationID(id) {
		return id
	}
	return ""
}

func codexFileID(name string) string {
	if id, _ := CodexRolloutName(name); ConversationID(id) {
		return id
	}
	return ""
}

// lastRollouts keeps one file of each conversation: the last of its parts, as CodexRollout does.
func lastRollouts(files []TranscriptFile) []TranscriptFile {
	last := map[string]int{}
	var out []TranscriptFile
	for _, f := range files {
		i, seen := last[f.ID]
		if !seen {
			last[f.ID] = len(out)
			out = append(out, f)
		} else if filepath.Base(f.Path) > filepath.Base(out[i].Path) {
			out[i] = f
		}
	}
	return out
}

var notInProject = regexp.MustCompile(`[^A-Za-z0-9]`)

// ClaudeProject is the name that Claude gives the folder of a project, but for very long ones.
func ClaudeProject(cwd string) string { return notInProject.ReplaceAllString(cwd, "-") }

// CodexIndex is the file in which Codex keeps the names of its conversations.
func CodexIndex(dir string) string { return filepath.Join(dir, "session_index.jsonl") }
