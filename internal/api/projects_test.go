package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestTheLiveListSaysTheProjectOfEachSession(t *testing.T) {
	r := newRig(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	r.check(err)
	shop, web, site := filepath.Join(root, "shop"), filepath.Join(root, "shop", "web"), filepath.Join(root, "site")
	for _, dir := range []string{web, site} {
		r.check(os.MkdirAll(dir, 0o700))
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = shop
		// Not the test's own environment, which in a git hook names another repository.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	writeFile(t, filepath.Join(web, "a"), "x")
	git("init", "-q")
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "x")
	tree := filepath.Join(root, "elsewhere")
	git("worktree", "add", "-q", "--detach", tree)
	r.server.cfg.Config.Projects = map[string]config.Project{"shop": {Folder: shop}, "web": {Folder: web}, "site": {Folder: site}, "none": {}}
	r.server.cfg.Config.ProjectOrder = []string{"shop", "web", "site", "none"}

	in := func(id, cwd string, change ...func(*store.Session)) {
		r.add(id, append(change, func(s *store.Session) { s.Cwd = cwd })...)
	}
	in("held", filepath.Join(shop, "gone"))
	in("deepest", web)
	in("tree", tree)
	in("treeweb", filepath.Join(tree, "web"))
	in("treegone", filepath.Join(tree, "web", "no", "such"))
	in("beside", shop+"-old")
	in("boss", site)
	in("helper", web, func(s *store.Session) { s.ParentSessionID = "boss" })
	r.check(r.server.Refresh(0))

	got := map[string]string{}
	for _, one := range r.server.feed.current().Sessions {
		got[one.ID] = one.Project
	}
	for id, want := range map[string]string{"held": "shop", "deepest": "web", "tree": "shop", "treeweb": "web", "treegone": "web", "beside": "", "boss": "site", "helper": "site"} {
		if got[id] != want {
			t.Errorf("%s is in %q, want %q", id, got[id], want)
		}
	}
	if folders := r.server.feed.current().Projects; len(folders) != 3 || folders[0].Name != "shop" {
		t.Errorf("projects: %v", folders)
	}
}
