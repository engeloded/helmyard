package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// The list of sessions and the tickets must say the same project for a folder.
func TestBothSayTheSameProjectForAFolder(t *testing.T) {
	dir := tracker.RealFolder(t.TempDir())
	in := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	// repo is a checkout outside the main folders, with worktrees outside every folder and inside another project's.
	worktree := func(at, name string) {
		t.Helper()
		own := in("repo", ".git", "worktrees", name)
		for _, err := range []error{
			os.MkdirAll(own, 0o700), os.MkdirAll(at, 0o700), os.WriteFile(filepath.Join(at, ".git"), []byte("gitdir: "+own+"\n"), 0o600),
			os.WriteFile(filepath.Join(own, "gitdir"), []byte(filepath.Join(at, ".git")+"\n"), 0o600), os.WriteFile(filepath.Join(own, "commondir"), []byte("../..\n"), 0o600),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, err := range []error{
		os.MkdirAll(in("shop"), 0o700), os.MkdirAll(in("big", "nested", "deep"), 0o700), os.MkdirAll(in("real"), 0o700), os.MkdirAll(in("both"), 0o700), os.MkdirAll(in("plain"), 0o700),
		os.Symlink(in("real"), in("link")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	worktree(in("away", "wt"), "away")
	worktree(in("big", "wt"), "inbig")
	worktree(in("big", "docs"), "docs")
	projects := []struct {
		name    string
		folders []string
		tickets bool
	}{
		{"first", []string{in("shop"), in("plain")}, false},
		{"big", []string{in("big"), in("both")}, false},
		{"shop", []string{in("repo", "lib"), in("big", "nested"), in("link"), in("gone"), in("both"), in("plain")}, true},
	}
	r := newRig(t)
	cfg := r.server.cfg.Config
	cfg.Projects, cfg.ProjectOrder = map[string]config.Project{}, nil
	var tracked []tracker.Project
	for _, p := range projects {
		cfg.Projects[p.name], cfg.ProjectOrder = config.Project{Folder: p.folders[0], Folders: p.folders[1:]}, append(cfg.ProjectOrder, p.name)
		one := tracker.Project{Name: p.name, Folder: p.folders[0], Folders: p.folders[1:]}
		if p.tickets {
			one.Source = twoShops{}
		}
		tracked = append(tracked, one)
	}
	r.server.cfg.Tickets = tracker.NewProjects(tracked)
	for folder, want := range map[string]string{
		in("shop", "src"): "first", in("big", "x"): "big", in("big", "nested"): "shop", in("big", "nested", "deep"): "shop",
		in("repo", "lib"): "shop", in("away", "wt", "lib"): "shop", in("big", "wt", "lib", "x"): "shop",
		// Only a part of the repository is in the project: the rest of a worktree is where it lies.
		in("repo"): "", in("away", "wt"): "", in("big", "docs", "text"): "big",
		in("real", "x"): "shop", in("link", "x"): "shop", in("gone", "x"): "shop",
		in("both"): "shop", in("plain"): "shop", in("away"): "", in("other"): "",
	} {
		if got := r.server.projectOf(folder); got != want {
			t.Errorf("the list: %s is of %q, want %q", folder, got, want)
		}
		if of, ok := r.server.cfg.Tickets.Of(folder); of.Name != want || ok != (want == "shop") {
			t.Errorf("the tickets: %s is of %q, want %q", folder, of.Name, want)
		}
	}
}

// Somebody can have a project for a worktree beside the one of its main checkout.
func TestAWorktreeCanBeAProjectOfItsOwn(t *testing.T) {
	dir := tracker.RealFolder(t.TempDir())
	repo, tree, second, inside := filepath.Join(dir, "repo"), filepath.Join(dir, "tree"), filepath.Join(dir, "second"), filepath.Join(dir, "repo", ".worktrees", "b")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "a"}, {"worktree", "add", "-q", "--detach", tree}, {"worktree", "add", "-q", "--detach", second}, {"worktree", "add", "-q", "--detach", inside}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	for _, order := range [][]string{{"main", "feature"}, {"feature", "main"}} {
		r := newRig(t)
		cfg := r.server.cfg.Config
		cfg.Projects, cfg.ProjectOrder = map[string]config.Project{"main": {Folder: repo}, "feature": {Folder: tree, Folders: []string{inside}}}, order
		for folder, want := range map[string]string{repo: "main", tree: "feature", second: "main", inside: "feature"} {
			if got := r.server.projectOf(folder); got != want {
				t.Errorf("%v: %s is of %q, want %q", order, folder, got, want)
			}
		}
	}
	// The main checkout is gone, and the worktree is still there.
	if err := os.RemoveAll(repo); err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.server.cfg.Config.Projects, r.server.cfg.Config.ProjectOrder = map[string]config.Project{"all": {Folder: dir}, "feature": {Folder: tree}}, []string{"all", "feature"}
	if got := r.server.projectOf(tree); got != "feature" {
		t.Errorf("without its main checkout it is of %q", got)
	}
}

func TestAProjectsOtherFoldersAreOffered(t *testing.T) {
	dir := t.TempDir()
	main, other := filepath.Join(dir, "main"), filepath.Join(dir, "other")
	for _, folder := range []string{filepath.Join(main, "a", ".git"), filepath.Join(other, ".git"), filepath.Join(main, "inner", "b", ".git")} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r := newRig(t)
	cfg := r.server.cfg.Config
	cfg.Projects = map[string]config.Project{"P": {Folder: main, Folders: []string{other, filepath.Join(main, "inner"), filepath.Join(dir, "deleted")}}}
	cfg.ProjectOrder, r.server.cfg.Home = []string{"P"}, dir
	var got choiceAnswer
	r.readInto("/api/folders/choices", &got)
	want := []string{main, other, filepath.Join(main, "inner"), dir}
	if !slices.Equal(got.Folders, want) {
		t.Errorf("%q", got.Folders)
	}
	var paths []string
	for _, one := range got.Details {
		paths = append(paths, one.Path)
		if one.Path != dir && one.Project != "P" {
			t.Errorf("%+v", one)
		}
	}
	all := append(slices.Clone(want), filepath.Join(main, "a"), filepath.Join(main, "inner", "b"))
	slices.Sort(paths)
	slices.Sort(all)
	if !slices.Equal(paths, all) {
		t.Errorf("%q", paths)
	}
	var home Home
	r.readInto("/api/home", &home)
	var used []string
	for _, p := range home.Projects {
		used = append(used, p.Folder+" "+p.Key)
	}
	if !slices.Equal(used, []string{main + " P", other + " P", filepath.Join(main, "inner") + " P"}) {
		t.Errorf("%q", used)
	}
}

func TestATicketIsSuggestedWhereItWasWorkedOn(t *testing.T) {
	base := t.TempDir()
	north, side, gone := filepath.Join(base, "north"), filepath.Join(base, "side"), filepath.Join(base, "gone")
	for _, folder := range []string{north, side} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r := newRigOf(t, func(c string) string {
		return strings.Replace(c, "folder: ", "folders: ["+side+", "+gone+"]\n    folder: ", 1)
	}, sideShop{})
	prompt := func() string {
		_, raw := r.call("POST", "/api/actions/all/prompt", `{"ticket_project":"AB","ticket_key":"AB-1","ticket_board":"north"}`)
		return raw
	}
	add := func(id, cwd string, age int) {
		r.add(id, func(s *store.Session) {
			s.TicketKey, s.Cwd, s.CreatedAt = "AB-1", cwd, r.now().Add(-time.Duration(age)*time.Hour)
		})
	}
	if raw := prompt(); !strings.Contains(raw, `"cwd":"/north"`) {
		t.Error("no session:", raw)
	}
	add("old", side, 2)
	add("gone", gone, 1)
	add("elsewhere", "/", 0)
	r.crash("old")
	if raw := prompt(); !strings.Contains(raw, `"cwd":"`+side+`"`) {
		t.Error(raw)
	}
	// A start in a folder of no project is told where it can be.
	if status, raw := r.call("POST", "/api/sessions", `{"ticket_project":"AB","ticket_key":"AB-1","cwd":"/","prompt":"x"}`); status != 400 || !strings.Contains(raw, "not in project AB") {
		t.Error(status, raw)
	}
}

// sideShop has the board north for every folder.
type sideShop struct{ twoShops }

func (s sideShop) Home(board, key, folder string) (tracker.Home, bool) {
	if board == "" && folder != "" {
		board = "north"
	}
	return s.twoShops.Home(board, key, folder)
}

func TestAFolderOfOnesOwnIsNoForeignTicket(t *testing.T) {
	c := &config.Config{Projects: map[string]config.Project{
		"AB": {Folder: "/w/ab", Folders: []string{"/w/cd"}, Tasks: config.Tasks{Mode: config.TasksJira}},
		"CD": {Folder: "/w/cd"}, "EF": {Folder: "/w/ef", Folders: []string{"/w/ab"}},
	}}
	if ForeignTicket(c, "AB", "CD-1") != "" || ForeignTicket(c, "AB", "EF-1") != "EF" {
		t.Error("foreign")
	}
}
