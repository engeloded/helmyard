package tracker

import (
	"os"
	"path/filepath"
	"strings"
)

// RealFolder is the one name of a folder: without links, and that of the main worktree for a linked one.
// Two names of the same place are the same project.
func RealFolder(folder string) string {
	if folder == "" {
		return ""
	}
	// As it is written: what is before a ".." can be a link, and then that leads elsewhere than it looks.
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		return InMain(real)
	}
	folder = filepath.Clean(folder)
	// Of a folder that is gone, such as that of an old session, the part that is there counts.
	for there, gone := folder, ""; ; there, gone = filepath.Dir(there), filepath.Join(filepath.Base(there), gone) {
		if real, err := filepath.EvalSymlinks(there); err == nil {
			folder = filepath.Join(real, gone)
			break
		}
		if there == filepath.Dir(there) {
			break
		}
	}
	return InMain(folder)
}

// InMain is where a folder of a linked git worktree is in the main one, so that it belongs to the
// same project. Every other folder stays as it is.
func InMain(folder string) string {
	for dir := filepath.Clean(folder); filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		git := filepath.Join(dir, ".git")
		info, err := os.Lstat(git)
		if err == nil && info.Mode().IsRegular() && info.Size() < 1<<12 {
			raw, _ := os.ReadFile(git)
			at, isLink := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir: ")
			if isLink && !filepath.IsAbs(at) { // git can be told to write it so
				at = filepath.Join(dir, at)
			}
			main, _, isWorktree := strings.Cut(at, "/.git/worktrees/")
			if rel, err := filepath.Rel(dir, folder); isLink && isWorktree && filepath.IsAbs(main) && err == nil {
				return filepath.Join(main, rel)
			}
		}
		if err == nil || dir == filepath.Dir(dir) {
			break
		}
	}
	return folder
}

// Within reports that the folder is the root or below it.
func Within(folder, root string) bool {
	if folder == "" || root == "" {
		return false
	}
	rel, err := filepath.Rel(root, folder)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
