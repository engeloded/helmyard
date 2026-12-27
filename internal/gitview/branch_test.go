package gitview

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func names(r Repository) (out []string) {
	for _, f := range r.Files {
		out = append(out, fmt.Sprintf("%s %s", f.Change, f.Path))
	}
	slices.Sort(out)
	return out
}

func TestSinceTheBranchBegan(t *testing.T) {
	r := newRepo(t)
	r.write("a.go", "one\ntwo\nthree\n")
	r.write("old.go", "a long enough text\nto be found again\n")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	r.git("checkout", "-qb", "work")
	r.write("committed.go", "c\n")
	r.git("mv", "old.go", "renamed.go")
	r.git("add", ".")
	r.git("commit", "-qm", "second")
	r.write("a.go", "one\n2\nthree\n")
	r.write("new.go", "n\n")
	want := []string{"added committed.go", "modified a.go", "renamed renamed.go", "untracked new.go"}
	got := r.lookSince(SinceBranch)
	if got.Base != "main" || got.Branch != "work" || !slices.Equal(names(got), want) || got.Added != 3 || got.Removed != 1 {
		t.Errorf("%q, want %q; %+v", names(got), want, got)
	}
	if shown := r.shown(SinceBranch); shown["committed.go"] != "@@ -0,0 +1 @@\n+c" || shown["a.go"] != "@@ -1,3 +1,3 @@\n one\n-two\n+2\n three" {
		t.Errorf("%q", shown)
	}
	if got := r.lookSince(SinceCommit); got.Base != "" || len(got.Files) != 2 {
		t.Errorf("uncommitted: %+v", got)
	}

	// What main got since is no change of the branch.
	r.git("add", ".")
	r.git("commit", "-qm", "third")
	r.git("checkout", "-q", "main")
	r.write("later.go", "l\n")
	r.git("add", ".")
	r.git("commit", "-qm", "later")
	r.git("checkout", "-q", "--detach", "work")
	if got := r.lookSince(SinceBranch); got.Branch != "" || got.Base != "main" || len(got.Files) != 4 {
		t.Errorf("after main went on: %+v", got)
	}
}

func TestSinceTheBranchBeganInAConflict(t *testing.T) {
	r := newRepo(t)
	r.write("a.go", "one\n")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	r.git("checkout", "-qb", "work")
	r.write("a.go", "ours\n")
	r.git("commit", "-qam", "ours")
	r.git("checkout", "-q", "main")
	r.write("a.go", "theirs\n")
	r.git("commit", "-qam", "theirs")
	r.git("checkout", "-q", "work")
	merge := exec.Command("git", "merge", "main")
	merge.Dir, merge.Env = r.dir, environment(nil)
	_ = merge.Run() // it stops at the conflict
	if got := names(r.lookSince(SinceBranch)); !slices.Equal(got, []string{"conflict a.go"}) {
		t.Errorf("%q", got)
	}
}

func TestNoMainBranch(t *testing.T) {
	r := newRepo(t)
	r.write("a", "x")
	if got := r.lookSince(SinceBranch); got.Base != "" || got.Files == nil || len(got.Files) != 0 {
		t.Errorf("before the first commit: %+v", got)
	}
	r.git("checkout", "-qb", "trunk")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	if got := r.lookSince(SinceBranch); got.Base != "" || len(got.Files) != 0 {
		t.Errorf("without a main branch: %+v", got)
	}
	r.git("update-ref", "refs/remotes/origin/trunk", "HEAD")
	r.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := r.lookSince(SinceBranch); got.Base != "trunk" {
		t.Errorf("origin names it: %+v", got)
	}
}

func TestFolders(t *testing.T) {
	r := newRepo(t)
	r.write("deep/er/x", "x")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	link, tree := filepath.Join(t.TempDir(), "link"), filepath.Join(r.dir, "trees", "w")
	if err := os.Symlink(r.dir, link); err != nil {
		t.Fatal(err)
	}
	r.git("worktree", "add", "-q", tree)
	one, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	got := Folders([]string{filepath.Join(tree, "gone"), "/", "relative", filepath.Join(r.dir, "deep/er"), r.dir, link, filepath.Join(r.dir, "deep/er/x"), tree})
	if want := []string{one, filepath.Join(one, "trees", "w")}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
