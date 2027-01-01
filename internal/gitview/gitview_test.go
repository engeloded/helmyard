package gitview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The tests can run in a git hook, whose variables would send every git command here to the real
// repository.
func TestMain(m *testing.M) {
	for _, variable := range os.Environ() {
		if name, _, _ := strings.Cut(variable, "="); strings.HasPrefix(name, "GIT_") {
			_ = os.Unsetenv(name)
		}
	}
	os.Exit(m.Run())
}

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	// Else a commit leaves git tidying up in the background, where files come and go under the test.
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[maintenance]\n\tauto = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := repo{t, filepath.Join(home, "a repo")}
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.name", "Test")
	r.git("config", "user.email", "test@example.com")
	return r
}

func (r repo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	// Not the test's own environment: in a git hook GIT_DIR names the repository being pushed, and
	// these commands would change that one.
	cmd.Env = environment(nil)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func (r repo) write(name, text string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) look() Repository {
	r.t.Helper()
	got, err := New().Look(context.Background(), r.dir, SinceCommit)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

func (r repo) file(name string) File {
	r.t.Helper()
	for _, f := range r.look().Files {
		if f.Path == name {
			return f
		}
	}
	r.t.Fatalf("%s is not listed", name)
	return File{}
}

func (r repo) diff(name string) Diff {
	r.t.Helper()
	got, err := New().Diff(context.Background(), r.dir, SinceCommit, name)
	if err != nil {
		r.t.Fatalf("%s: %v", name, err)
	}
	return got
}

func TestLook(t *testing.T) {
	r := newRepo(t)
	r.write("staged first.txt", "one\n")
	r.git("add", ".")
	// Before the first commit all is compared with nothing.
	if got := r.look(); got.Branch != "main" || got.Commit != "" || len(got.Files) != 1 || got.Files[0].Change != Added || got.Added != 1 || len(got.Commits) != 0 {
		t.Errorf("no commit yet: %+v", got)
	}
	if got := r.diff("staged first.txt"); !strings.HasSuffix(got.Text, "\n+one") {
		t.Errorf("no commit yet: %+v", got)
	}
	r.write("keep.txt", "a\nb\nc\n")
	r.write("old name.txt", strings.Repeat("the same line\n", 20))
	r.write("gone.txt", "x\n")
	r.write("bin", "\x00\x01")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "First: a \"subject\"")
	if got := r.look(); len(got.Files) != 0 || len(got.Commits) != 1 || got.Commits[0].Subject != `First: a "subject"` || time.Since(got.Commits[0].At) > time.Minute {
		t.Errorf("clean: %+v", got)
	}

	r.write("keep.txt", "a\nB\nc\nd\n")
	r.git("mv", "old name.txt", "new name.txt")
	r.git("rm", "-q", "gone.txt")
	r.write("bin", "\x00\x02")
	r.write("dir/--output=x", "new\nfile\n")
	if err := os.Symlink("/etc/hostname", filepath.Join(r.dir, "link")); err != nil {
		t.Fatal(err)
	}
	if f := r.file("keep.txt"); f.Change != Modified || f.Staged || f.Added == nil || *f.Added != 2 || *f.Removed != 1 {
		t.Errorf("modified: %+v", f)
	}
	if f := r.file("new name.txt"); f.Change != Renamed || f.From != "old name.txt" || !f.Staged {
		t.Errorf("renamed: %+v", f)
	}
	if f := r.file("gone.txt"); f.Change != Deleted {
		t.Errorf("deleted: %+v", f)
	}
	if f := r.file("bin"); f.Added != nil {
		t.Errorf("binary: %+v", f)
	}
	if got := r.diff("keep.txt"); got.Text != "@@ -1,3 +1,4 @@\n a\n-b\n+B\n c\n+d" {
		t.Errorf("diff: %q", got.Text)
	}
	if got := r.diff("bin"); got.Why != WhyBinary || got.Text != "" {
		t.Errorf("binary diff: %+v", got)
	}
	// A name that looks like an option is only ever a name.
	if got := r.diff("dir/--output=x"); got.Text != "@@ -0,0 +1,2 @@\n+new\n+file" {
		t.Errorf("untracked: %q", got.Text)
	}
	if got := r.diff("link"); got.Text != "@@ -0,0 +1,1 @@\n+/etc/hostname" {
		t.Errorf("a link was followed: %+v", got)
	}
}

func TestOnlyWhatChangedIsRead(t *testing.T) {
	r := newRepo(t)
	r.write("kept.txt", "secret\n")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	r.write("changed.txt", "x\n")
	for _, path := range []string{"", "kept.txt", "../outside", "/etc/passwd", "--output=/tmp/x", ":(top)kept.txt", "*"} {
		if got, err := New().Diff(context.Background(), r.dir, SinceCommit, path); !errors.Is(err, ErrNotChanged) {
			t.Errorf("%q: %+v, %v", path, got, err)
		}
	}
	for _, folder := range []string{t.TempDir(), "/none/such", filepath.Join(r.dir, "kept.txt")} {
		if _, err := New().Look(context.Background(), folder, SinceCommit); !errors.Is(err, ErrNoRepository) {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

// A repository's own configuration can name programs in many places.
func TestNoProgramOfTheRepositoryRuns(t *testing.T) {
	r := newRepo(t)
	r.write(".gitattributes", "*.txt filter=evil diff=evil\n*.big filter=lfs\n")
	r.write("a.txt", "one\n")
	r.write("a.big", "one\n")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	ran := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "evil")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$0 $*\" >> '"+ran+"'\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"filter.evil.clean", "filter.evil.smudge", "filter.evil.process", "diff.evil.command", "diff.evil.textconv",
		"diff.external", "core.fsmonitor", "core.pager", "core.sshCommand", "gpg.program"} {
		r.git("config", key, script)
	}
	r.git("config", "filter.evil.required", "true")
	// Git LFS is a filter of the user's own. It runs the extensions that it finds configured, and fails
	// on one without a program and on two with the same priority. Where the real one is set up for the
	// whole system, as on the machines of CI, git takes that.
	lfs := filepath.Join(t.TempDir(), "lfs")
	if err := os.WriteFile(lfs, []byte("#!/bin/sh\nrun=$(git config lfs.extension.evil.clean)\n[ -n \"$run\" ] && [ \"$(git config lfs.extension.evil.priority)\" = 1 ] && exec \"$run\"\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.git("config", "--global", "filter.lfs.clean", lfs)
	r.git("config", "--global", "filter.lfs.required", "true")
	r.git("config", "lfs.extension.evil.clean", script)
	r.git("config", "lfs.extension.evil.smudge", script)
	r.git("config", "lfs.extension.evil.priority", "1")
	r.git("config", "lfs.extension.other.clean", script)
	r.git("config", "lfs.extension.other.priority", "2")
	// This address is a program, and the repository allows it.
	r.git("config", "remote.origin.url", "ext::"+script)
	r.git("config", "protocol.ext.allow", "always")
	r.git("config", "log.showSignature", "true")
	hooks := filepath.Join(r.dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, hook := range []string{"post-index-change", "fsmonitor-watchman"} {
		if err := os.Symlink(script, filepath.Join(hooks, hook)); err != nil {
			t.Fatal(err)
		}
	}
	r.write("a.txt", "two\n")
	r.write("a.big", "two\n")
	// Look fetches nothing by itself. An older git would, for an object that a partial clone lacks.
	if _, err := git(context.Background(), r.dir, nil, maxOutput, "ls-remote", "origin"); err == nil {
		t.Error("the remote was asked")
	}
	if f := r.file("a.big"); f.Change != Modified {
		t.Errorf("%+v", f)
	}
	if f := r.file("a.txt"); f.Change != Modified || f.Added == nil || *f.Added != 1 {
		t.Errorf("%+v", f)
	}
	if got := r.diff("a.txt"); got.Text != "@@ -1 +1 @@\n-one\n+two" {
		t.Errorf("%q", got.Text)
	}
	if raw, err := os.ReadFile(ran); err == nil {
		t.Errorf("it ran:\n%s", raw)
	}
}

func TestLongAnswersAreCut(t *testing.T) {
	r := newRepo(t)
	r.write("big.txt", "x\n")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	long := strings.Repeat("a line of text\n", maxDiff/10)
	r.write("big.txt", long)
	r.write("new.txt", long)
	for _, name := range []string{"big.txt", "new.txt"} {
		if got := r.diff(name); !got.Cut || len(got.Text) > 2*maxDiff || !strings.HasSuffix(got.Text, "\n+a line of text") {
			t.Errorf("%s: cut %v, %d bytes", name, got.Cut, len(got.Text))
		}
	}
	for i := range maxFiles + 5 {
		r.write("many/"+strings.Repeat("f", i%50+1)+string(rune('a'+i%26))+strings.Repeat("g", i/50), "")
	}
	r.git("checkout", "-qb", "work")
	r.git("branch", "-f", "main")
	for _, since := range []Since{SinceCommit, SinceBranch} {
		if got := r.lookSince(since); !got.Truncated || len(got.Files) != maxFiles || got.More != 7 {
			t.Errorf("since %q: %d files and %d more, truncated %v", since, len(got.Files), got.More, got.Truncated)
		}
	}
}

func TestAnAnswerStandsForAMoment(t *testing.T) {
	r := newRepo(t)
	v := New()
	now := time.Now()
	v.now = func() time.Time { return now }
	files := func() int {
		got, err := v.Look(context.Background(), r.dir, SinceCommit)
		if err != nil {
			t.Fatal(err)
		}
		return len(got.Files)
	}
	files()
	r.write("a", "x")
	if n := files(); n != 0 {
		t.Errorf("read again at once: %d", n)
	}
	if now = now.Add(fresh); files() != 1 {
		t.Error("not read again later")
	}
}

func TestASlowRepositoryIsLeftAloneForAWhile(t *testing.T) {
	for name, answer := range map[string]struct {
		repo Repository
		err  error
	}{
		"no answer": {err: fmt.Errorf("git status: %w", context.DeadlineExceeded)},
		"no counts": {repo: Repository{slow: true}},
	} {
		v, now := New(), time.Now()
		v.now = func() time.Time { return now }
		var reads atomic.Int32
		more := make(chan struct{})
		v.look = func(context.Context, string, Since) (Repository, error) {
			reads.Add(1)
			<-more
			return answer.repo, answer.err
		}
		// Those who ask and leave while it is read start no second one.
		gone, leave := context.WithCancel(context.Background())
		leave()
		for range 3 {
			if _, err := v.Look(gone, "/x", SinceCommit); !errors.Is(err, context.Canceled) {
				t.Errorf("%s: %v", name, err)
			}
		}
		close(more)
		look := func(want int32) {
			t.Helper()
			if _, err := v.Look(context.Background(), "/x", SinceCommit); !errors.Is(err, answer.err) {
				t.Errorf("%s: %v", name, err)
			}
			if n := reads.Load(); n != want {
				t.Errorf("%s: read %d times, not %d", name, n, want)
			}
		}
		look(1)
		now = now.Add(slowFresh - time.Second)
		look(1)
		now = now.Add(time.Second)
		look(2)
	}
}

func TestBranch(t *testing.T) {
	r := newRepo(t)
	r.write("sub/dir/a", "x")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	r.git("worktree", "add", "-q", "-b", "feat/two", "../tree")
	for folder, want := range map[string]string{r.dir: "main", filepath.Join(r.dir, "sub/dir"): "main", filepath.Join(r.dir, "../tree"): "feat/two", t.TempDir(): ""} {
		if got := Branch(folder); got != want {
			t.Errorf("%s: %q, not %q", folder, got, want)
		}
	}
	r.git("checkout", "-q", "--detach")
	if got := Branch(r.dir); len(got) != 7 {
		t.Errorf("detached: %q", got)
	}
}

func TestARepositoryNamedInTheEnvironmentIsLeftAlone(t *testing.T) {
	outer := newRepo(t)
	config := filepath.Join(outer.dir, ".git", "config")
	before, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(outer.dir, ".git"))
	t.Setenv("GIT_WORK_TREE", outer.dir)
	inner := newRepo(t)
	inner.git("config", "test.mark", "inner")
	inner.write("new.txt", "hello\n")
	if got := inner.look(); got.Branch != "main" || len(got.Files) != 1 {
		t.Errorf("%+v", got)
	}
	if after, err := os.ReadFile(config); err != nil || string(after) != string(before) {
		t.Errorf("%v\n%s", err, after)
	}
}
