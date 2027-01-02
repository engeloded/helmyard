package daemon

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/tracker/github/ghtest"
	engine "github.com/engeloded/sessionbay/tasks"
)

// The program gh is found and runs as the daemon calls it, and names the group of a session.
func TestGitHubThroughTheDaemon(t *testing.T) {
	r := newRig(t)
	world := filepath.Join(r.dir, "world.json")
	t.Setenv(ghtest.WorldEnv, world)
	self, err := os.Executable()
	r.check(err)
	r.check(os.Symlink(self, filepath.Join(r.dir, "bin", "gh")))
	r.check(ghtest.Update(world, func(w *ghtest.World) {
		*w = ghtest.World{Login: "ann", Users: []string{"ann"}, Repos: []*ghtest.Repo{{Name: "demo/shop", Permission: "WRITE"}},
			Issues: []*ghtest.Issue{{Repo: "demo/shop", Number: 4, Title: "marker-title", People: []string{"ann"}, Updated: "2026-01-01T00:00:04Z"}}}
	}))
	r.tasks("experimental: {github: true}\nprojects: {shop: {folder: " + filepath.Join(r.dir, "work") + ", tasks: {mode: github, boards: [demo/shop]}}}\n")
	d, stop := r.serve()
	defer stop()
	if _, raw := r.get(d, "/api/tasks?project=shop"); !strings.Contains(raw, `"id":"demo/shop"`) || strings.Contains(raw, `"problem"`) {
		t.Error(raw)
	}
	if _, raw := r.get(d, "/api/tasks/tickets?project=shop&board=demo/shop"); !strings.Contains(raw, "marker-title") {
		t.Error(raw)
	}
	r.check(ghtest.Update(world, func(w *ghtest.World) {
		if len(w.Wrong) > 0 || w.Writes > 0 {
			t.Errorf("%q, %d writes", w.Wrong, w.Writes)
		}
	}))
}

func TestSessionBayTasksThroughTheDaemon(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	r := newRig(t)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	r.opts.Tasks = &tasks.Tasks{DataDir: r.opts.DataDir, ConfigDir: filepath.Join(r.dir, "config"), Engine: engine.Files,
		Run: service.Run, LookPath: exec.LookPath, Out: io.Discard}
	r.check(r.opts.Tasks.Install(context.Background(), false))
	work, err := filepath.EvalSymlinks(filepath.Join(r.dir, "work"))
	r.check(err)
	for _, args := range [][]string{
		{"project", "add", "shop", "--root", work, "--prefix", "SHOP", "--database"},
		{"--project", "shop", "create", "--title", "marker-title", "--type", "Task", "--priority", "P1", "--component", "web", "--effort", "S"},
	} {
		start, err := r.opts.Tasks.Start(context.Background(), args, os.Environ())
		r.check(err)
		cmd := exec.Command(start.Program, start.Args[1:]...)
		cmd.Env, cmd.Dir = start.Env, r.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%q: %v %s", args, err, out)
		}
	}
	r.tasks("experimental: {tasks: true}\nprojects: {store: {folder: " + filepath.Join(r.dir, "work") + ", tasks: {mode: builtin}}}\n")
	d, stop := r.serve()
	defer func() { stop() }()
	_, err = d.Store().CreateLaunch(store.Session{ID: "a", Agent: "wrapped", Harness: store.HarnessClaude, PermissionMode: store.PermissionAsk,
		Cwd: work, TmuxSession: "sessionbay-a", ConversationID: "c", TicketKey: "SHOP-001"},
		store.Run{ID: "run", SessionID: "a", Kind: store.RunLaunch, Argv: []string{"claude"}, ConversationID: "c"}, nil)
	r.check(err)
	_, raw := r.get(d, "/api/tasks/tickets?project=store&board=shop")
	if !strings.Contains(raw, "marker-title") || !strings.Contains(raw, `"session_ids":["a"]`) {
		t.Error(raw)
	}
	r.waitFor("the ticket's title on its group", func() bool {
		_, raw := r.get(d, "/api/sessions/derived")
		return strings.Contains(raw, `"key":"ticket:store/shop/SHOP-001"`) && strings.Contains(raw, `"title":"marker-title"`)
	})
	// The link has no project, like one of an older version. The next start names it.
	if row, err := d.Store().GetSession("a"); err != nil || row.TicketProject != "" {
		t.Fatalf("%q, %v", row.TicketProject, err)
	}
	stop()
	d, stop = r.serve()
	if row, err := d.Store().GetSession("a"); err != nil || row.TicketProject != "store" {
		t.Errorf("%q, %v", row.TicketProject, err)
	}
}

// The name of the data folder is no pattern.
func TestCachesOfOtherFoldersStay(t *testing.T) {
	dir := t.TempDir()
	ours, theirs := filepath.Join(dir, "[ab]"), filepath.Join(dir, "a")
	for _, folder := range []string{ours, theirs} {
		if err := errors.Join(os.Mkdir(folder, 0o700), os.WriteFile(filepath.Join(folder, "jira-cache-x.json"), nil, 0o600), os.WriteFile(filepath.Join(folder, "jira-cache-y.json"), nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if err := (&Daemon{dataDir: ours}).removeCaches([]string{"jira-cache-x.json"}); err != nil {
		t.Fatal(err)
	}
	for file, stays := range map[string]bool{filepath.Join(ours, "jira-cache-x.json"): true, filepath.Join(ours, "jira-cache-y.json"): false, filepath.Join(theirs, "jira-cache-y.json"): true} {
		if _, err := os.Stat(file); (err == nil) != stays {
			t.Errorf("%s: %v", file, err)
		}
	}
}
