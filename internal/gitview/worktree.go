package gitview

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WorktreeOf is the root of the worktree that place is in, when it belongs to the same repository
// as own, and "" when not. isLinked says that it is not the main one. It reads the repository's own
// files and starts no git process, so the configuration of a foreign folder never runs.
//
// What was deleted within a linked worktree leaves that one. Else a place that is gone is in none:
// a removed worktree leaves no trace of having been one.
func WorktreeOf(own, place string) (root string, isLinked bool) {
	ownRoot := rootOf(own)
	common, _ := commonDir(ownRoot, ownRoot)
	if common == "" || !filepath.IsAbs(place) {
		return "", false
	}
	dir := filepath.Clean(place)
	isGone := false
	for {
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		isGone = true
		dir = filepath.Dir(dir)
	}
	root = rootOf(dir)
	found, isLinked := commonDir(root, ownRoot)
	if found != common || isGone && !isLinked {
		return "", false
	}
	return root, isLinked
}

// Worktree is one checkout of a repository.
type Worktree struct {
	Folder string `json:"folder"`
	// Branch is the start of the commit when none is checked out.
	Branch string `json:"branch"`
	Main   bool   `json:"main,omitempty"`
}

const maxWorktrees = 200

// Worktrees are those that git lists for the repository of dir and that are there, the main one
// first. There is none outside a repository.
func Worktrees(ctx context.Context, dir string) ([]Worktree, error) {
	if root, _ := WorktreeOf(dir, dir); root == "" {
		return nil, nil
	}
	raw, err := git(ctx, dir, nil, maxOutput, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var out []Worktree
	listed := 0
	for line := range strings.SplitSeq(string(raw), "\x00") {
		folder, ok := strings.CutPrefix(line, "worktree ")
		if !ok {
			continue
		}
		listed++
		// Only what belongs to the repository by its own files too.
		if root, isLinked := WorktreeOf(dir, folder); root != "" && root == resolved(folder) && len(out) < maxWorktrees {
			out = append(out, Worktree{Folder: root, Branch: Branch(root), Main: listed == 1 && !isLinked})
		}
	}
	return out, nil
}

// commonDir is the folder that all worktrees of the repository of root share, "" when there is
// none. A linked worktree counts only when the repository names it too: a .git file can say
// anything. isLinked says that it is one.
func commonDir(root, ownRoot string) (common string, isLinked bool) {
	if root == "" {
		return "", false
	}
	at := filepath.Join(root, ".git")
	info, err := os.Lstat(at)
	if err != nil {
		return "", false
	}
	// The session's own folder is trusted as it is: the user chose to work there.
	isOwnRoot := root == ownRoot
	if !info.Mode().IsRegular() {
		if info, err = os.Stat(at); err != nil || !info.IsDir() || !isOwnRoot && !isPlainDir(at) {
			return "", false
		}
		return resolved(at), false
	}
	gitDir := pointedAt(at, "gitdir: ", root)
	if gitDir == "" {
		return "", false
	}
	common = pointedAt(filepath.Join(gitDir, "commondir"), "", gitDir)
	if common == "" { // a repository that is kept elsewhere, or a submodule
		if isOwnRoot {
			return gitDir, false
		}
		return "", false
	}
	back := pointedAt(filepath.Join(gitDir, "gitdir"), "", gitDir)
	if filepath.Dir(gitDir) != filepath.Join(common, "worktrees") || back != resolved(at) {
		return "", false
	}
	return common, true
}

func isPlainDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// pointedAt is the path that the first line of a file names after the prefix, seen from base and
// with its links resolved, "" when there is none.
func pointedAt(file, prefix, base string) string {
	line, err := firstLine(file)
	path, ok := strings.CutPrefix(line, prefix)
	if err != nil || !ok || path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	return resolved(path)
}

func resolved(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	return real
}
