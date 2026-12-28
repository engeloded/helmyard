package gitview

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorktreeOf(t *testing.T) {
	r := newRepo(t)
	r.write("sub/a", "x")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	main, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	around := filepath.Dir(main)
	add := func(at string, extra ...string) string {
		r.git(append(append([]string{"worktree", "add", "-q", "--detach"}, extra...), at)...)
		return filepath.Join(main, at)
	}
	linked, nested := add("../tree"), add(".claude/worktrees/x")
	gone := add(".claude/worktrees/gone")
	r.git("worktree", "remove", gone)
	goneBeside := add("../a repo-beside")
	add("../trees/kept")
	goneAmongTrees := add("../trees/gone")
	r.git("worktree", "remove", goneAmongTrees)
	r.git("worktree", "remove", goneBeside)
	link := filepath.Join(around, "link")
	if err := os.Symlink(linked, link); err != nil {
		t.Fatal(err)
	}
	mkdir := func(path string) string {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write := func(path, text string) {
		mkdir(filepath.Dir(path))
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Folders that only say that they belong to the repository.
	forged := mkdir(filepath.Join(around, "forged"))
	write(filepath.Join(forged, ".git"), "gitdir: "+filepath.Join(main, ".git")+"\n")
	copied := mkdir(filepath.Join(around, "copied"))
	write(filepath.Join(copied, ".git"), "gitdir: "+filepath.Join(main, ".git", "worktrees", "tree")+"\n")
	symlinked := mkdir(filepath.Join(around, "symlinked"))
	if err := os.Symlink(filepath.Join(main, ".git"), filepath.Join(symlinked, ".git")); err != nil {
		t.Fatal(err)
	}
	inner := mkdir(filepath.Join(main, "inner"))
	r.git("init", "-q", "inner")
	outside := t.TempDir()
	beside := mkdir(filepath.Join(around, "other"))
	r.git("init", "-q", beside)

	for _, c := range []struct {
		what, own, place, root string
		isLinked               bool
	}{
		{"its own", main, filepath.Join(main, "sub"), main, false},
		{"a linked worktree", main, filepath.Join(linked, "sub"), linked, true},
		{"the main one, from a linked one", linked, main, main, false},
		{"a nested one", main, nested, nested, true},
		{"through a link", main, filepath.Join(link, "sub"), linked, true},
		{"a folder that was deleted in a linked one", main, filepath.Join(linked, "no/such"), linked, true},
		{"a removed nested one", main, filepath.Join(gone, "sub"), "", false},
		{"a removed one beside", main, goneBeside, "", false},
		{"a removed one in a folder of worktrees", main, goneAmongTrees, "", false},
		{"a deleted folder beside, not a worktree", main, filepath.Join(around, "scratch"), "", false},
		{"a deleted folder of a repository inside", main, filepath.Join(inner, "no"), "", false},
		{"a deleted folder of a repository beside", main, filepath.Join(beside, "a repo-x"), "", false},
		{"gone and far away", main, "/no/such/folder", "", false},
		{"no repository", main, outside, "", false},
		{"a repository inside", main, inner, "", false},
		{"a forged .git file", main, forged, "", false},
		{"a copied .git file", main, copied, "", false},
		{"a linked .git folder", main, symlinked, "", false},
		{"from no repository", outside, main, "", false},
		{"not a full path", main, "sub", "", false},
	} {
		if root, isLinked := WorktreeOf(c.own, c.place); root != c.root || isLinked != c.isLinked {
			t.Errorf("%s: %q %t, want %q %t", c.what, root, isLinked, c.root, c.isLinked)
		}
	}
}

// The list is git's own, without what is gone.
func TestWorktrees(t *testing.T) {
	r := newRepo(t)
	r.write("a", "x")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	main, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	around := filepath.Dir(main)
	r.git("worktree", "add", "-q", "-b", "feat/one", "../one")
	r.git("worktree", "add", "-q", "--detach", ".claude/worktrees/two")
	r.git("worktree", "add", "-q", "--detach", "../removed")
	if err := os.RemoveAll(filepath.Join(around, "removed")); err != nil {
		t.Fatal(err)
	}
	got, err := Worktrees(t.Context(), filepath.Join(around, "one"), "")
	if err != nil {
		t.Fatal(err)
	}
	head := Branch(filepath.Join(main, ".claude", "worktrees", "two"))
	want := []Worktree{
		{Folder: main, Branch: Branch(main), Main: true},
		{Folder: filepath.Join(main, ".claude", "worktrees", "two"), Branch: head},
		{Folder: filepath.Join(around, "one"), Branch: "feat/one"},
	}
	// The one that was worked in last comes first, after the main one.
	at := time.Now()
	for i, name := range []string{"two", "one"} {
		index := filepath.Join(main, ".git", "worktrees", name, "index")
		if err := os.Chtimes(index, at, at.Add(time.Duration(i+1)*time.Hour)); err != nil {
			t.Fatal(err)
		}
		again, err := Worktrees(t.Context(), main, "")
		if err != nil || len(again) != 3 || !again[0].Main || filepath.Base(again[1].Folder) != name {
			t.Errorf("after work in %s: %+v %v", name, again, err)
		}
	}
	slices.SortFunc(got[1:], func(a, b Worktree) int { return strings.Compare(a.Folder, b.Folder) })
	slices.SortFunc(want[1:], func(a, b Worktree) int { return strings.Compare(a.Folder, b.Folder) })
	if !slices.Equal(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got, err := Worktrees(t.Context(), t.TempDir(), ""); err != nil || len(got) != 0 {
		t.Errorf("no repository: %+v %v", got, err)
	}
}

func TestWorktreeOfOtherLayouts(t *testing.T) {
	r := newRepo(t)
	r.write("a", "x")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	around, err := filepath.EvalSymlinks(filepath.Dir(r.dir))
	if err != nil {
		t.Fatal(err)
	}
	// A bare repository, made without a transport, which the tests do not allow.
	if err := os.CopyFS(filepath.Join(around, "bare.git"), os.DirFS(filepath.Join(r.dir, ".git"))); err != nil {
		t.Fatal(err)
	}
	r.git("-C", "../bare.git", "config", "core.bare", "true")
	one, two := filepath.Join(around, "one"), filepath.Join(around, "two")
	r.git("-C", "../bare.git", "worktree", "add", "-q", "--detach", one)
	r.git("-C", "../bare.git", "worktree", "add", "-q", "--detach", two)
	if root, isLinked := WorktreeOf(one, two); root != two || !isLinked {
		t.Errorf("of a bare one: %q %t", root, isLinked)
	}
	// Newer git can write both links relative.
	r.git("worktree", "add", "-q", "--detach", "../relative")
	relative := filepath.Join(around, "relative")
	own, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(own, ".git", "worktrees", "relative")
	for file, target := range map[string]struct{ prefix, path string }{
		filepath.Join(relative, ".git"): {"gitdir: ", gitDir}, filepath.Join(gitDir, "gitdir"): {"", filepath.Join(relative, ".git")},
	} {
		rel, err := filepath.Rel(filepath.Dir(file), target.path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(target.prefix+rel+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if root, isLinked := WorktreeOf(r.dir, relative); root != relative || !isLinked {
		t.Errorf("relative links: %q %t", root, isLinked)
	}
	// As a submodule is laid out: its git folder is kept within that of the repository around it.
	if err := os.Mkdir(filepath.Join(own, ".git", "modules"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "--separate-git-dir", filepath.Join(own, ".git", "modules", "part"), "part")
	if root, _ := WorktreeOf(r.dir, filepath.Join(r.dir, "part")); root != "" {
		t.Errorf("a submodule: %q", root)
	}
}

// Git before 2.36, such as Ubuntu 22.04's, lists worktrees only line by line.
func TestWorktreesOfAnOlderGit(t *testing.T) {
	r := newRepo(t)
	r.write("a", "x")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	r.git("worktree", "add", "-q", "--detach", "../one two")
	r.git("worktree", "add", "-q", "--detach", "../broken\nworktree /etc")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = worktree ]; then for a; do [ \"$a\" = -z ] && exit 129; done; fi\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got, err := Worktrees(t.Context(), r.dir, "")
	var names []string
	for _, tree := range got {
		names = append(names, filepath.Base(tree.Folder))
	}
	// A folder with a line break in its name cannot be told apart in that list, and is left out.
	if err != nil || !slices.Equal(names, []string{"a repo", "one two"}) {
		t.Errorf("%q %v", names, err)
	}
}

// A main checkout whose repository is kept elsewhere is not the one that git names.
func TestWorktreesWithASeparateGitDir(t *testing.T) {
	r := newRepo(t)
	around, err := filepath.EvalSymlinks(filepath.Dir(r.dir))
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(around, "apart")
	r.git("init", "-q", "--separate-git-dir", filepath.Join(around, "store"), main)
	r.git("-C", main, "config", "user.name", "Test")
	r.git("-C", main, "config", "user.email", "test@example.com")
	r.git("-C", "../apart", "commit", "-q", "--allow-empty", "-m", "x")
	r.git("-C", "../apart", "worktree", "add", "-q", "--detach", "../linked")
	got, err := Worktrees(t.Context(), main, "")
	if err != nil || len(got) != 2 || got[0].Folder != main || !got[0].Main || got[1].Folder != filepath.Join(around, "linked") {
		t.Errorf("%+v %v", got, err)
	}
}

// Only so many are listed: those that were worked in last, and the one that must stay.
func TestWorktreesAreCapped(t *testing.T) {
	r := newRepo(t)
	r.write("a", "x")
	r.git("add", ".")
	r.git("commit", "-q", "-m", "x")
	main, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	for i, name := range []string{"a1", "b2", "c3", "d4"} {
		r.git("worktree", "add", "-q", "--detach", "../"+name)
		for _, file := range []string{"index", "HEAD", "logs/HEAD"} {
			when := at.Add(time.Duration(i) * time.Hour)
			if err := os.Chtimes(filepath.Join(main, ".git", "worktrees", name, file), when, when); err != nil {
				t.Fatal(err)
			}
		}
	}
	defer func(were int) { maxWorktrees = were }(maxWorktrees)
	maxWorktrees = 3
	for keep, want := range map[string][]string{"": {"a repo", "d4", "c3"}, filepath.Join(filepath.Dir(main), "a1"): {"a repo", "d4", "a1"}} {
		got, err := Worktrees(t.Context(), main, keep)
		var names []string
		for _, tree := range got {
			names = append(names, filepath.Base(tree.Folder))
		}
		if err != nil || !slices.Equal(names, want) {
			t.Errorf("keeping %q: %q %v", keep, names, err)
		}
	}
}
