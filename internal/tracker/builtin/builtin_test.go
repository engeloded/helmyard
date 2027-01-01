package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/engeloded/helmyard/internal/tasks"
	"github.com/engeloded/helmyard/internal/tracker"
	"github.com/engeloded/helmyard/internal/tracker/trackertest"
)

// boards is the real engine of this repository, with its settings and boards in a folder of the test.
type boards struct {
	t        *testing.T
	folder   string
	settings string
	runs     int
}

func newBoards(t *testing.T) *boards {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("there is no python3")
	}
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &boards{t: t, folder: folder, settings: filepath.Join(folder, "settings")}
	if err := os.MkdirAll(b.settings, 0o700); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *boards) start(_ context.Context, args, _ []string) (tasks.Start, error) {
	b.runs++
	python, err := exec.LookPath("python3")
	if err != nil {
		return tasks.Start{}, err
	}
	script, err := filepath.Abs("../../../tasks/taskctl.py")
	return tasks.Start{Program: python, Args: append([]string{python, "-I", "-B", script}, args...), Env: []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + b.folder, "HELMYARD_TASKS_SETTINGS=" + b.settings, "HELMYARD_TASKS_OWN_FOLDERS=" + b.settings,
		"HELMYARD_TASKS_BOARDS=" + filepath.Join(b.folder, "boards"), "GIT_CONFIG_GLOBAL=/dev/null",
	}}, err
}

// run is taskctl as the user would call it.
func (b *boards) run(args ...string) json.RawMessage {
	b.t.Helper()
	start, err := b.start(context.Background(), append([]string{"--json"}, args...), nil)
	if err != nil {
		b.t.Fatal(err)
	}
	b.runs--
	cmd := exec.Command(start.Program, start.Args[1:]...)
	var out, errs bytes.Buffer
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = start.Env, b.folder, &out, &errs
	if err := cmd.Run(); err != nil {
		b.t.Fatalf("taskctl %q: %v\n%s%s", args, err, out.String(), errs.String())
	}
	var answer struct{ Data json.RawMessage }
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
		b.t.Fatal(err)
	}
	return answer.Data
}

func (b *boards) git(root string, args ...string) {
	b.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=Ann", "-c", "user.email=ann@example.com"}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + b.folder, "GIT_CONFIG_GLOBAL=/dev/null"}
	if out, err := cmd.CombinedOutput(); err != nil {
		b.t.Fatalf("git %q: %v\n%s", args, err, out)
	}
}

// add makes a project with a board in a database, or in files of a repository.
func (b *boards) add(name string, database bool) string {
	b.t.Helper()
	root := filepath.Join(b.folder, name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		b.t.Fatal(err)
	}
	b.git(b.folder, "init", "-q", root)
	b.git(root, "config", "user.name", "Ann")
	b.git(root, "config", "user.email", "ann@example.com")
	args := []string{"project", "add", filepath.Base(name), "--root", root}
	if database {
		args = append(args, "--database")
	}
	b.run(args...)
	if !database {
		b.git(root, "add", "-A")
		b.git(root, "commit", "-q", "--allow-empty", "-m", "start")
	}
	return root
}

func (b *boards) fill(name string) {
	b.t.Helper()
	create := func(title string, more ...string) { b.create(name, title, more...) }
	create(trackertest.PlainTitle, "--body", trackertest.PlainText, "--labels", "web")
	create(trackertest.NastyTitle)
	create("Wait for it", "--depends-on", "TASK-001 (the page)")
	create("Old", "--status", "In Progress")
	b.run("--project", name, "archive", "TASK-004")
	b.run("--project", name, "chunk-create", "--title", "Accounts", "--members", "TASK-001", "--component", "web", "--priority", "P1", "--effort", "S")
}

func (b *boards) create(project, title string, more ...string) {
	b.t.Helper()
	b.run(append([]string{"--project", project, "create", "--title", title, "--component", "web", "--type", "Task", "--priority", "P1", "--effort", "S"}, more...)...)
}

func (b *boards) source() *Source {
	return &Source{Settings: b.settings, Engine: &Engine{Start: b.start, Env: os.Environ, Dir: b.folder}}
}

var theKeys = trackertest.Keys{Plain: "TASK-001", Nasty: "TASK-002", Waiting: "TASK-003", Closed: "TASK-004", Epic: "TASK-005", Missing: "TASK-099"}

func TestContract(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	for name, database := range map[string]bool{"database": true, "files": false} {
		t.Run(name, func(t *testing.T) {
			b := newBoards(t)
			b.add("shop", database)
			b.fill("shop")
			trackertest.Run(t, func(*testing.T) trackertest.World { // nothing can be changed, so one board is enough
				s := b.source()
				return trackertest.World{Source: s, ReadOnly: s, Board: "shop", Keys: theKeys}
			})
		})
	}
}

// exec copies with ReadFrom where a writer has one, past the bound.
func TestTheBoundHolds(t *testing.T) {
	if _, ok := any(&bounded{}).(io.ReaderFrom); ok {
		t.Error("the buffer can be filled past the bound")
	}
}

func TestTheEngineRunsOnlyWhenTheBoardChanged(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	for name, database := range map[string]bool{"database": true, "files": false} {
		t.Run(name, func(t *testing.T) {
			b := newBoards(t)
			b.add("shop", database)
			b.fill("shop")
			s := tracker.Guard{Source: b.source()}
			list := func() tracker.Listing {
				l, err := s.List(context.Background(), "shop", tracker.Query{})
				if err != nil || l.Problem != nil {
					t.Fatalf("%+v, %v", l.Problem, err)
				}
				return l
			}
			first := list()
			runs := b.runs
			list()
			if b.runs != runs {
				t.Errorf("%d runs for a board that did not change", b.runs-runs)
			}
			b.run("--project", "shop", "chunk-attach-members", "TASK-005", "--members", "TASK-002")
			if l := list(); l.Items[1].Parent != "TASK-005" || first.Items[1].Parent != "" {
				t.Errorf("a new member of the epic is not seen: %+v", l.Items[1])
			}
			b.create("shop", "New")
			if l := list(); len(l.Items) != len(first.Items)+1 {
				t.Errorf("a new ticket is not seen")
			}
		})
	}
}

func TestDependenciesWithNotes(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	b.add("shop", true)
	b.fill("shop")
	b.create("shop", "Two reasons", "--depends-on", "TASK-001 (the page), a decision")
	d, err := b.source().Read(context.Background(), "shop", "TASK-006")
	if err != nil || len(d.DependsOn) != 2 {
		t.Fatalf("%+v, %v", d.DependsOn, err)
	}
	if on := d.DependsOn[0]; on.Key != "TASK-001" || on.Entry != "TASK-001 (the page)" || on.Title != trackertest.PlainTitle {
		t.Errorf("%+v", on)
	}
	if on := d.DependsOn[1]; on.Key != "" || on.Title != "a decision" || on.Entry != "a decision" {
		t.Errorf("%+v", on)
	}
}

func TestTwoProjectsWithTheSameKeys(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	shop, inner := b.add("shop", true), b.add("shop/office", true)
	b.fill("shop")
	b.create("office", "Another")
	s := b.source()
	for _, board := range []string{"shop", "office"} {
		if _, err := s.List(context.Background(), board, tracker.Query{}); err != nil {
			t.Fatal(err)
		}
	}
	for folder, want := range map[string]string{shop: trackertest.PlainTitle, filepath.Join(shop, "src"): trackertest.PlainTitle, inner: "Another"} {
		home, ok := s.Home("", "TASK-001", folder)
		if !ok || home.Ticket.Title != want || home.Space == "" {
			t.Errorf("a session in %s is about %+v", folder, home)
		}
	}
	b.git(shop, "commit", "-q", "--allow-empty", "-m", "start")
	worktree := filepath.Join(b.folder, "elsewhere")
	b.git(shop, "worktree", "add", "-q", worktree)
	if home, ok := s.Home("", "TASK-001", worktree); !ok || home.Board != "shop" {
		t.Errorf("a session in a worktree is about %+v", home)
	}
	if home, ok := s.Home("office", "TASK-001", ""); !ok || home.Ticket.Title != "Another" || home.Folder != inner {
		t.Errorf("by its board: %+v", home)
	}
	if home, ok := s.Home("", "TASK-001", b.folder); ok || home.Board != "" {
		t.Errorf("a session elsewhere is about %+v", home)
	}
}

func TestTrouble(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	b.add("shop", true)
	b.fill("shop")
	if err := os.WriteFile(filepath.Join(b.settings, "bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := b.source()
	boards, err := s.Boards(context.Background())
	i := slices.IndexFunc(boards, func(b tracker.Board) bool { return b.ID == "bad" })
	if err != nil || len(boards) != 2 || i < 0 || boards[i].Problem == "" || boards[1-i].Problem != "" {
		t.Fatalf("%+v, %v", boards, err)
	}
	if _, err := s.List(context.Background(), "shop", tracker.Query{}); err != nil {
		t.Fatal(err)
	}
	s.Engine.Start = func(context.Context, []string, []string) (tasks.Start, error) { return tasks.Start{}, os.ErrNotExist }
	l, err := s.List(context.Background(), "shop", tracker.Query{Fresh: true})
	if err != nil || len(l.Items) != 4 || l.Problem == nil || l.Problem.Reason != tracker.NotSetUp {
		t.Errorf("without the engine: %+v, %v", l, err)
	}
	s.Engine.Start = func(context.Context, []string, []string) (tasks.Start, error) {
		return tasks.Start{Program: "/bin/echo", Args: []string{"echo", "no answer"}}, nil
	}
	if _, err := s.Read(context.Background(), "shop", "TASK-001"); tracker.As(err).Reason != tracker.Broken {
		t.Errorf("an answer that is none: %v", err)
	}
}

func TestATicketThatWasMergedLeadsToItsPlace(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	b.add("shop", true)
	b.fill("shop")
	plan := filepath.Join(b.folder, "plan.json")
	if err := os.WriteFile(plan, []byte(`{"operations": [{"op": "merge", "tickets": ["TASK-002"], "into": "TASK-001"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var look struct{ Expect string }
	if err := json.Unmarshal(b.run("--project", "shop", "restructure", plan), &look); err != nil {
		t.Fatal(err)
	}
	b.run("--project", "shop", "restructure", plan, "--apply", "--expect", look.Expect)
	d, err := b.source().Read(context.Background(), "shop", "TASK-002")
	if err != nil || len(d.ReplacedBy) != 1 || d.ReplacedBy[0].Key != "TASK-001" || d.ReplacedBy[0].Title != trackertest.PlainTitle {
		t.Errorf("%+v, %v", d.ReplacedBy, err)
	}
}

// Another project's board is not there, not even by its name.
func TestOnlyTheBoardsOfTheProject(t *testing.T) {
	t.Parallel()
	b := newBoards(t)
	b.add("shop", true)
	b.add("office", true)
	all, err := b.source().known(context.Background())
	if err != nil || len(all) != 2 {
		t.Fatal(all, err)
	}
	s := b.source()
	s.Owns = func(root string) bool { return root == all[0].Root }
	boards, err := s.Boards(context.Background())
	if err != nil || len(boards) != 1 || boards[0].ID != all[0].Name {
		t.Errorf("%+v, %v", boards, err)
	}
	if _, err := s.List(context.Background(), all[1].Name, tracker.Query{}); tracker.As(err).Reason != tracker.NotFound {
		t.Error(err)
	}
	if home, ok := s.Home(all[1].Name, "TASK-001", ""); ok || home.Board != "" {
		t.Errorf("%+v", home)
	}
}
