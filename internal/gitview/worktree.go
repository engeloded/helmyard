package gitview

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Membership is how a folder stands to the repository of another one.
type Membership int

const (
	// ForeignFolder is not in that repository, or that cannot be told.
	ForeignFolder Membership = iota
	// SameRepository is in one of its worktrees.
	SameRepository
	// GoneFolder was in or beside it and is not there any more, such as a removed worktree.
	GoneFolder
)

// WorktreeOf is the root of the worktree that place is in, when it belongs to the same repository
// as own. It reads the repository's own files and starts no git process, so the configuration of a
// foreign folder never runs.
func WorktreeOf(own, place string) (root string, is Membership) {
	ownRoot := rootOf(own)
	common, _ := commonDir(ownRoot, ownRoot)
	if common == "" || !filepath.IsAbs(place) {
		return "", ForeignFolder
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
	switch {
	// What was deleted within a linked worktree leaves that one.
	case found == common && (!isGone || isLinked):
		return root, SameRepository
	case !isGone:
		return "", ForeignFolder
	}
	switch {
	// Within a repository it is that one's: within the main worktree of this one, or foreign.
	case root != "" && found == common:
		return "", GoneFolder
	case root == "" && isRemovedWorktree(dir, filepath.Clean(place), common):
		return "", GoneFolder
	}
	return "", ForeignFolder
}

// isRemovedWorktree tells whether place, which is gone from dir and is in no repository, was in a
// worktree. Git keeps nothing of a removed one, so it goes by where worktrees are: beside the main
// one under a name that begins with its name, or in a folder that holds others of them.
func isRemovedWorktree(dir, place, common string) bool {
	main, name := common, strings.TrimSuffix(filepath.Base(common), ".git")
	if filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
		name = filepath.Base(main)
	}
	for at := place; ; at = filepath.Dir(at) {
		// The first of the folders that are gone.
		if _, err := os.Stat(filepath.Dir(at)); err != nil && at != filepath.Dir(at) {
			continue
		}
		dir = resolved(dir)
		if dir == filepath.Dir(main) {
			rest, isNamed := strings.CutPrefix(filepath.Base(at), name)
			return isNamed && rest != "" && strings.ContainsRune("-_.", rune(rest[0]))
		}
		break
	}
	links, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil {
		return false
	}
	for _, link := range links {
		gitDir := filepath.Join(common, "worktrees", link.Name())
		other := pointedAt(filepath.Join(gitDir, "gitdir"), "", gitDir) // "" when it is gone
		if other != "" && filepath.Dir(filepath.Dir(other)) == dir {
			return true
		}
	}
	return false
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
