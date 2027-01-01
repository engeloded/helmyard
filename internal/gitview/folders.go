package gitview

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

const maxFolders = 20

// Folders are the roots of the git worktrees that the places are in, in the same order.
func Folders(places []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, place := range places {
		if place = filepath.Clean(place); seen[place] || !filepath.IsAbs(place) {
			continue
		}
		seen[place] = true
		if root := rootOf(place); root != "" && !slices.Contains(out, root) {
			if out = append(out, root); len(out) == maxFolders {
				break
			}
		}
	}
	return out
}

// MainPlace is the place in the main checkout that stands where dir stands in a linked worktree, ""
// when dir is in none. A folder that is gone counts as in the worktree around it. Like WorktreeOf it
// reads the repository's own files and starts no git process.
func MainPlace(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	dir, rest := RealPath(dir)
	root := rootOf(dir)
	common, isLinked := commonDir(root, root)
	// A repository that is kept elsewhere has no main checkout to name.
	if !isLinked || filepath.Base(common) != ".git" {
		return ""
	}
	below, err := filepath.Rel(root, dir)
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(common), below, rest)
}

// RealPath is the part of a full path that is there, with its links resolved, and the rest that is gone.
func RealPath(path string) (there, gone string) {
	path = filepath.Clean(path)
	for {
		if real := resolved(path); real != "" {
			return real, gone
		}
		up := filepath.Dir(path)
		if up == path {
			return path, gone
		}
		path, gone = up, filepath.Join(filepath.Base(path), gone)
	}
}

// rootOf goes up from a folder that is still there to the one with the .git, if they are the
// user's own.
func rootOf(dir string) string {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	for {
		if info, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			own, err := os.Stat(dir)
			if err == nil && isOwn(info) && isOwn(own) {
				return dir
			}
			return ""
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

func isOwn(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
