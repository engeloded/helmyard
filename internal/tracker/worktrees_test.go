package tracker

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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
	for _, repo := range []string{in("code", "one"), in("code", "two"), in("other")} {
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
	clear(trees.repos)
	is(in("tree", "sub"), "")
	if got := RealFolder(in("foreign", "x")); got != in("other", "x") {
		t.Error(got)
	}
}
