package tracker

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// A folder that a request names is never opened to find out whose worktree it is. The repositories
// of the configured folders say where their worktrees are, and the names are compared.

const (
	// listed is how long a list counts that looks unchanged: moving a worktree changes only a file in it.
	listed = 10 * time.Second
	// unfinished is how long it counts while git seems to be making a worktree.
	unfinished = time.Second
	// Repositories are looked for so deep below a root, and in so many folders.
	maxDepth, maxFolders = 4, 2000
)

// worktree is a linked one: own is its part of the main one's Git folder.
type worktree struct{ at, main, own string }

// holds reports that nothing else has taken the place. One that is gone holds it for its old sessions.
func (w worktree) holds() bool {
	if back, there := linkOf(filepath.Join(w.at, ".git")); there {
		return resolved(back) == resolved(w.own)
	}
	_, err := os.Lstat(w.at)
	return os.IsNotExist(err)
}

type repoTrees struct {
	changed, read time.Time
	trees         []worktree
}

type rootRepos struct {
	read  time.Time
	repos []string
}

// trees is what was read last. Nothing is read while the lock is held, as a disk can hang.
var trees = struct {
	sync.Mutex
	roots map[string]rootRepos
	repos map[string]repoTrees
}{roots: map[string]rootRepos{}, repos: map[string]repoTrees{}}

// InMain is where a folder of a linked git worktree is in the main one, so that it belongs to the
// same project. It knows the worktrees of the repositories that the roots are in, are or hold. The
// closest counts: a root that is inside a worktree keeps its own. Every other folder stays as it is.
func InMain(folder string, roots ...string) string {
	closest := 0
	for _, root := range roots {
		if Within(folder, root) {
			closest = max(closest, len(root))
		}
	}
	var over []worktree
	for _, root := range roots {
		for _, repo := range reposOf(root) {
			for _, tree := range treesOf(repo) {
				if len(tree.at) >= closest && Within(folder, tree.at) {
					over = append(over, tree)
				}
			}
		}
	}
	slices.SortStableFunc(over, func(a, b worktree) int { return len(b.at) - len(a.at) })
	for _, tree := range over {
		if rel, err := filepath.Rel(tree.at, folder); err == nil && tree.holds() {
			return filepath.Join(tree.main, rel)
		}
	}
	return folder
}

func isRepo(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && info.IsDir()
}

// reposOf are the main worktrees at, above and below a root.
func reposOf(root string) []string {
	if !filepath.IsAbs(root) {
		return nil
	}
	trees.Lock()
	known, ok := trees.roots[root]
	isNew := ok && time.Since(known.read) < listed
	if ok && !isNew { // one looks again, and the others go on with what is known
		trees.roots[root] = rootRepos{time.Now(), known.repos}
	}
	trees.Unlock()
	if isNew {
		return known.repos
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
	// Level by level, so that the limit leaves out the deepest.
	for level, depth, seen := []string{root}, 0, 0; depth < maxDepth && len(level) > 0; depth++ {
		var next []string
		for _, dir := range level {
			if seen++; seen > maxFolders {
				break
			}
			entries, _ := os.ReadDir(dir)
			for _, entry := range entries {
				switch in := filepath.Join(dir, entry.Name()); {
				case !entry.IsDir() || entry.Name() == ".git" || entry.Name() == "node_modules":
				case isRepo(in):
					repos = append(repos, in)
				case strings.HasPrefix(entry.Name(), "."):
				default:
					if _, isLinked := linkOf(filepath.Join(in, ".git")); !isLinked {
						next = append(next, in)
					}
				}
			}
		}
		level = next
	}
	trees.Lock()
	trees.roots[root] = rootRepos{time.Now(), repos}
	trees.Unlock()
	return repos
}

// treesOf are the linked worktrees of a repository, also those that are gone until git forgets them.
func treesOf(main string) []worktree {
	dir := filepath.Join(main, ".git", "worktrees")
	info, err := os.Stat(dir)
	if err != nil {
		return nil
	}
	trees.Lock()
	known, ok := trees.repos[main]
	trees.Unlock()
	if ok && known.changed.Equal(info.ModTime()) && time.Since(known.read) < listed {
		return known.trees
	}
	entries, _ := os.ReadDir(dir)
	out := repoTrees{changed: info.ModTime(), read: time.Now()}
	for _, entry := range entries {
		own := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(filepath.Join(own, "gitdir"))
		git := strings.TrimSpace(string(raw))
		if err != nil || git == "" {
			out.read = time.Now().Add(unfinished - listed) // git may be making it right now
			continue
		}
		if filepath.Base(git) != ".git" {
			continue
		}
		if !filepath.IsAbs(git) { // git can be told to write it so
			git = filepath.Join(own, git)
		}
		out.trees = append(out.trees, worktree{resolved(filepath.Dir(git)), main, own})
	}
	trees.Lock()
	trees.repos[main] = out
	trees.Unlock()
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
