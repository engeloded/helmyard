package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tasks"
)

func (r *rig) withTasks() {
	p := r.paths()
	r.host.Tasks = &tasks.Tasks{DataDir: p.data, ConfigDir: p.configDir, Out: r.out}
	for _, name := range tasks.Folders {
		r.write(filepath.Join(p.data, "tasks", name, "x"), "engine")
	}
	r.write(filepath.Join(p.configDir, "tasks", "shop.json"), `{"root": "/srv/shop"}`)
}

func TestUninstallRemovesTheTicketEngineAndKeepsTheProjects(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.withTasks()
	p := r.paths()
	r.check(r.uninstall(Removal{}))
	if r.exists(filepath.Join(p.data, "tasks")) {
		t.Error("the engine is left")
	}
	if !r.exists(filepath.Join(p.configDir, "tasks", "shop.json")) {
		t.Error("a project's settings are gone")
	}
}

func TestPurgeRemovesProjectSettingsAndNoBoard(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.withTasks()
	p := r.paths()
	mine := []string{
		filepath.Join(p.data, "tasks", "board.db"), filepath.Join(p.configDir, "tasks", "notes.json"),
		filepath.Join(p.configDir, "tasks", "engine", "mine"),
	}
	for _, path := range mine {
		r.write(path, "mine")
	}
	r.check(r.purge("delete\n"))
	out := r.out.String()
	for _, path := range mine {
		if r.read(path) != "mine" || !strings.Contains(out, "left: "+path) && !strings.Contains(out, "left: "+filepath.Dir(path)) {
			t.Errorf("%s is gone or not named:\n%s", path, out)
		}
	}
	if r.exists(filepath.Join(p.configDir, "tasks", "shop.json")) || r.exists(filepath.Join(p.data, "tasks", "engine")) {
		t.Errorf("something is left:\n%s", out)
	}
	if !strings.Contains(out, "shop.json") {
		t.Errorf("not shown before:\n%s", out)
	}
	for _, path := range mine {
		r.check(os.RemoveAll(path))
	}
	r.check(os.RemoveAll(filepath.Join(p.configDir, "tasks", "engine")))
	r.check(r.purge("delete\n"))
	for _, dir := range []string{p.data, p.configDir} {
		if r.exists(dir) {
			t.Errorf("%s is left:\n%s", dir, r.out)
		}
	}
}

func TestNeitherUninstallNorPurgeTakesABoardAlong(t *testing.T) {
	for _, purge := range []bool{false, true} {
		r := newRig(t)
		r.check(r.install())
		r.withTasks()
		p := r.paths()
		boards := filepath.Join(p.data, "tasks", "boards")
		board := filepath.Join(boards, "shop.db")
		r.write(board, "tickets")
		cache := filepath.Join(boards, "shop.publish", "pass.lock")
		r.write(cache, "locks")
		if purge {
			r.check(r.purge("delete\n"))
			if out := r.out.String(); !strings.Contains(out, "left: "+boards) || !strings.Contains(out, "stays: boards") {
				t.Errorf("not named:\n%s", out)
			}
		} else {
			r.check(r.uninstall(Removal{}))
		}
		if r.read(cache) != "locks" {
			t.Errorf("what publishing keeps is gone, purge %v", purge)
		}
		if r.read(board) != "tickets" {
			t.Errorf("the board is gone, purge %v", purge)
		}
		if r.exists(filepath.Join(p.data, "tasks", "engine")) {
			t.Error("the engine is left")
		}
	}
}

func TestPurgeDoesNotFollowALinkedTasksFolder(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	p := r.paths()
	other := filepath.Join(r.home, "other")
	r.write(filepath.Join(other, "engine", "mine"), "x")
	r.write(filepath.Join(other, "shop.json"), `{"root": "/srv/shop"}`)
	r.host.Tasks = &tasks.Tasks{DataDir: p.data, ConfigDir: p.configDir, Out: r.out}
	for _, dir := range []string{p.data, p.configDir} {
		r.check(os.MkdirAll(dir, 0o700))
		r.check(os.Symlink(other, filepath.Join(dir, "tasks")))
	}
	r.check(r.purge("delete\n"))
	if !r.exists(filepath.Join(other, "engine", "mine")) || !r.exists(filepath.Join(other, "shop.json")) {
		t.Errorf("deleted through a link:\n%s", r.out)
	}
}
