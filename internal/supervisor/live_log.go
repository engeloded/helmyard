package supervisor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// findLiveLog is where the agent writes its text as it goes, nil when it does not, or reports it.
func findLiveLog(h store.Harness, dir string, panePID int, path string) (*chat.LiveLog, error) {
	if h != store.HarnessCodex {
		return nil, nil
	}
	// It is compared with the files that processes have open.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("supervisor: live log of Codex: %w", err)
	}
	return codexLiveLog(panePID, dir, path)
}

// codexLiveLog finds the log in which the Codex under the pane that writes the conversation at path
// has its text piece by piece, nil when there is none for sure. The terminal has the log, and
// the conversation is open there or in its app-server.
func codexLiveLog(panePID int, dir, path string) (*chat.LiveLog, error) {
	logRoot, root := harness.CodexLiveLogRoot(dir), filepath.Join(dir, "sessions")+string(filepath.Separator)
	tree, err := procfs.Tree(panePID)
	if err != nil {
		return nil, err
	}
	if len(tree) > maxLiveLogTree {
		return nil, errors.New("supervisor: process tree too large")
	}
	var (
		logs          []harness.OpenFile
		conversations []string
	)
	files, err := harness.WrittenBy(tree)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		switch {
		case filepath.Dir(file.Path) == logRoot:
			logs = append(logs, file)
		case strings.HasSuffix(file.Path, ".jsonl") && strings.HasPrefix(file.Path, root) && !slices.Contains(conversations, file.Path):
			conversations = append(conversations, file.Path)
		}
	}
	own := slices.Index(conversations, path)
	if own < 0 || len(logs) != 1 {
		return nil, nil
	}
	info, err := os.Stat(logs[0].Link)
	if err != nil {
		return nil, fmt.Errorf("supervisor: live log of Codex: %w", err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() {
		return nil, nil
	}
	return &chat.LiveLog{Name: filepath.Base(logs[0].Path), Path: logs[0].Link, Inode: st.Ino, Others: slices.Delete(conversations, own, own+1)}, nil
}

// maxLiveLogTree bounds the processes that are looked at for a log.
const maxLiveLogTree = 256
