package gitview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// A row says why it has no diff, and so does the diff when the list could not know yet.
func TestWhyAFileHasNoDiff(t *testing.T) {
	r := newRepo(t)
	r.write("run.sh", "x\n")
	r.write("old.txt", strings.Repeat("the same line\n", 20))
	r.write("bin", "\x00\x01")
	r.write("grown.txt", "x\n")
	r.write("gone empty", "")
	r.git("add", ".")
	if f := r.file("gone empty"); f.Change != Added || f.Why != WhyEmpty {
		t.Errorf("staged: %+v", f)
	}
	r.git("commit", "-qm", "first")
	r.git("checkout", "-qb", "work")
	if err := os.Chmod(filepath.Join(r.dir, "run.sh"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.git("mv", "old.txt", "new.txt")
	r.git("rm", "-q", "gone empty")
	r.write("bin", "\x00\x02")
	r.write("grown.txt", strings.Repeat("a line of text\n", maxSearched/15+1))
	r.write("untracked empty", "")
	r.write("untracked bin", "\x00\x01")
	r.write("untracked large", strings.Repeat("a line of text\n", maxSearched/15+1))
	r.git("init", "-q", "deep/nested")
	r.write("deep/nested/.env", "TOKEN=hidden\n")
	r.write("locked", "x\n")
	if err := os.Chmod(filepath.Join(r.dir, "locked"), 0); err != nil {
		t.Fatal(err)
	}
	want := map[string]Why{
		"run.sh": WhyMode, "new.txt": WhyName, "bin": WhyBinary, "gone empty": WhyEmpty,
		"untracked empty": WhyEmpty, "untracked bin": WhyBinary, "untracked large": WhyLarge, "deep/nested/": WhyRepository, "locked": WhyOther,
	}
	if os.Getuid() == 0 {
		delete(want, "locked") // root reads it
	}
	for _, since := range []Since{SinceCommit, SinceBranch} {
		got := map[string]File{}
		for _, f := range r.lookSince(since).Files {
			got[f.Path] = f
		}
		for path, why := range want {
			if f := got[path]; f.Why != why || f.Added != nil || f.Removed != nil {
				t.Errorf("%q since %q: %+v, not %q", path, since, f, why)
			}
			if d, err := New().Diff(context.Background(), r.dir, since, path); err != nil || d.Why != why || d.Text != "" {
				t.Errorf("%q since %q: %+v, %v", path, since, d, err)
			}
		}
		if f := got["grown.txt"]; f.Why != "" || f.Added == nil {
			t.Errorf("%+v", f)
		}
	}
	// Not all of it could be searched for a key.
	if d := r.diff("grown.txt"); d.Why != WhyLarge || d.Text != "" {
		t.Errorf("why %q, %d bytes", d.Why, len(d.Text))
	}
}

// Git lists a file that only left the index twice: as deleted, and as one that it does not know.
func TestAFileThatOnlyLeftTheIndexIsListedOnce(t *testing.T) {
	r := newRepo(t)
	r.write("kept.txt", "one\ntwo\n")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	r.git("checkout", "-qb", "work")
	r.write("of the branch.txt", "x\n")
	r.git("add", ".")
	r.git("commit", "-qm", "second")
	r.git("rm", "-q", "--cached", "kept.txt", "of the branch.txt")
	for since, want := range map[Since][]string{
		SinceCommit: {"deleted kept.txt", "deleted of the branch.txt"},
		SinceBranch: {"deleted kept.txt", "untracked of the branch.txt"},
	} {
		got := r.lookSince(since)
		if !slices.Equal(names(got), want) {
			t.Errorf("since %q: %q", since, names(got))
		}
		if text := r.shown(since)["kept.txt"]; text != "@@ -1,2 +0,0 @@\n-one\n-two" {
			t.Errorf("since %q: %q", since, text)
		}
	}
}

func TestUntrackedLinesAreCounted(t *testing.T) {
	r := newRepo(t)
	r.write("a", "x")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	r.write("two.txt", "one\ntwo\n")
	r.write("open end.txt", "one\ntwo\nthree")
	r.write(".env", "A=hidden\nB=hidden\n")
	r.write("notes.txt", "-----BEGIN PRIVATE KEY-----\nhidden\n")
	if err := os.Symlink("/etc/hostname", filepath.Join(r.dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(r.dir, "pipe"), 0o600); err != nil { // nobody may wait for it
		t.Fatal(err)
	}
	got := r.look()
	for path, lines := range map[string]int{"two.txt": 2, "open end.txt": 3, "link": 1} {
		if f := r.file(path); f.Added == nil || *f.Added != lines || f.Removed == nil || *f.Removed != 0 {
			t.Errorf("%s: %+v", path, f)
		}
	}
	for _, path := range []string{".env", "notes.txt"} {
		if f := r.file(path); !f.Secret || f.Added != nil {
			t.Errorf("%s: %+v", path, f)
		}
	}
	if got.Added != 6 || got.Removed != 0 {
		t.Errorf("+%d -%d", got.Added, got.Removed)
	}
}

// Every open page asks again and again, so only so much is read for the counts.
func TestNotEveryNewFileIsRead(t *testing.T) {
	r := newRepo(t)
	text := strings.Repeat("a line of text\n", maxSearched/15)
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		r.write(name, text)
	}
	counted := 0
	for _, f := range r.look().Files {
		if f.Why != "" {
			t.Errorf("%+v", f)
		}
		if f.Added != nil {
			counted++
		}
	}
	if counted != maxCounted/maxSearched {
		t.Errorf("%d were read", counted)
	}
}

func TestARefreshReadsAgainAtOnce(t *testing.T) {
	r, v := newRepo(t), New()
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
		t.Errorf("read again: %d", n)
	}
	if v.Forget(r.dir, SinceCommit); files() != 1 {
		t.Error("not read again")
	}
}
