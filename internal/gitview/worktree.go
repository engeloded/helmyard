package gitview

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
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

// maxWorktrees bounds the list. A test sets its own.
var maxWorktrees = 200

// Worktrees are those that git lists for the repository of dir and that are there, the main one
// first and then the one that was worked in last. keep, if it is one of them, is not lost to the
// bound of the list. There is none outside a repository.
func Worktrees(ctx context.Context, dir, keep string) ([]Worktree, error) {
	own, ownLinked := WorktreeOf(dir, dir)
	if own == "" {
		return nil, nil
	}
	// Without -z, which git before 2.36 does not know. A folder with a line break in its name then
	// reads as something else, which is not taken for a worktree unless it is one.
	raw, err := git(ctx, dir, nil, maxOutput, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var out []Worktree
	listed, hasOwn := 0, false
	seen := map[string]bool{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		folder, ok := strings.CutPrefix(line, "worktree ")
		if !ok {
			continue
		}
		listed++
		// Only what belongs to the repository by its own files too.
		if root, isLinked := WorktreeOf(dir, folder); root != "" && root == resolved(folder) && !seen[root] {
			seen[root], hasOwn = true, hasOwn || root == own
			out = append(out, Worktree{Folder: root, Branch: Branch(root), Main: listed == 1 && !isLinked})
		}
	}
	// Of a repository that is kept elsewhere git names that place, not the main checkout.
	if !hasOwn && !ownLinked {
		out = append(out, Worktree{Folder: own, Branch: Branch(own), Main: true})
	}
	at := make(map[string]time.Time, len(out))
	for _, tree := range out {
		at[tree.Folder] = workedIn(tree.Folder)
	}
	rank := func(tree Worktree) int {
		if tree.Main {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b Worktree) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), at[b.Folder].Compare(at[a.Folder]))
	})
	if len(out) > maxWorktrees {
		kept := slices.IndexFunc(out[maxWorktrees:], func(tree Worktree) bool { return tree.Folder == keep })
		if kept >= 0 {
			out[maxWorktrees-1] = out[maxWorktrees+kept]
		}
		out = out[:maxWorktrees]
	}
	return out, nil
}

// workedIn is when git last wrote something of the worktree's own: staging, a commit or a change of
// branch. It only looks at a few times of files, so a change that git was not told of does not count.
func workedIn(root string) (at time.Time) {
	gitDir := filepath.Join(root, ".git")
	if info, err := os.Lstat(gitDir); err == nil && info.Mode().IsRegular() {
		gitDir = pointedAt(gitDir, "gitdir: ", root)
	}
	for _, name := range []string{"index", "HEAD", filepath.Join("logs", "HEAD")} {
		if info, err := os.Stat(filepath.Join(gitDir, name)); err == nil && info.ModTime().After(at) {
			at = info.ModTime()
		}
	}
	return at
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
