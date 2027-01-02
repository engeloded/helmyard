package builtin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/tracker/trackertest"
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
		"PATH=" + os.Getenv("PATH"), "HOME=" + b.folder, "SESSIONBAY_TASKS_SETTINGS=" + b.settings, "SESSIONBAY_TASKS_OWN_FOLDERS=" + b.settings,
		"SESSIONBAY_TASKS_BOARDS=" + filepath.Join(b.folder, "boards"), "GIT_CONFIG_GLOBAL=/dev/null",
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
			trackertest.Run(t, func(t *testing.T) trackertest.World {
				b := newBoards(t)
				b.add("shop", database)
				b.fill("shop")
				return b.world()
			})
		})
	}
}

var samples = map[string]trackertest.Sample{
	tracker.FieldTitle: {To: "Mine", By: "Theirs"}, tracker.FieldText: {To: "## Description\n\nMine", By: "## Description\n\nTheirs"}, tracker.FieldStatus: {To: "Future", By: "In Progress"},
	tracker.FieldType: {To: "Bug", By: "Feature"}, tracker.FieldPriority: {To: "P0", By: "P2"}, fieldComponent: {To: "api", By: "docs"}, fieldEffort: {To: "M", By: "L"},
	fieldClassification: {To: "tech_debt", By: "stability"}, fieldRelated: {To: "the old page", By: "another"},
	tracker.FieldLabels: {Add: "urgent"}, fieldModels: {Add: "claude"}, tracker.FieldDepends: {Add: "TASK-002"},
}

func (b *boards) world() trackertest.World {
	return trackertest.World{
		Source: b.source(), Board: "shop", Keys: theKeys, Samples: samples,
		New: map[string][]string{fieldComponent: {"web"}, tracker.FieldType: {"Bug"}, tracker.FieldPriority: {"P2"}, fieldEffort: {"S"}, fieldClassification: {"stability"}, tracker.FieldLabels: {"web", "two"}, tracker.FieldDepends: {"TASK-001"}},
		Set: func(t *testing.T, key, field, value string) { b.set(key, field, value) },
		Has: func(t *testing.T, key, field string) string { return b.has(key, field) },
	}
}

// plan has the engine carry out operations, past the adapter.
func (b *boards) plan(operations ...map[string]any) {
	b.t.Helper()
	active := []string{}
	for _, one := range operations {
		for _, key := range one["tickets"].([]string) {
			if b.has(key, tracker.FieldStatus) == "In Progress" {
				active = append(active, key)
			}
		}
	}
	text, err := json.Marshal(map[string]any{"operations": operations, "active": active})
	if err != nil {
		b.t.Fatal(err)
	}
	file := filepath.Join(b.folder, "plan.json")
	if err := os.WriteFile(file, text, 0o600); err != nil {
		b.t.Fatal(err)
	}
	var look struct{ Expect string }
	if err := json.Unmarshal(b.run("--project", "shop", "restructure", file), &look); err != nil {
		b.t.Fatal(err)
	}
	b.run("--project", "shop", "restructure", file, "--apply", "--expect", look.Expect)
}

func (b *boards) set(key, field, value string) {
	b.t.Helper()
	b.plan(map[string]any{"op": "change", "tickets": []string{key}, "set": map[string]string{engineName(field): value}})
}

func (b *boards) has(key, field string) string {
	b.t.Helper()
	var w full
	if err := json.Unmarshal(b.run("--project", "shop", "read", "--parts", "--", key), &w); err != nil {
		b.t.Fatal(err)
	}
	if f, _ := (*snapshot)(nil).field(field); f.Kind == tracker.List || f.Kind == tracker.Tickets {
		return strings.Join(w.list(field), ",")
	}
	if field == tracker.FieldText {
		return w.Text
	}
	return w.exact(field)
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
	root := b.add("shop", false)
	b.fill("shop")
	b.create("shop", "Two reasons", "--depends-on", "TASK-001 (the page)")
	// Words that are no ticket can only be there from before, or from a hand that wrote the file.
	var file string
	err := filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if strings.HasPrefix(filepath.Base(path), "TASK-006-") {
			file = path
		}
		return err
	})
	if err != nil || file == "" {
		t.Fatal(file, err)
	}
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, bytes.Replace(text, []byte("(the page)"), []byte("(the page), a decision"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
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

func TestAnActiveTicketIsConfirmedOnce(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	b.add("shop", true)
	b.fill("shop")
	b.set("TASK-001", tracker.FieldStatus, "In Progress")
	s, ctx := tracker.Guard{Source: b.source()}, context.Background()
	changes := []tracker.Change{{Key: "TASK-001", Field: tracker.FieldPriority, From: "P1", To: "P0"}, {Key: "TASK-002", Field: tracker.FieldPriority, From: "P1", To: "P0"}}
	out, err := s.Change(ctx, "shop", changes, nil)
	if err != nil || !out[0].Confirm || out[0].Done || out[1].Done || out[1].Confirm || b.has("TASK-002", tracker.FieldPriority) != "P1" {
		t.Fatalf("%+v, %v", out, err)
	}
	if out, err = s.Change(ctx, "shop", changes, []string{"TASK-001"}); err != nil || !out[0].Done || !out[1].Done {
		t.Errorf("%+v, %v", out, err)
	}
	// Open pages read anew when this goes on.
	before := s.Changed()
	if _, err := s.Change(ctx, "shop", []tracker.Change{{Key: "TASK-002", Field: tracker.FieldPriority, From: "P0", To: "P1"}}, nil); err != nil || !s.Changed().After(before) {
		t.Errorf("nobody is told of the change: %v", err)
	}
	merge := tracker.Plan{Merge: &tracker.Merge{Keys: []string{"TASK-002"}, Into: "TASK-001"}}
	look, err := s.Look(ctx, "shop", merge)
	if err != nil || look.Code == "" || len(look.Active) != 1 || look.Active[0].Key != "TASK-001" {
		t.Fatalf("%+v, %v", look, err)
	}
	if done, err := s.Apply(ctx, "shop", merge, look.Code); err != nil || done.Done || len(done.Active) != 1 {
		t.Errorf("without a word about the active one: %+v, %v", done, err)
	}
	merge.Confirmed = []string{"TASK-001"}
	// Somebody begins with the other one after the look: the new look names both.
	b.set("TASK-002", tracker.FieldStatus, "In Progress")
	if look, err = s.Apply(ctx, "shop", merge, look.Code); err != nil || look.Done || len(look.Active) != 2 {
		t.Fatalf("%+v, %v", look, err)
	}
	merge.Confirmed = []string{"TASK-001", "TASK-002"}
	if done, err := s.Apply(ctx, "shop", merge, look.Code); err != nil || !done.Done {
		t.Errorf("%+v, %v", done, err)
	}
}

func TestAnOrderIsThatOfOneEpic(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	b.add("shop", true)
	b.fill("shop")
	b.run("--project", "shop", "chunk-attach-members", "TASK-005", "--members", "TASK-001,TASK-002")
	b.run("--project", "shop", "chunk-create", "--title", "Other", "--members", "TASK-001", "--component", "web", "--priority", "P1", "--effort", "S")
	b.set("TASK-001", tracker.FieldStatus, "In Progress")
	s, ctx := tracker.Guard{Source: b.source()}, context.Background()
	order := tracker.Plan{Move: &tracker.Move{Keys: []string{"TASK-002", "TASK-001"}, From: "TASK-005", To: "TASK-005"}}
	look, err := s.Look(ctx, "shop", order)
	if err != nil || len(look.Active) > 0 || len(look.Holders) != 1 || !slices.Equal(look.Holders[0].Holds, []string{"TASK-002", "TASK-001"}) {
		t.Fatalf("%+v, %v", look, err)
	}
	if done, err := s.Apply(ctx, "shop", order, look.Code); err != nil || !done.Done {
		t.Fatalf("%+v, %v", done, err)
	}
	if d, err := s.Read(ctx, "shop", "TASK-006"); err != nil || len(d.Members) != 1 {
		t.Errorf("the other epic holds %+v, %v", d.Members, err)
	}
}

func TestWhatCannotBeChanged(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	b.add("shop", true)
	b.fill("shop")
	s, ctx := tracker.Guard{Source: b.source()}, context.Background()
	for name, c := range map[string]tracker.Change{
		"a step that there is not": {Key: "TASK-001", Field: tracker.FieldStatus, From: "Todo", To: "Done"},
		"an empty component":       {Key: "TASK-001", Field: fieldComponent, From: "web", To: " "},
		"a wait for no ticket":     {Key: "TASK-001", Field: tracker.FieldDepends, Add: "TASK-099"},
		"a wait for itself":        {Key: "TASK-001", Field: tracker.FieldDepends, Add: "TASK-001"},
	} {
		if out, err := s.Change(ctx, "shop", []tracker.Change{c}, nil); err == nil && (out[0].Done || out[0].Error == "") {
			t.Errorf("%s: %+v", name, out)
		}
	}
	if out, err := s.Change(ctx, "shop", []tracker.Change{{Key: "TASK-004", Field: tracker.FieldStatus, From: "Done", To: "In Progress"}}, nil); err != nil || !out[0].Done {
		t.Errorf("a done ticket is opened again: %+v, %v", out, err)
	}
	fields := map[string][]string{tracker.FieldTitle: {"x"}, tracker.FieldType: {"Bug"}, tracker.FieldPriority: {"P2"}, fieldComponent: {"web"}, fieldEffort: {"S"}, fieldClassification: {"other"}, tracker.FieldDepends: {"TASK-099"}}
	if _, err := s.Create(ctx, "shop", tracker.New{Fields: fields}); tracker.As(err).Reason != tracker.Invalid {
		t.Errorf("a new ticket that waits for none: %v", err)
	}
}

// A restore makes a database beside the old one, which the place of the board then tells. Asking again runs nothing.
func TestARestoredBoardIsAtAnotherPlace(t *testing.T) {
	t.Parallel()
	b := newBoards(t)
	b.add("shop", true)
	b.create("shop", "One")
	s := b.source()
	places := func() string {
		t.Helper()
		found, err := s.Places(context.Background())
		if err != nil || len(found) != 1 {
			t.Fatalf("%q, %v", found, err)
		}
		return found["shop"]
	}
	before := places()
	runs := b.runs
	if b.create("shop", "Two"); places() != before || b.runs != runs {
		t.Fatalf("%q after a write, %d runs", places(), b.runs-runs)
	}
	var backup struct {
		File string `json:"file"`
	}
	if err := json.Unmarshal(b.run("--project", "shop", "backup"), &backup); err != nil {
		t.Fatal(err)
	}
	b.run("project", "restore", "shop", "--backup", backup.File, "--apply")
	if after := places(); after == before {
		t.Errorf("still %q", after)
	}
}

// A slip in the settings of one board moves neither it nor another one, and a new board moves none.
func TestASlipInTheSettingsMovesNoBoard(t *testing.T) {
	t.Parallel()
	b := newBoards(t)
	b.add("shop", true)
	b.add("other", false)
	s := b.source()
	places := func() map[string]string {
		t.Helper()
		found, err := s.Places(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	before := places()
	if len(before) != 2 || before["shop"] == "" || before["other"] == "" {
		t.Fatalf("%q", before)
	}
	file := filepath.Join(b.settings, "other.json")
	good, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Replace(string(good), "{", "{,", 1))
	if now := places(); !maps.Equal(now, before) {
		t.Errorf("with a slip %q, before %q", now, before)
	}
	boards, err := s.Boards(context.Background())
	if err != nil || !slices.ContainsFunc(boards, func(one tracker.Board) bool { return one.ID == "other" && one.Problem != "" }) {
		t.Errorf("no problem is told: %+v, %v", boards, err)
	}
	write(string(good))
	b.add("new", false)
	now := places()
	if now["new"] == "" {
		t.Errorf("no place of the new one: %q", now)
	}
	if delete(now, "new"); !maps.Equal(now, before) {
		t.Errorf("repaired %q, before %q", now, before)
	}
}

// A project can have more folders than its boards are in, such as other repositories.
func TestASessionBesideTheBoards(t *testing.T) {
	t.Parallel() // each has its own folder, and waits for processes
	b := newBoards(t)
	shop := b.add("shop", true)
	sibling := filepath.Join(b.folder, "sibling")
	if err := os.Mkdir(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	s := b.source()
	ctx := context.Background()
	named := func(key, folder, want string) {
		t.Helper()
		if got := s.BoardFor(ctx, key, folder); got != want {
			t.Errorf("%q in %s: %q, want %q", key, folder, got, want)
		}
	}
	named("", sibling, "shop")
	named("", filepath.Join(shop, "src"), "shop")
	if home, _ := s.Home("", "TASK-001", sibling); home.Board != "shop" || home.Folder != shop {
		t.Errorf("%+v", home)
	}
	if home, _ := s.Home("", "OTHER-1", sibling); home.Board != "" {
		t.Errorf("%+v", home)
	}
	b.add("office", true)
	// Two boards with keys of that form: never a guess.
	named("TASK-001", sibling, "")
	named("", sibling, "")
	if home, _ := s.Home("", "TASK-001", sibling); home.Board != "" {
		t.Errorf("%+v", home)
	}
	// A board whose settings cannot be read could be the one meant.
	if err := os.Remove(filepath.Join(b.settings, "office.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.settings, "bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	named("TASK-001", sibling, "")
}
