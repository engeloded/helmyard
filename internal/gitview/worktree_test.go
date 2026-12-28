package gitview

import (
	"os"
	"path/filepath"
	"testing"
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
		is                     Membership
	}{
		{"its own", main, filepath.Join(main, "sub"), main, SameRepository},
		{"a linked worktree", main, filepath.Join(linked, "sub"), linked, SameRepository},
		{"the main one, from a linked one", linked, main, main, SameRepository},
		{"a nested one", main, nested, nested, SameRepository},
		{"through a link", main, filepath.Join(link, "sub"), linked, SameRepository},
		{"a folder that was deleted in a linked one", main, filepath.Join(linked, "no/such"), linked, SameRepository},
		{"a removed nested one", main, filepath.Join(gone, "sub"), "", GoneFolder},
		{"a removed one beside", main, goneBeside, "", GoneFolder},
		{"a removed one in a folder of worktrees", main, goneAmongTrees, "", GoneFolder},
		{"a deleted folder beside, not a worktree", main, filepath.Join(around, "scratch"), "", ForeignFolder},
		{"a deleted folder of a repository inside", main, filepath.Join(inner, "no"), "", ForeignFolder},
		{"a deleted folder of a repository beside", main, filepath.Join(beside, "a repo-x"), "", ForeignFolder},
		{"gone and far away", main, "/no/such/folder", "", ForeignFolder},
		{"no repository", main, outside, "", ForeignFolder},
		{"a repository inside", main, inner, "", ForeignFolder},
		{"a forged .git file", main, forged, "", ForeignFolder},
		{"a copied .git file", main, copied, "", ForeignFolder},
		{"a linked .git folder", main, symlinked, "", ForeignFolder},
		{"from no repository", outside, main, "", ForeignFolder},
		{"not a full path", main, "sub", "", ForeignFolder},
	} {
		if root, is := WorktreeOf(c.own, c.place); root != c.root || is != c.is {
			t.Errorf("%s: %q %d, want %q %d", c.what, root, is, c.root, c.is)
		}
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
	if root, is := WorktreeOf(one, two); root != two || is != SameRepository {
		t.Errorf("of a bare one: %q %d", root, is)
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
	if root, is := WorktreeOf(r.dir, relative); root != relative || is != SameRepository {
		t.Errorf("relative links: %q %d", root, is)
	}
	// As a submodule is laid out: its git folder is kept within that of the repository around it.
	if err := os.Mkdir(filepath.Join(own, ".git", "modules"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.git("init", "-q", "--separate-git-dir", filepath.Join(own, ".git", "modules", "part"), "part")
	if _, is := WorktreeOf(r.dir, filepath.Join(r.dir, "part")); is != ForeignFolder {
		t.Errorf("a submodule: %d", is)
	}
}
