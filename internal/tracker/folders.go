package tracker

import (
	"path/filepath"
	"strings"
)

// RealFolder is the one name of a folder of the configuration: without links, and that of the main
// worktree for a linked one. Two names of the same place are the same project.
func RealFolder(folder string) string {
	folder = resolved(folder)
	for dir := folder; filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		to, there := linkOf(filepath.Join(dir, ".git"))
		main, _, isWorktree := strings.Cut(to, "/.git/worktrees/")
		if rel, err := filepath.Rel(dir, folder); isWorktree && filepath.IsAbs(main) && err == nil {
			return filepath.Join(main, rel)
		}
		if there || dir == filepath.Dir(dir) {
			break
		}
	}
	return folder
}

// resolved is a folder without links.
func resolved(folder string) string {
	if folder == "" {
		return ""
	}
	// As it is written: what is before a ".." can be a link, and then that leads elsewhere than it looks.
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		return real
	}
	folder = filepath.Clean(folder)
	// Of a folder that is gone, such as that of an old session, the part that is there counts.
	for there, gone := folder, ""; ; there, gone = filepath.Dir(there), filepath.Join(filepath.Base(there), gone) {
		if real, err := filepath.EvalSymlinks(there); err == nil {
			return filepath.Join(real, gone)
		}
		if there == filepath.Dir(there) {
			return folder
		}
	}
}

// Within reports that the folder is the root or below it.
func Within(folder, root string) bool {
	if folder == "" || root == "" {
		return false
	}
	rel, err := filepath.Rel(root, folder)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}
