package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// project is a file with one project that has this block.
func project(block string) string {
	return "projects:\n  p:\n    folder: /w/p\n    tasks: {" + block + "}\n"
}

const jiraKeys = "mode: jira, email: a@example.com, token: {env: T}, site: "

func ofP(t *testing.T, text string) (Tasks, *Config) {
	t.Helper()
	c := loaded(t, text)
	return c.Projects["p"].Tasks, c
}

// warned leaves out that the made-up folders are not there.
func warned(c *Config) (out []string) {
	for _, w := range c.Warnings {
		if !strings.Contains(w, "there is no folder") {
			out = append(out, w)
		}
	}
	return out
}

func TestTasksDefaultsAndCloudID(t *testing.T) {
	got, _ := ofP(t, project(jiraKeys+`"https://x.example/"`))
	if got.Site != "https://x.example" || got.CloudID != "" || got.OnlyBoards || got.Pattern.String() != defaultTicketPattern || got.MyTickets != defaultMyTickets {
		t.Errorf("%+v", got)
	}
	got, _ = ofP(t, project(jiraKeys+`"https://x.example", cloud_id: 0a1b-2C, my_tickets: mine, boards: [AB]`))
	if got.CloudID != "0a1b-2C" || got.MyTickets != `project in ("AB") AND (mine)` || !got.OnlyBoards {
		t.Errorf("%+v", got)
	}
	got, _ = ofP(t, project(jiraKeys+`"https://x.example", boards: [AB, SHOP]`))
	if got.MyTickets != `project in ("AB", "SHOP") AND (assignee = currentUser() AND statusCategory != Done) ORDER BY updated DESC` || !got.OnlyBoards {
		t.Errorf("%+v", got)
	}
	got, c := ofP(t, "projects: {p: {}}\n")
	if got.Mode != TasksOff || c.HasTasks() || len(c.Warnings) != 0 {
		t.Errorf("%+v %q", got, c.Warnings)
	}
}

func TestSiteIsAnOriginAndCloudIDPlain(t *testing.T) {
	for _, extra := range []string{
		`"https://x.example/jira"`, `"https://x.example//"`, `"https://x.example?a=1"`, `"https://x.example#a"`, `"https://u@x.example"`,
		`"https://x.example", cloud_id: ../x`, `"https://x.example", cloud_id: "a b"`,
	} {
		if _, err := load(t, project(jiraKeys+extra)); err == nil {
			t.Errorf("accepted %q", extra)
		}
	}
}

// Old files have switches that tickets once needed. They load, whatever the switches say, and one warning says
// that they can go.
func TestOldSwitchesHaveNoEffect(t *testing.T) {
	sources := `
projects:
  a: {folder: /w/a, tasks: {mode: jira, email: a@example.com, token: {env: T}, site: "https://x.example"}}
  b: {folder: /w/b, tasks: {mode: github, boards: [a/b]}}
  c: {folder: /w/c, tasks: {mode: builtin}}
actions: {x: {}}
`
	plain := loaded(t, sources)
	for _, value := range []string{"true", "false", "maybe"} {
		for _, name := range []string{"tasks", "jira", "github"} {
			c := loaded(t, "experimental: {"+name+": "+value+"}"+sources)
			if said := warned(c); len(said) != 1 || said[0] != "config.yaml:1: experimental: tickets need no switch any more, so you can remove this" {
				t.Errorf("%s: %s: %q", name, value, said)
			}
			for project, mode := range map[string]string{"a": TasksJira, "b": TasksGitHub, "c": TasksBuiltin} {
				if got := c.Projects[project].Tasks.Mode; got != mode {
					t.Errorf("%s: %s: %s is %s", name, value, project, got)
				}
			}
			if changed, err := Changed(plain, c); err != nil || len(changed) != 0 {
				t.Errorf("%s: %s: %v %v", name, value, changed, err)
			}
		}
	}
	if c := loaded(t, "experimental: {}\n"); len(warned(c)) != 0 {
		t.Errorf("%q", c.Warnings)
	}
	if _, err := load(t, "experimental: {other: true}\n"); err == nil || !strings.Contains(err.Error(), "experimental.other: unknown key") {
		t.Error(err)
	}
}

func TestStartingMovesNoTicketUnlessAsked(t *testing.T) {
	const jira = jiraKeys + `"https://x.example"`
	for name, one := range map[string]struct {
		text string
		on   bool
		warn string
	}{
		"off by default":     {project(jira + ", write: true"), false, ""},
		"on":                 {project(jira + ", write: true, start_moves_ticket: true"), true, ""},
		"jira without write": {project(jira + ", start_moves_ticket: true"), true, "projects.p.tasks.write"},
		"github":             {project("mode: github, boards: [a/b], write: true, start_moves_ticket: true"), true, "no status"},
		"own boards":         {project("mode: builtin, start_moves_ticket: true"), true, ""},
	} {
		got, c := ofP(t, one.text)
		if got.StartMoves != one.on || c.Settings().Projects[0].Tasks.StartMoves != one.on {
			t.Errorf("%s: %v", name, got.StartMoves)
		}
		if said := strings.Join(warned(c), " "); one.warn == "" && said != "" || !strings.Contains(said, one.warn) {
			t.Errorf("%s: %q", name, said)
		}
	}
	if _, err := load(t, project(jira+", start_moves_ticket: soon")); err == nil {
		t.Error("accepted a word")
	}
}

func TestActionsWithoutTasksWarn(t *testing.T) {
	const actions = "actions:\n  a: {}\n"
	if c := loaded(t, actions); len(warned(c)) != 1 || !strings.Contains(warned(c)[0], "no project has any") || len(c.Actions) != 1 {
		t.Errorf("%q", c.Warnings)
	}
	for _, text := range []string{project(jiraKeys+`"https://x.example"`) + actions, ""} {
		if c := loaded(t, text); len(warned(c)) != 0 {
			t.Errorf("%q", c.Warnings)
		}
	}
}

func TestEachProjectHasItsOwnSource(t *testing.T) {
	c := loaded(t, `ticket_pattern: "X-[0-9]+"
projects:
  shop: {folder: /w/shop, tasks: {mode: github, boards: [someone/shop], write: true}}
  office: {folder: /w/office, tasks: {mode: builtin}}
  lab: {folder: /w/lab, tasks: {mode: builtin, ticket_pattern: "L[0-9]+"}}
  plain: {folder: /w/plain}
actions: {a: {}}
`)
	shop, office, lab := c.Projects["shop"].Tasks, c.Projects["office"].Tasks, c.Projects["lab"].Tasks
	if shop.Mode != TasksGitHub || !shop.Write || !shop.OnlyBoards || !slices.Equal(shop.Boards, []string{"someone/shop"}) || shop.Pattern.FindString("look at someone/shop#12 now") != "someone/shop#12" {
		t.Errorf("%+v", shop)
	}
	if office.Mode != TasksBuiltin || office.Write || office.Pattern.String() != "X-[0-9]+" || lab.Pattern.String() != "L[0-9]+" {
		t.Errorf("%+v %+v", office, lab)
	}
	if c.Projects["plain"].Tasks.Mode != TasksOff || !c.HasTasks() || len(c.Actions) != 1 || len(warned(c)) != 0 {
		t.Errorf("%q", c.Warnings)
	}
	seen := map[string]string{}
	for _, p := range c.Settings().Projects {
		seen[p.Name] = p.Tasks.Mode
	}
	if seen["shop"] != TasksGitHub || seen["plain"] != TasksOff || len(seen) != 4 {
		t.Error(seen)
	}
}

func TestTheFolderSaysWhichProjectIsMeant(t *testing.T) {
	dir := t.TempDir()
	main, tree, link := filepath.Join(dir, "main"), filepath.Join(dir, "tree"), filepath.Join(dir, "link")
	for _, err := range []error{
		os.MkdirAll(filepath.Join(main, ".git", "worktrees", "tree"), 0o700), os.Mkdir(tree, 0o700), os.Symlink(main, link),
		os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+main+"/.git/worktrees/tree\n"), 0o600),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	two := func(a, b, mode string) error {
		_, err := load(t, "projects:\n  a: {folder: "+a+", tasks: {mode: builtin}}\n  b: {folder: "+b+", tasks: {mode: "+mode+"}}\n")
		return err
	}
	for _, other := range []string{main, link, tree, main + "/."} {
		if err := two(main, other, "builtin"); err == nil || !strings.Contains(err.Error(), `projects.b.folder: is the folder of project "a" too`) {
			t.Errorf("%s: %v", other, err)
		}
		if err := two(main, other, "off"); err != nil {
			t.Error(err)
		}
	}
	if err := two(main, filepath.Join(main, "sub"), "builtin"); err != nil {
		t.Error(err)
	}
	if _, err := load(t, "projects: {a: {tasks: {mode: builtin}}}\n"); err == nil || !strings.Contains(err.Error(), "projects.a.folder: tickets need it") {
		t.Error(err)
	}
}

// A file of an older version still starts the daemon, and its token stays out of the sessions.
func TestTheOldBlockDoesNothing(t *testing.T) {
	c := loaded(t, "tasks: {"+jiraKeys+"\"https://x.example\"}\nprojects: {AB: {folder: /w/ab}}\n")
	if c.HasTasks() || len(warned(c)) != 1 || !strings.Contains(warned(c)[0], "projects.NAME.tasks, with boards: [KEY]") || !slices.Contains(c.Withheld(), "T") {
		t.Errorf("%q %q", c.Warnings, c.Withheld())
	}
}

func TestTokensOfAllProjectsAreWithheld(t *testing.T) {
	c := loaded(t, "projects:\n  a: {tasks: {token: {env: HY_A}}}\n  b: {tasks: {mode: off, token: {env: HY_B}}}\n  c: {tasks: {token: {env: HY_A}}}\n")
	if got := c.Withheld(); !slices.Equal(got, []string{"HY_A", "HY_B"}) {
		t.Error(got)
	}
	secret := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(secret, []byte("opaque-marker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := "# opaque-marker\nprojects: {a: {tasks: {token: {file: " + secret + "}}}}\n"
	if why := Exposed(t.Context(), []byte(text), loaded(t, text), nil); !strings.Contains(why, "projects.a.tasks.token") || strings.Contains(why, "opaque") {
		t.Errorf("%q", why)
	}
}

func TestAQueryIsHeldToTheBoards(t *testing.T) {
	for jql, want := range map[string]string{
		`a = 1 OR b = 2`:                         ` AND (a = 1 OR b = 2)`,
		`a = 1 OR b = 2 order  by "My rank"`:     ` AND (a = 1 OR b = 2) order  by "My rank"`,
		`text ~ "the \" order by hand" OR b = 2`: ` AND (text ~ "the \" order by hand" OR b = 2)`,
		`(a = 1)ORDER BY key`:                    ` AND ((a = 1)) ORDER BY key`,
		`a = "To Do"ORDER BY key`:                ` AND (a = "To Do") ORDER BY key`,
		`a ~ it\'s ORDER BY key`:                 ` AND (a ~ it\'s) ORDER BY key`,
		`ORDER BY key`:                           ` ORDER BY key`,
	} {
		if got := inBoards([]string{"AB"}, jql); got != `project in ("AB")`+want {
			t.Errorf("%s: %s", jql, got)
		}
	}
}
