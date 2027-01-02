package tracker

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// A folder that a request names is never opened to find out whose worktree it is. The repositories
// of the configured folders say where their worktrees are, and the names are compared.

// listed is how long a list counts that looks unchanged: moving a worktree changes only a file in it.
const listed = 10 * time.Second

type worktree struct{ at, main string }

type repoTrees struct {
	changed, read time.Time
	trees         []worktree
}

type rootRepos struct {
	read  time.Time
	repos []string
}

var trees = struct {
	sync.Mutex
	roots map[string]rootRepos
	repos map[string]repoTrees
}{roots: map[string]rootRepos{}, repos: map[string]repoTrees{}}

// InMain is where a folder of a linked git worktree is in the main one, so that it belongs to the
// same project. It knows the worktrees of the repositories that the roots are in, are, or have
// directly in them. Every other folder stays as it is.
func InMain(folder string, roots ...string) string {
	trees.Lock()
	defer trees.Unlock()
	var of worktree
	for _, root := range roots {
		for _, repo := range reposOf(root) {
			for _, tree := range treesOf(repo) {
				if len(tree.at) > len(of.at) && Within(folder, tree.at) {
					of = tree
				}
			}
		}
	}
	if of.at == "" {
		return folder
	}
	rel, err := filepath.Rel(of.at, folder)
	if err != nil {
		return folder
	}
	return filepath.Join(of.main, rel)
}

// reposOf are the main worktrees at, above and directly below a root. The lock is held.
func reposOf(root string) []string {
	if !filepath.IsAbs(root) {
		return nil
	}
	if known, ok := trees.roots[root]; ok && time.Since(known.read) < listed {
		return known.repos
	}
	isRepo := func(dir string) bool {
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		return err == nil && info.IsDir()
	}
	var repos []string
	for dir := filepath.Clean(root); ; dir = filepath.Dir(dir) {
		if isRepo(dir) {
			repos = append(repos, dir)
			break
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if dir := filepath.Join(root, entry.Name()); entry.IsDir() && isRepo(dir) {
			repos = append(repos, dir)
		}
	}
	trees.roots[root] = rootRepos{time.Now(), repos}
	return repos
}

// treesOf are the linked worktrees of a repository, also those that are gone until git forgets them. The lock is held.
func treesOf(main string) []worktree {
	dir := filepath.Join(main, ".git", "worktrees")
	info, err := os.Stat(dir)
	if err != nil {
		delete(trees.repos, main)
		return nil
	}
	if known, ok := trees.repos[main]; ok && known.changed.Equal(info.ModTime()) && time.Since(known.read) < listed {
		return known.trees
	}
	entries, _ := os.ReadDir(dir)
	out := repoTrees{changed: info.ModTime(), read: time.Now()}
	for _, entry := range entries {
		own := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(filepath.Join(own, "gitdir"))
		git := strings.TrimSpace(string(raw))
		if err != nil || filepath.Base(git) != ".git" {
			continue
		}
		if !filepath.IsAbs(git) { // git can be told to write it so
			git = filepath.Join(own, git)
		}
		// Another repository can have its worktree there by now.
		if back, there := linkOf(git); there && resolved(back) != resolved(own) {
			continue
		}
		out.trees = append(out.trees, worktree{resolved(filepath.Dir(git)), main})
	}
	trees.repos[main] = out
	return out.trees
}

// linkOf is the folder that the file .git of a linked worktree names, and whether anything is there.
func linkOf(git string) (to string, there bool) {
	info, err := os.Lstat(git)
	if err != nil {
		return "", false
	}
	if !info.Mode().IsRegular() || info.Size() >= 1<<12 {
		return "", true
	}
	raw, _ := os.ReadFile(git)
	to, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir: ")
	if !ok {
		return "", true
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(git), to)
	}
	return to, true
}
