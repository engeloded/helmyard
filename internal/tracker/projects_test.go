package tracker

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// shop knows every key, on one board.
type shop struct {
	Source
	name string
	at   time.Time
}

func (s shop) Changed() time.Time { return s.at }

func (s shop) Boards(context.Context) ([]Board, error) { return nil, nil }

func (s shop) Home(string, string, string) (Home, bool) {
	return Home{Board: "mine", Space: map[bool]string{true: "deep"}[s.name == "b"]}, true
}

func TestTheProjectOfAFolder(t *testing.T) {
	dir := RealFolder(t.TempDir())
	in := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	for _, err := range []error{
		os.MkdirAll(in("a", "off", "b"), 0o700), os.MkdirAll(in("a", ".git", "worktrees", "w"), 0o700), os.MkdirAll(in("a", ".git", "worktrees", "t"), 0o700), os.MkdirAll(in("a", "off", "tree"), 0o700), os.MkdirAll(in("w", "sub"), 0o700),
		os.WriteFile(in("w", ".git"), []byte("gitdir: "+in("a", ".git", "worktrees", "w")+"\n"), 0o600),
		os.WriteFile(in("a", "off", "tree", ".git"), []byte("gitdir: ../../.git/worktrees/t\n"), 0o600),
		os.WriteFile(in("a", ".git", "worktrees", "w", "gitdir"), []byte(in("w", ".git")+"\n"), 0o600),
		os.WriteFile(in("a", ".git", "worktrees", "t", "gitdir"), []byte("../../../off/tree/.git\n"), 0o600),
		os.Symlink(in("a"), in("link")), os.Symlink(in("a", "off", "b"), in("w", "sub", "to")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	p := NewProjects([]Project{
		{Name: "a", Folder: in("link"), Source: shop{name: "a", at: now}}, {Name: "same", Folder: in("a")}, {Name: "off", Folder: in("a", "off")},
		{Name: "b", Folder: in("a", "off", "b"), Source: shop{name: "b", at: now.Add(-time.Hour)}}, {Name: "nowhere"},
	})
	find := p.Finder()
	for folder, want := range map[string]string{
		in("a"): "a", in("a", "x", "gone"): "a", in("link", "x"): "a", in("w", "sub"): "a", in("a", "off"): "", in("a", "off", "x"): "",
		in("a", "off", "b", "c"): "b", in("a", "off", "tree"): "a", in("other"): "", in("w", "sub", "to") + "/..": "", "": "", in("ab"): "",
	} {
		for range 2 {
			if got, ok := find(folder); ok != (want != "") || ok && got.Name != want {
				t.Errorf("%s: %q %v", folder, got.Name, ok)
			}
		}
	}
	if len(p.WithTickets()) != 2 || !p.Changed().Equal(now) {
		t.Errorf("%+v %v", p.WithTickets(), p.Changed())
	}
	for name, want := range map[string]Reason{"off": NotFound, "gone": NotFound, "": Invalid} {
		if _, err := p.Named(name); err == nil || As(err).Reason != want {
			t.Errorf("%q: %v", name, err)
		}
	}
	a, _ := p.Named("a")
	b, _ := p.Named("b")
	one, _ := a.Home("", "AB-1", "")
	two, _ := b.Home("", "AB-1", "")
	if one.Space != "a" || one.Project != "a" || one.Folder != in("link") || two.Space != "b/deep" {
		t.Errorf("%+v %+v", one, two)
	}
	var none *Projects
	if _, ok := none.Of(dir); ok || len(none.WithTickets()) != 0 || !none.Changed().IsZero() {
		t.Error("a project out of nothing")
	}
}
