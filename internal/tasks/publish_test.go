package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/service"
	engine "github.com/engeloded/sessionbay/tasks"
)

// boards is a rig with a publisher whose processes are only noted.
type boards struct {
	*rig
	*Publisher
	started []string
	ends    []func(error)
	refuse  error
}

func newBoards(t *testing.T) *boards {
	b := &boards{rig: newRig(t)}
	b.Publisher = &Publisher{Tasks: b.rig.Tasks, Env: os.Environ, Spawn: func(start Start, done func(error)) error {
		if b.refuse != nil {
			return b.refuse
		}
		b.started = append(b.started, strings.Join(start.Args[3:], " "))
		b.ends = append(b.ends, done)
		return nil
	}}
	b.check(b.install(false))
	return b
}

func (b *boards) file(name string) string {
	return filepath.Join(SettingsDir(b.ConfigDir), name+".json")
}

func (b *boards) board(name string) string {
	return filepath.Join(b.DataDir, "tasks", "boards", name+".db")
}

// project writes settings, and a database that knows them when nothing waits.
func (b *boards) project(name string, more map[string]any) {
	b.t.Helper()
	settings := map[string]any{"root": "/srv/shop", "backend": "sqlite", "sqlite": map[string]string{"path": b.board(name)},
		"publish": map[string]string{"remote": "/srv/tickets.git", "branch": "main"}}
	for key, value := range more {
		settings[key] = value
	}
	raw, err := json.Marshal(settings)
	b.check(err)
	b.write(b.file(name), string(raw))
	b.check(os.MkdirAll(filepath.Dir(b.board(name)), 0o700))
	b.do(name, `PRAGMA user_version = `+strconv.Itoa(boardVersion),
		`CREATE TABLE publication (gap_at TEXT, seen TEXT)`, `CREATE TABLE queued_changes (change INTEGER)`,
		`INSERT INTO publication VALUES ('', '`+settingsDigest(name, raw)+`')`)
}

func (b *boards) do(name string, statements ...string) {
	b.t.Helper()
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(b.board(name), " ", "%20"))
	b.check(err)
	for _, statement := range statements {
		_, err := db.Exec(statement)
		b.check(err)
	}
	b.check(db.Close())
}

// look returns how many processes one look started.
func (b *boards) look() int {
	b.t.Helper()
	before := len(b.started)
	b.check(b.Look(context.Background()))
	return len(b.started) - before
}

func (b *boards) endAll(err error) {
	for _, end := range b.ends {
		end(err)
	}
	b.ends = nil
}

func TestOnlyWhatWaitsIsStarted(t *testing.T) {
	b := newBoards(t)
	if b.look() != 0 {
		t.Error("started without a project")
	}
	b.project("shop", nil)
	b.write(b.file("files"), `{"root": "/srv/files", "publish": {"remote": "/srv/x.git"}}`)
	b.project("off", map[string]any{"publish": nil})
	b.write(b.file("off"), strings.Replace(string(must(os.ReadFile(b.file("off")))), `"publish":null,`, "", 1))
	b.calls = nil
	if b.look() != 0 || len(b.calls) != 0 {
		t.Errorf("nothing waits, and yet %q %q", b.started, b.calls)
	}

	b.do("shop", `INSERT INTO queued_changes VALUES (1)`)
	if b.look() != 1 || b.started[0] != "--project shop publish --background" {
		t.Errorf("a change waits: %q", b.started)
	}
	if b.look() != 0 {
		t.Error("the last one still runs")
	}
	b.endAll(nil)
	if b.look() != 1 {
		t.Error("it still waits")
	}
	b.endAll(nil)
	b.do("shop", `DELETE FROM queued_changes`)
	if b.look() != 0 {
		t.Error("nothing waits any more")
	}
	b.do("shop", `UPDATE publication SET gap_at = '2026-01-01 00:00:00'`)
	if b.look() != 1 {
		t.Error("a gap waits")
	}
}

func must(raw []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return raw
}

func TestOtherSettingsAreLookedAt(t *testing.T) {
	b := newBoards(t)
	b.project("shop", nil)
	real := b.file("shop") + ".real"
	b.check(os.Rename(b.file("shop"), real))
	b.check(os.Symlink(real, b.file("shop")))
	if b.look() != 0 {
		t.Error("a link to the same settings")
	}
	b.write(real, strings.Replace(string(must(os.ReadFile(real))), "main", "other", 1))
	if b.look() != 1 {
		t.Error("the settings behind the link are others")
	}
}

func TestABoardThatCannotBeRead(t *testing.T) {
	for name, harm := range map[string]func(*boards){
		"missing":       func(b *boards) { b.check(os.Remove(b.board("shop"))) },
		"other version": func(b *boards) { b.do("shop", `PRAGMA user_version = 2`) },
		"no database":   func(b *boards) { b.write(b.board("shop"), "nothing of the kind") },
	} {
		b := newBoards(t)
		b.project("shop", nil)
		harm(b)
		if b.look() != 1 {
			t.Errorf("%s: the engine was not asked", name)
		}
		if _, err := os.Stat(b.board("shop")); name == "missing" && !errors.Is(err, fs.ErrNotExist) {
			t.Error("the look made a database")
		}
	}
}

func TestSettingsUnreadableForAWhile(t *testing.T) {
	b := newBoards(t)
	b.project("shop", nil)
	b.project("other", nil)
	b.do("other", `INSERT INTO queued_changes VALUES (1)`)
	raw := string(must(os.ReadFile(b.file("shop"))))
	b.write(b.file("shop"), "{")
	b.refused(b.Look(context.Background()), "project shop")
	if len(b.started) != 1 {
		t.Errorf("the other project: %q", b.started)
	}
	b.write(b.file("shop"), raw)
	b.do("shop", `INSERT INTO queued_changes VALUES (1)`)
	if b.look() != 1 {
		t.Error("it is not looked at any more")
	}
}

func TestAnEngineThatIsNotThereOrFails(t *testing.T) {
	b := newBoards(t)
	b.project("shop", nil)
	b.do("shop", `INSERT INTO queued_changes VALUES (1)`)
	b.check(b.Uninstall(context.Background()))
	if b.look() != 0 {
		t.Error("started without an engine")
	}
	b.check(b.install(false))
	b.refuse = errors.New("no such program")
	b.refused(b.Look(context.Background()), "no such program")
	b.refuse = nil
	if b.look() != 1 {
		t.Error("a start that failed counts as one that runs")
	}
	b.endAll(errors.New("exit status 1"))
	b.refused(b.Look(context.Background()), "project shop: publish: exit status 1")
	if len(b.started) != 2 {
		t.Errorf("it is tried again: %q", b.started)
	}
}

func TestAProcessApart(t *testing.T) {
	const file = "SESSIONBAY_TEST_APART"
	if out := os.Getenv(file); out != "" { // the process itself
		folder, _ := os.Getwd()
		session, _ := unix.Getsid(0)
		_ = os.WriteFile(out, fmt.Appendf(nil, "%s %v", folder, session == os.Getpid()), 0o600)
		os.Exit(3)
	}
	out, ended := filepath.Join(t.TempDir(), "out"), make(chan error, 1)
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	err = spawnApart(Start{Program: program, Args: []string{program, "-test.run=^TestAProcessApart$"}, Env: []string{file + "=" + out}},
		func(err error) { ended <- err })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err == nil || err.Error() != "exit status 3" {
			t.Errorf("%v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("it did not end")
	}
	if said := string(must(os.ReadFile(out))); said != "/ true" {
		t.Errorf("%q", said)
	}
}

// realRig is the real engine in real processes, with a board published to a repository beside it.
type realRig struct {
	t            *testing.T
	home, remote string
	engine       *Tasks
	publisher    *Publisher
	// ended has the end of each process that a look started. The publisher does not know it yet.
	ended chan func() error
}

func newRealRig(t *testing.T) *realRig {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip(err)
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &realRig{t: t, home: home, remote: filepath.Join(home, "remote.git")}
	r.engine = &Tasks{DataDir: filepath.Join(home, "data"), ConfigDir: filepath.Join(home, "config"), Engine: engine.Files,
		Run: service.Run, LookPath: exec.LookPath, Out: io.Discard}
	r.ended = make(chan func() error, 1)
	r.publisher = &Publisher{Tasks: r.engine, Env: os.Environ, Spawn: func(start Start, done func(error)) error {
		return spawnApart(start, func(err error) { r.ended <- func() error { done(err); return err } })
	}}

	// No push leaves the folder: the guard of the engine's own tests is in front of Git.
	guard := string(must(os.ReadFile("../../tasks/tests/guarded_git.sh")))
	refused, bin := filepath.Join(home, "refused"), filepath.Join(home, "bin")
	r.ok(os.Mkdir(bin, 0o700))
	r.ok(os.WriteFile(filepath.Join(bin, "git"),
		[]byte(strings.NewReplacer("@REAL@", git, "@ALLOWED@", home, "@REFUSED@", refused).Replace(guard)), 0o700))
	for name, value := range map[string]string{"HOME": home, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
		"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH")} {
		t.Setenv(name, value)
	}
	t.Cleanup(func() {
		r.nothingRuns() // the last one can still be refused
		if said, err := os.ReadFile(refused); err == nil {
			t.Errorf("a push was refused: %s", said)
		}
	})

	r.ok(r.engine.Install(t.Context(), false))
	r.ok(os.Mkdir(filepath.Join(home, "shop"), 0o700))
	r.ok(exec.CommandContext(t.Context(), "git", "init", "-q", "--bare", "-b", "main", r.remote).Run())
	r.run(0, "project", "add", "shop", "--root", filepath.Join(home, "shop"), "--prefix", "SHOP", "--database")
	r.run(0, "project", "publish", "shop", "--remote", r.remote, "--private", "--onto", "none", "--apply")
	return r
}

// nothingRuns waits for the processes of the writes, which end by themselves.
func (r *realRig) nothingRuns() {
	r.t.Helper()
	var left []procfs.Process
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		var err error
		if left, err = procfs.WithEnv("HOME", r.home); err != nil {
			r.t.Fatal(err)
		}
		if len(left) == 0 {
			return
		}
	}
	r.t.Errorf("still running: %+v", left)
}

func (r *realRig) ok(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *realRig) command(args ...string) *exec.Cmd {
	r.t.Helper()
	start, err := r.engine.Start(r.t.Context(), args, os.Environ())
	r.ok(err)
	cmd := exec.CommandContext(r.t.Context(), start.Program, start.Args[1:]...)
	cmd.Env, cmd.Dir = start.Env, r.home
	return cmd
}

func (r *realRig) run(want int, args ...string) {
	r.t.Helper()
	cmd := r.command(args...)
	if out, _ := cmd.CombinedOutput(); cmd.ProcessState.ExitCode() != want {
		r.t.Fatalf("%q: %s", args, out)
	}
}

func (r *realRig) create(title string) {
	r.t.Helper()
	r.run(0, "--project", "shop", "create", "--type", "Task", "--priority", "P2", "--component", "x", "--effort", "S",
		"--title", title)
}

// createAlone is a write whose own process does not start, so that only a look can send it.
func (r *realRig) createAlone(title string) {
	r.t.Helper()
	cmd := r.command("--project", "shop", "create", "--type", "Task", "--priority", "P2", "--component", "x", "--effort", "S",
		"--title", title)
	at := slices.IndexFunc(cmd.Args, func(arg string) bool { return strings.HasSuffix(arg, "taskctl.py") })
	if at < 0 {
		r.t.Fatalf("another command: %q", cmd.Args)
	}
	code := "import sys; sys.path.insert(0, sys.argv.pop(1)); from sessionbay_tasks import cli, publish_process; " +
		"publish_process.start = lambda name: None; sys.exit(cli.main())"
	cmd.Args = append([]string{cmd.Args[0], "-B", "-c", code, filepath.Dir(cmd.Args[at])}, cmd.Args[at+1:]...)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("%v: %s", err, out)
	}
}

// look waits for the process that a look has to start. Its end is told only after the look, which
// would else return it at times.
func (r *realRig) look() error {
	r.t.Helper()
	r.ok(r.publisher.Look(r.t.Context()))
	select {
	case end := <-r.ended:
		return end()
	case <-time.After(60 * time.Second):
		r.t.Fatal("the look started nothing, or it did not end")
		return nil
	}
}

func (r *realRig) until(what string, true func() bool) {
	r.t.Helper()
	for end := time.Now().Add(20 * time.Second); !true(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatal(what)
		}
	}
}

// subjects are those of the branch's commits, the oldest first.
func (r *realRig) subjects() []string {
	out, _ := exec.CommandContext(r.t.Context(), "git", "--git-dir="+r.remote, "log", "--reverse", "--format=%s", "main").Output()
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// taken reports whether a process holds that lock of the board, and which file it is.
func (r *realRig) taken(name string) (bool, os.FileInfo) {
	r.t.Helper()
	var found []string
	r.ok(filepath.WalkDir(filepath.Join(r.home, "data"), func(path string, _ fs.DirEntry, err error) error {
		if strings.HasSuffix(path, filepath.Join("shop.publish", name+".lock")) {
			found = append(found, path)
		}
		return err
	}))
	if len(found) != 1 {
		r.t.Fatalf("%s.lock is in %q", name, found)
	}
	file, err := os.OpenFile(found[0], os.O_RDWR, 0)
	r.ok(err)
	defer file.Close()
	info, err := file.Stat()
	r.ok(err)
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil, info
}

// A change that no write could send is delivered by an ordinary look, also after the engine was
// removed and installed again.
func TestALookDelivers(t *testing.T) {
	r, ctx := newRealRig(t), t.Context()
	away := filepath.Join(r.home, "away.git")
	for i, title := range []string{"First", "Second"} {
		r.ok(os.Rename(r.remote, away))
		r.createAlone(title)
		if err := r.look(); err == nil {
			t.Error("it was sent to a repository that is away")
		}
		if i == 1 {
			r.ok(r.engine.Uninstall(ctx))
			_ = r.publisher.Look(ctx) // tells the failure of the last one, and starts nothing
			r.ok(r.engine.Install(ctx, false))
		}
		r.ok(os.Rename(away, r.remote))
		_ = r.publisher.ended() // the failure that the next look would tell
		r.ok(r.look())
		if got := r.subjects(); len(got) != i+2 || !strings.HasSuffix(got[i+1], "created: "+title) {
			t.Errorf("%q", got)
		}
	}
}

// The engine is replaced while its push is on the way. The new one waits for the same lock, and
// each change arrives once.
func TestANewEngineWaitsForThePushOfTheOldOne(t *testing.T) {
	r, ctx := newRealRig(t), t.Context()
	held, release := filepath.Join(r.home, "held"), filepath.Join(r.home, "go")
	hook := "#!/bin/sh\n[ -e " + held + " ] && exit 0\ntouch " + held + "\nn=0\n" +
		"while [ ! -e " + release + " ] && [ $n -lt 600 ]; do sleep 0.05; n=$((n+1)); done\n"
	r.ok(os.MkdirAll(filepath.Join(r.remote, "hooks"), 0o700))
	r.ok(os.WriteFile(filepath.Join(r.remote, "hooks", "pre-receive"), []byte(hook), 0o700))
	r.create("During")
	r.until("the push was not held", func() bool { _, err := os.Stat(held); return err == nil })
	busy, before := r.taken("pass")
	if !busy {
		t.Fatal("the push has no lock")
	}

	r.ok(r.engine.Uninstall(ctx))
	r.ok(r.engine.Install(ctx, false))
	next := r.command("--project", "shop", "publish")
	r.ok(next.Start())
	r.until("the new engine does not wait", func() bool { waits, _ := r.taken("next"); return waits })
	busy, after := r.taken("pass")
	if !busy || !os.SameFile(before, after) {
		t.Errorf("another lock after the installation, taken %v", busy)
	}
	if n := len(r.subjects()); n != 1 {
		t.Errorf("%d commits while the push is held", n)
	}
	r.ok(os.WriteFile(release, nil, 0o600))
	r.ok(next.Wait())

	r.create("After")
	r.run(0, "--project", "shop", "publish")
	got := r.subjects()
	if len(got) != 3 || !strings.HasSuffix(got[1], "created: During") || !strings.HasSuffix(got[2], "created: After") {
		t.Errorf("%q", got)
	}
}

func TestTheEngineAgreesOnPublishing(t *testing.T) {
	read := func(name string) string {
		return string(must(fs.ReadFile(engine.Files, "sessionbay_tasks/"+name)))
	}
	steps := regexp.MustCompile(`(?s)\nSTEPS[^=]*= \((.*?)\n\)`).FindStringSubmatch(read("schema.py"))
	if steps == nil || len(regexp.MustCompile(`(?m)^    \(|^    _?[A-Z]\w*,`).FindAllString(steps[1], -1))+1 != boardVersion {
		t.Errorf("schema.py has other steps than version %d: %q", boardVersion, steps)
	}
	if !strings.Contains(read("cli_parser.py"), `"--background"`) || !strings.Contains(read("settings.py"), `b"\0" + data`) {
		t.Error("the engine has another command, or another digest")
	}
}

func TestABoardThatIsSkippedSendsNothing(t *testing.T) {
	b := newBoards(t)
	b.project("left", map[string]any{"root": "/srv/left"})
	b.project("shop", nil)
	for _, name := range []string{"left", "shop"} {
		b.do(name, `INSERT INTO queued_changes VALUES (1)`)
	}
	b.Skips = func(root string) bool { return root == "/srv/left" }
	b.check(b.Look(t.Context()))
	if got := strings.Join(b.started, ","); strings.Contains(got, "left") || !strings.Contains(got, "shop") {
		t.Errorf("started %q", got)
	}
}
