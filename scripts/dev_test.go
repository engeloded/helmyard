package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rig is a main checkout with an origin that has develop.
type rig struct {
	t    *testing.T
	main string
}

func newRig(t *testing.T) rig {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := rig{t, filepath.Join(root, "main")}
	r.must(root, "git", "init", "-q", "--bare", "-b", "develop", "origin")
	r.must(root, "git", "init", "-q", "-b", "develop", "main")
	r.must(r.main, "git", "commit", "-q", "--allow-empty", "-m", "first")
	r.must(r.main, "git", "remote", "add", "origin", filepath.Join(root, "origin"))
	r.must(r.main, "git", "push", "-q", "origin", "develop")
	return r
}

func (r rig) run(dir, name string, args ...string) (string, error) {
	r.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Dir(r.main), "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=A", "GIT_COMMITTER_EMAIL=a@example.com"}
	var problems strings.Builder
	cmd.Stderr = &problems
	out, err := cmd.Output()
	if err != nil {
		return problems.String(), err
	}
	return strings.TrimSpace(string(out)), nil
}

func (r rig) must(dir, name string, args ...string) string {
	r.t.Helper()
	out, err := r.run(dir, name, args...)
	if err != nil {
		r.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

func (r rig) script() string {
	r.t.Helper()
	path, err := filepath.Abs("dev.sh")
	if err != nil {
		r.t.Fatal(err)
	}
	return path
}

func (r rig) dev(dir string, args ...string) string {
	r.t.Helper()
	return r.must(dir, r.script(), args...)
}

func (r rig) refused(dir, why string, args ...string) {
	r.t.Helper()
	if out, err := r.run(dir, r.script(), args...); err == nil || !strings.Contains(out, why) {
		r.t.Errorf("%v: %v, %q; want a refusal with %q", args, err, out, why)
	}
}

func TestWorktreesGoInTheMainCheckout(t *testing.T) {
	r := newRig(t)
	first := r.dev(r.main, "new", "fix/one")
	if want := filepath.Join(r.main, ".dev", "worktrees", "fix-one"); first != want {
		t.Fatalf("%q, not %q", first, want)
	}
	// From inside another worktree too, and not nested in it.
	second := r.dev(first, "new", "fix/two")
	if want := filepath.Join(r.main, ".dev", "worktrees", "fix-two"); second != want {
		t.Fatalf("%q, not %q", second, want)
	}
	if got := r.must(second, "git", "branch", "--show-current"); got != "fix/two" {
		t.Errorf("on branch %q", got)
	}
	if got := r.must(r.main, "git", "status", "--porcelain"); got != "" {
		t.Errorf("the main checkout shows %q", got)
	}
	status := r.dev(second, "status")
	for _, want := range []string{first + "\tfix/one\t0 changed, in develop", second + "\tfix/two"} {
		if !strings.Contains(status, want) {
			t.Errorf("status has no %q:\n%s", want, status)
		}
	}
}

func TestANewBranchStartsFromTheNewestDevelop(t *testing.T) {
	r := newRig(t)
	other := filepath.Join(filepath.Dir(r.main), "other")
	r.must(filepath.Dir(r.main), "git", "clone", "-q", "origin", "other")
	r.must(other, "git", "commit", "-q", "--allow-empty", "-m", "newer")
	r.must(other, "git", "push", "-q", "origin", "develop")
	path := r.dev(r.main, "new", "feat/x")
	if got := r.must(path, "git", "log", "-1", "--format=%s"); got != "newer" {
		t.Errorf("starts from %q", got)
	}
}

func TestRemovingKeepsChangesAndTheBranch(t *testing.T) {
	r := newRig(t)
	path := r.dev(r.main, "new", "fix/one")
	file := filepath.Join(path, "work.txt")
	if err := os.WriteFile(file, []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.refused(r.main, "modified or untracked", "rm", "fix-one")
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	r.must(path, "git", "add", ".")
	r.must(path, "git", "commit", "-q", "-m", "work")
	r.dev(r.main, "rm", "fix-one")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	// The branch is there, and can have a worktree again.
	again := r.dev(r.main, "new", "fix/one")
	if got := r.must(again, "git", "log", "-1", "--format=%s"); got != "work" {
		t.Errorf("the branch is at %q", got)
	}
}

func TestScratchFoldersAreNewEachTime(t *testing.T) {
	r := newRig(t)
	a, b := r.dev(r.main, "tmp", "probe"), r.dev(r.main, "tmp", "probe")
	if a == b || filepath.Dir(a) != filepath.Join(r.main, ".dev", "tmp") {
		t.Errorf("%q and %q", a, b)
	}
}

func TestNamesThatAreNoNames(t *testing.T) {
	r := newRig(t)
	r.refused(r.main, "not a name", "rm", "../../main")
	r.refused(r.main, "not a name", "tmp", "../x")
	r.refused(r.main, "not a name", "tmp", "")
	r.refused(r.main, "not a branch name", "new", "a..b")
	r.refused(r.main, "usage", "clean")
	r.refused(r.main, "usage")
}

// Both names lead to the one file with the instructions.
func TestTheInstructionsAreOneFile(t *testing.T) {
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if target, err := os.Readlink(filepath.Join("..", name)); err != nil || target != "docs/agents.md" {
			t.Errorf("%s leads to %q: %v", name, target, err)
		}
	}
}
