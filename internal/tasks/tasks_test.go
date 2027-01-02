package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	engine "github.com/engeloded/sessionbay/tasks"
)

// rig is a home with a space in its name and a fake Python.
type rig struct {
	*Tasks
	t       *testing.T
	home    string
	out     *strings.Builder
	calls   []string
	version string            // what every Python says it is
	fails   map[string]string // what is printed by the failing command that holds the key
}

func files(content string) fstest.MapFS {
	return fstest.MapFS{
		startFile: {Data: []byte("start " + content)}, packageList: {Data: []byte("list")},
		"sessionbay_tasks/cli.py": {Data: []byte("cli")},
	}
}

func newRig(t *testing.T) *rig {
	home := filepath.Join(t.TempDir(), "a home")
	r := &rig{t: t, home: home, out: &strings.Builder{}, version: "3 13", fails: map[string]string{}}
	r.Tasks = &Tasks{
		DataDir: filepath.Join(home, "data"), ConfigDir: filepath.Join(home, "config"),
		Engine: files("one"), Run: r.run, LookPath: r.look, Out: r.out,
	}
	r.write(r.python(), "")
	return r
}

func (r *rig) python() string { return filepath.Join(r.home, "bin", "python3") }

func (r *rig) look(name string) (string, error) {
	path := filepath.Join(r.home, "bin", name)
	_, err := os.Stat(path)
	return path, err
}

func (r *rig) run(ctx context.Context, name string, args ...string) (string, error) {
	call := strings.Join(append([]string{filepath.Base(name)}, args...), " ")
	r.calls = append(r.calls, call)
	if _, err := os.Stat(name); err != nil {
		return "", err
	}
	for part, printed := range r.fails {
		if strings.Contains(call, part) {
			return printed, errors.New("exit status 1")
		}
	}
	switch {
	case strings.Contains(call, "version_info"):
		return r.version + " " + name + "\n", nil
	case strings.Contains(call, "-m venv"):
		r.write(environment(args[len(args)-1]).python(), "")
	}
	return "", ctx.Err()
}

func (r *rig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) write(path, content string) {
	r.t.Helper()
	r.check(os.MkdirAll(filepath.Dir(path), 0o700))
	r.check(os.WriteFile(path, []byte(content), 0o700))
}

func (r *rig) install(mcp bool) error {
	r.calls = nil
	return r.Install(context.Background(), mcp)
}

func (r *rig) start(args ...string) (Start, error) {
	r.calls = nil
	return r.Start(context.Background(), args, []string{"A=1", settingsEnv + "=other", boardsEnv + "=other", serverEnv + "=1"})
}

func (r *rig) refused(err error, words string) {
	r.t.Helper()
	if err == nil || !strings.Contains(err.Error(), words) {
		r.t.Errorf("%v does not say %q", err, words)
	}
}

func (r *rig) called(part string) bool {
	return slices.ContainsFunc(r.calls, func(call string) bool { return strings.Contains(call, part) })
}

// tree is every file of the tasks folder with its content, without the records.
func (r *rig) tree() map[string]string {
	tree := map[string]string{}
	r.check(filepath.WalkDir(r.path(), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.Contains(path, installedDir) {
			return err
		}
		raw, err := os.ReadFile(path)
		tree[path] = string(raw)
		return err
	}))
	return tree
}

func (r *rig) stages() []string {
	found, _ := filepath.Glob(filepath.Join(r.path(), "*", stagePattern))
	return found
}

func TestInstallStartAndUninstall(t *testing.T) {
	r := newRig(t)
	_, err := r.start("list")
	r.refused(err, "sessionbay tasks install")
	if _, err := os.Stat(r.DataDir); err == nil {
		t.Error("asking made a folder")
	}

	r.check(r.install(false))
	if r.called("pip") || r.called("venv") {
		t.Errorf("the network was used: %q", r.calls)
	}
	start, err := r.start("--json", "create", "a b")
	r.check(err)
	if len(r.calls) > 0 {
		t.Errorf("a start runs %q", r.calls)
	}
	script := start.Args[2]
	if start.Program != r.python() || !slices.Equal(start.Args, []string{r.python(), "-I", script, "--json", "create", "a b"}) {
		t.Errorf("%q", start)
	}
	if raw, err := os.ReadFile(script); err != nil || string(raw) != "start one" {
		t.Errorf("%s: %q %v", script, raw, err)
	}
	want := []string{"A=1", settingsEnv + "=" + filepath.Join(r.ConfigDir, "tasks"), ownFoldersEnv + "=" + r.ConfigDir + ":" + r.DataDir, boardsEnv + "=" + filepath.Join(r.DataDir, "tasks", "boards"), serverEnv + "=0"}
	if !slices.Equal(start.Env, want) {
		t.Errorf("%q", start.Env)
	}

	before := r.tree()
	r.check(r.install(false))
	if !maps.Equal(before, r.tree()) {
		t.Error("a second install changed the files")
	}
	mine := filepath.Join(r.path(), "mine.db")
	r.write(mine, "board")
	for range 2 {
		r.check(r.Uninstall(context.Background()))
	}
	if entries, err := os.ReadDir(r.path()); err != nil || len(entries) != 1 {
		t.Errorf("%v %v", entries, err)
	}
	r.check(os.Remove(mine))
	r.check(r.Uninstall(context.Background()))
	if _, err := os.Stat(r.path()); err == nil {
		t.Error("the empty folder stays")
	}
	_, err = r.start("list")
	r.refused(err, "not installed")
}

func TestAnUpgradeUnpacksItselfAndTheOldProgramFindsItsOwn(t *testing.T) {
	r := newRig(t)
	r.check(r.install(true))
	old, err := r.start()
	r.check(err)

	r.Engine = files("two")
	if status, err := r.Status(); err != nil || !status.Installed || !status.MCP {
		t.Errorf("%+v %v", status, err)
	}
	r.check(os.Remove(filepath.Join(r.path(engineDir), filepath.Base(filepath.Dir(old.Args[2])), "sessionbay_tasks", "cli.py")))
	upgraded, err := r.start()
	r.check(err)
	if r.called("pip") || upgraded.Args[2] == old.Args[2] || upgraded.Program != old.Program {
		t.Errorf("%q %q", r.calls, upgraded)
	}

	// Another list of packages needs another environment, and only an install makes it.
	changed := files("three")
	changed[packageList] = &fstest.MapFile{Data: []byte("other list")}
	r.Engine = changed
	third, err := r.start("mcp")
	r.check(err)
	if third.Program != r.python() || r.called("pip") {
		t.Errorf("%q %q", third, r.calls)
	}

	r.Engine = files("one")
	r.fails["-c"] = "no network and no Python to ask"
	again, err := r.start()
	r.check(err)
	if len(r.calls) != 0 || again.Args[2] != old.Args[2] || again.Program != old.Program {
		t.Errorf("%q", again)
	}
	delete(r.fails, "-c")
	r.check(r.install(false)) // a folder that lacks a file is made again
	if _, err := os.Stat(filepath.Join(filepath.Dir(old.Args[2]), "sessionbay_tasks", "cli.py")); err != nil {
		t.Error(err)
	}
}

func TestPython(t *testing.T) {
	r := newRig(t)
	r.version = "3 10"
	r.refused(r.install(false), "Python 3.11 or later is needed ("+r.python()+" is Python 3.10)")
	r.version = "what"
	r.refused(r.install(false), "does not answer")
	r.check(os.Remove(r.python()))
	r.refused(r.install(false), "none was found")
	if _, err := os.Stat(r.DataDir); err == nil {
		t.Error("a refusal made a folder")
	}

	r.version = "3 14"
	r.write(filepath.Join(r.home, "bin", "python3.14"), "")
	r.check(r.install(false))
	r.check(os.Remove(filepath.Join(r.home, "bin", "python3.14")))
	_, err := r.start()
	r.refused(err, "is gone")
	if status, err := r.Status(); err != nil || !status.Missing {
		t.Errorf("%+v %v", status, err)
	}
	r.Engine = files("two")
	_, err = r.start()
	r.refused(err, "sessionbay tasks install")
}

func TestServerPackages(t *testing.T) {
	r := newRig(t)
	for part, words := range map[string]string{
		"-m venv": "python3-venv", "-m ensurepip": "python3-venv", "-m pip": "were not installed", askServer: "do not work",
	} {
		r.fails = map[string]string{part: "one\nthe last line"}
		err := r.install(true)
		r.refused(err, words)
		r.refused(err, "the last line")
		if left := r.stages(); len(left) > 0 {
			t.Errorf("%s: left %q", part, left)
		}
		start, err := r.start("board") // the engine works without its server
		if err != nil || start.Program != r.python() {
			t.Errorf("%s: %q %v", part, start, err)
		}
	}
	for _, part := range []string{"-m venv", "-m ensurepip", "-m pip"} {
		r.fails = map[string]string{part: "OSError: [Errno 28] Kein Platz\n1\n2\n3\n4\nthe last line"}
		err := r.install(true)
		r.refused(err, "the disk is full")
		if err != nil && strings.Contains(err.Error(), "python3-venv") || len(r.stages()) > 0 {
			t.Errorf("%s: %v, left %q", part, err, r.stages())
		}
	}
	r.fails = map[string]string{}
	r.check(r.install(true))
	for _, flag := range []string{"--require-hashes", "--only-binary :all:", "--no-deps"} {
		if !r.called(flag) {
			t.Errorf("pip runs without %s: %q", flag, r.calls)
		}
	}
	r.check(r.install(true))
	if r.called("pip") {
		t.Error("a complete environment was made again")
	}
	start, err := r.start("mcp")
	r.check(err)
	if !strings.HasPrefix(start.Program, r.path(mcpDir)) || !slices.Contains(start.Env, serverEnv+"=1") {
		t.Errorf("%q", start.Program)
	}

	// The same command is a newer Python now.
	r.version = "3 14"
	r.check(r.install(false))
	if status, err := r.Status(); err != nil || status.MCP {
		t.Errorf("%+v %v", status, err)
	}
	r.check(r.install(true))
	if entries, _ := os.ReadDir(r.path(mcpDir)); len(entries) != 2 {
		t.Errorf("a server that runs lost its files: %v", entries)
	}
}

func TestACutLeavesNothingThatCounts(t *testing.T) {
	r := newRig(t)
	r.write(filepath.Join(r.path(engineDir), ".new-1", startFile), "half")
	r.write(filepath.Join(r.path(mcpDir), ".new-2", "bin", "python"), "half")
	name, _, err := r.hashes()
	r.check(err)
	r.write(filepath.Join(r.enginePath(name), startFile), "start one") // unpacked, and no record
	_, err = r.start()
	r.refused(err, "not installed")
	r.check(r.install(true))
	if left := r.stages(); len(left) > 0 {
		t.Errorf("left %q", left)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.version = "3 14"
	if err := r.Install(ctx, true); err == nil {
		t.Error("a cancelled install succeeds")
	}
	r.write(r.recordPath(name), "{")
	_, err = r.start()
	r.refused(err, "cannot be read")
	r.version = "3 13"
	r.check(r.install(false))
	_, err = r.start()
	r.check(err)
}

func TestNothingIsDoneThroughLinks(t *testing.T) {
	r := newRig(t)
	r.check(r.install(true))
	other := filepath.Join(r.home, "other")
	r.write(filepath.Join(other, "mine"), "x")
	kept := r.path(engineDir)
	r.check(os.RemoveAll(kept))
	r.check(os.Symlink(other, kept))
	r.refused(r.install(false), "is not a folder")
	r.check(r.Uninstall(context.Background()))
	if _, err := os.Stat(filepath.Join(other, "mine")); err != nil || !strings.Contains(r.out.String(), "kept: "+kept) {
		t.Errorf("%v %s", err, r.out)
	}
	r.check(os.RemoveAll(r.path()))
	r.check(os.Symlink(other, r.path()))
	r.refused(r.install(false), "is not a folder")
	r.check(r.Uninstall(context.Background()))
	if _, err := os.Stat(filepath.Join(other, "mine")); err != nil {
		t.Error(err)
	}
}

func TestOneAtATime(t *testing.T) {
	r := newRig(t)
	entered, leave, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- r.locked(context.Background(), func() error { close(entered); <-leave; return os.Remove(r.path()) })
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := r.locked(ctx, func() error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("two at a time: %v", err)
	}
	// The next one waits for a folder that is removed, and must not work in that.
	next := make(chan error, 1)
	go func() {
		next <- r.locked(context.Background(), func() error { _, err := os.Stat(r.path()); return err })
	}()
	close(leave)
	r.check(<-done)
	r.check(<-next)
}

func TestSettingsFiles(t *testing.T) {
	folder := t.TempDir()
	// No two names differ in case alone: on a Mac they would be one file.
	for name, content := range map[string]string{
		"shop.json": `{"root": "/srv/shop"}`, "full.json": `{"version": 1, "root": "/x", "ids": {}}`,
		".shop.json.tmp-12": "{", ".shop.json.a1b2_c3d.tmp": "{", ".shop.json.mine.tmp": "x", ".shop.json.tmp": "x", "notes.json": `{"text": "mine"}`, "Store.json": `{"root": "/srv/shop"}`,
		"more.json": `{"root": "/x", "mine": 1}`, "broken.json": "{", "relative.json": `{"root": "x"}`, "board.db": "x",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Mkdir(filepath.Join(folder, "folder.json"), 0o700),
		os.Symlink(filepath.Join(folder, "shop.json"), filepath.Join(folder, "link.json"))); err != nil {
		t.Fatal(err)
	}
	names, err := SettingsFiles(folder)
	if want := []string{".shop.json.a1b2_c3d.tmp", ".shop.json.tmp-12", "full.json", "shop.json"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("%q %v", names, err)
	}
	if names, err := SettingsFiles(filepath.Join(folder, "none")); len(names) != 0 || err != nil {
		t.Errorf("%q %v", names, err)
	}
}

// What is written down on both sides has to be the same.
func TestTheEngineAgrees(t *testing.T) {
	read := func(name string) string {
		raw, err := fs.ReadFile(engine.Files, "sessionbay_tasks/"+name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	keys := map[string]bool{}
	for _, found := range regexp.MustCompile(`\btop\.\w+\("(\w+)"`).FindAllStringSubmatch(read("settings.py"), -1) {
		keys[found[1]] = true
	}
	if !maps.Equal(keys, settingsKeys) {
		t.Errorf("settings.py takes %v", slices.Sorted(maps.Keys(keys)))
	}
	projects := read("projects.py")
	for _, name := range []string{settingsEnv, ownFoldersEnv, boardsEnv, serverEnv} {
		if !strings.Contains(projects, fmt.Sprintf("%q", name)) {
			t.Errorf("projects.py does not read %s", name)
		}
	}
	if list, err := fs.ReadFile(engine.Files, packageList); err != nil || strings.Count(string(list), "==") < 5 {
		t.Errorf("%v: %s", err, list)
	}
	if _, err := fs.Stat(engine.Files, "sessionbay_tasks/__init__.py"); err != nil {
		t.Error(err)
	}
}

// The same versions are installed everywhere, also after one list was changed.
func TestThePackageListsAgree(t *testing.T) {
	versions := func(goos string) []string {
		list, err := fs.ReadFile(engine.Files, packageListOn(goos))
		if err != nil {
			t.Fatal(err)
		}
		return regexp.MustCompile(`(?m)^[^ #]+==[^ ]+`).FindAllString(string(list), -1)
	}
	linux, mac := versions("linux"), versions("darwin")
	if len(linux) < 5 || !slices.Equal(linux, mac) {
		t.Errorf("linux %q, macOS %q", linux, mac)
	}
}

func TestPlaces(t *testing.T) {
	folder := t.TempDir()
	for name, content := range map[string]string{
		"a.json":            `{"root": "/srv/a"}`,
		"b.json":            `{"root": "/srv/b", "files": {"folder": "doc/tickets"}}`,
		"c.json":            `{"root": "/srv/c", "backend": "sqlite", "sqlite": {"path": "/db/c.db"}, "publish": {"remote": "https://me:pw@git.example/c.git?x=pw"}}`,
		"d.json":            `{"root": "/srv/d", "backend": "sqlite", "sqlite": {"path": "/db/d.db"}, "publish": {"remote": "ssh://git@git.example/d.git"}}`,
		"e.json":            `{"root": "/srv/e", "backend": "sqlite", "sqlite": {"path": "/db/e.db"}, "publish": {"remote": "me:pw@git.example:e.git"}}`,
		".a.json.tmp-1":     "{",
		"not-settings.json": `{"mine": 1}`,
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Places(folder)
	want := []Place{
		{Project: "a", Board: "/srv/a/tasks"},
		{Project: "b", Board: "/srv/b/doc/tickets"},
		{Project: "c", Board: "/db/c.db", Publish: "https://git.example/c.git", Database: true},
		{Project: "d", Board: "/db/d.db", Publish: "ssh://git@git.example/d.git", Database: true},
		{Project: "e", Board: "/db/e.db", Publish: "git.example:e.git", Database: true},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v %v", got, err)
	}
}
