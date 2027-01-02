package tracker

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The repositories are real ones, so that what is read is what git writes.
func TestWorktreesAreOfTheirRepository(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := resolved(t.TempDir())
	in := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	git := func(repo string, args ...string) {
		t.Helper()
		args = append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%q: %v %s", args, err, out)
		}
	}
	for _, repo := range []string{in("code", "one"), in("code", "two"), in("code", "g", "r"), in("other")} {
		if err := os.MkdirAll(repo, 0o700); err != nil {
			t.Fatal(err)
		}
		git(repo, "init", "-q")
		git(repo, "commit", "-q", "--allow-empty", "-m", "x")
	}
	p := NewProjects([]Project{
		{Name: "code", Folder: in("code"), Source: shop{name: "code"}},
		{Name: "sub", Folder: in("code", "one", "sub"), Source: shop{name: "sub"}},
	})
	is := func(folder, want string) {
		t.Helper()
		if got, _ := p.Of(folder); got.Name != want {
			t.Errorf("%s: %q, not %q", folder, got.Name, want)
		}
	}
	is(in("tree"), "")
	// One that was made a moment ago counts at once.
	git(in("code", "one"), "worktree", "add", "-q", "--detach", in("tree"))
	git(in("code", "two"), "worktree", "add", "-q", "--detach", in("tree", "inner"))
	git(in("other"), "worktree", "add", "-q", "--detach", in("foreign"))
	is(in("tree"), "code")
	is(in("tree", "sub", "x"), "sub")
	is(in("tree", "inner", "sub"), "code")
	is(in("foreign"), "")
	is(in("trees"), "")
	// An old session's folder is gone, and then the place is another repository's.
	if err := os.RemoveAll(in("tree")); err != nil {
		t.Fatal(err)
	}
	is(in("tree", "sub"), "sub")
	git(in("other"), "worktree", "add", "-q", "--detach", in("tree"))
	is(in("tree", "sub"), "")
	git(in("code", "g", "r"), "worktree", "add", "-q", "--detach", in("deep"))
	is(in("deep", "x"), "code")
	// Also where the project's folder is a repository itself.
	git(in("code"), "init", "-q")
	clear(trees.roots)
	is(in("deep", "x"), "code")
	if got := RealFolder(in("foreign", "x")); got != in("other", "x") {
		t.Error(got)
	}
}

// The project that is closest counts, also where another one's worktree is around it.
func TestAProjectInsideAWorktreeIsItsOwn(t *testing.T) {
	dir := resolved(t.TempDir())
	in := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	own := in("a", ".git", "worktrees", "wt")
	for _, err := range []error{
		os.MkdirAll(own, 0o700), os.MkdirAll(in("wt", "b", ".git"), 0o700),
		os.WriteFile(filepath.Join(own, "gitdir"), []byte(in("wt", ".git")+"\n"), 0o600),
		os.WriteFile(in("wt", ".git"), []byte("gitdir: "+own+"\n"), 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	p := NewProjects([]Project{{Name: "a", Folder: in("a"), Source: shop{name: "a"}}, {Name: "b", Folder: in("wt", "b"), Source: shop{name: "b"}}})
	// Later the worktree is deleted and git has not noticed: what is at its place now is not of a.
	for _, around := range []string{"a", ""} {
		for folder, want := range map[string]string{in("wt"): around, in("wt", "x"): around, in("wt", "b"): "b", in("wt", "b", "src"): "b", in("wt", "bb"): around} {
			if got, _ := p.Of(folder); got.Name != want {
				t.Errorf("%s: %q, not %q", folder, got.Name, want)
			}
		}
		if err := os.Remove(in("wt", ".git")); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// What git is still writing is read again.
func TestAWorktreeThatIsBeingMadeIsNotMissed(t *testing.T) {
	dir := resolved(t.TempDir())
	own := filepath.Join(dir, "a", ".git", "worktrees", "wt")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	root, tree := filepath.Join(dir, "a"), filepath.Join(dir, "wt")
	if got := InMain(tree, root); got != tree {
		t.Error(got)
	}
	if err := os.WriteFile(filepath.Join(own, "gitdir"), []byte(tree+"/.git\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(3 * unfinished); InMain(tree, root) != root; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it is still missed")
		}
	}
}
