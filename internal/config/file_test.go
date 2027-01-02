package config

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/loginshell"
)

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func revision(t *testing.T, path string) string {
	t.Helper()
	f, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return f.Revision
}

func TestSaveKeepsTheOldFileAndTheLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "etc", "config.yaml")
	if backup, err := Save(path, []byte("# first\n"), ""); err != nil || backup != "" {
		t.Fatalf("%q %v", backup, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	if _, err := Save(path, []byte("x"), ""); !errors.Is(err, ErrChanged) {
		t.Errorf("without its revision: %v", err)
	}
	if backup, err := Save(path, []byte("# first\n"), revision(t, path)); err != nil || backup != "" {
		t.Errorf("the same text: %q %v", backup, err)
	}

	real := filepath.Join(dir, "dotfile")
	if err := os.Rename(path, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(real, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	backup, err := Save(path, []byte("# second\n"), revision(t, path))
	if err != nil || filepath.Dir(backup) != filepath.Dir(path) {
		t.Fatalf("%q %v", backup, err)
	}
	old, _ := os.ReadFile(backup)
	now, _ := os.ReadFile(real)
	link, _ := os.Lstat(path)
	info, _ := os.Stat(real)
	if string(old) != "# first\n" || string(now) != "# second\n" || link.Mode()&os.ModeSymlink == 0 || info.Mode().Perm() != 0o640 {
		t.Errorf("%q %q %v %v", old, now, link.Mode(), info.Mode())
	}

	mine := path + ".backup-mine"
	write(t, mine, "", 0o600)
	for i := range keepBackups + 3 {
		if _, err := Save(path, []byte(strings.Repeat("#", i+1)), revision(t, path)); err != nil {
			t.Fatal(err)
		}
	}
	all, err := Backups(path)
	if err != nil || len(all) != keepBackups || slices.Contains(all, backup) {
		t.Errorf("%d backups, %v", len(all), err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("a file of the user's is gone")
	}
	if err := os.Remove(real); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(path, []byte("x"), ""); err == nil {
		t.Error("a link to nowhere was replaced")
	}
}

func TestExposedSecrets(t *testing.T) {
	const key = "Zm9vYmFyYmF6cXV4MTIz"
	const mixed = "q7hd93kfl20dmc84nz"
	t.Setenv("a_variable_that_is_set_1", "")
	file := filepath.Join(t.TempDir(), "key")
	write(t, file, "known-secret\n", 0o600)
	const agent = "agents:\n  a:\n    harness: claude\n"
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"none":             {agent + "    api_key: {env: SOME_KEY}\n", false},
		"a file":           {agent + "    api_key: {file: " + file + "}\n", false},
		"a word of it":     {"# the api_key: see the wiki\n" + agent, false},
		"pasted":           {agent + "    api_key: " + key + "\n", true},
		"pasted, short":    {agent + "    api_key: abc\n", true},
		"as a file":        {agent + "    api_key: {file: " + key + "}\n", true},
		"as a variable":    {agent + "    api_key: {env: " + key + "}\n", true},
		"in a comment":     {agent + "    # api_key: " + key + "\n", true},
		"in a command":     {agent + "    command: [router, --token=" + key + "]\n", true},
		"of a known shape": {agent + "    command: [router, sk-ant-" + key + "]\n", true},
		"the real one":     {agent + "    command: [router, known-secret]\n    api_key: {file: " + file + "}\n", true},
		"broken file":      {"a: [\n# token: '" + key + "'\n", true},

		"broken, under env":         {agent + "    api_key:\n      env:\n        " + mixed + "\nnope: [\n", true},
		"broken, after env":         {agent + "    api_key: {env: " + mixed + "}\nnope: [\n", true},
		"broken, env as a block":    {"env: |-\n  # why\n  '" + mixed + "'\na: [\n", true},
		"broken, under api_key":     {agent + "    api_key:\n      " + mixed + "\nnope: [\n", true},
		"not valid, under env":      {agent + "    api_key:\n      env:\n        " + mixed + "\nnope: 1\n", true},
		"env in an unknown place":   {"env: " + mixed + "\n", true},
		"broken, a variable's name": {agent + "    api_key: {env: ANTHROPIC_API_KEY_2}\nnope: [\n", false},
		"broken, a set variable":    {"env: a_variable_that_is_set_1\na: [\n", false},
		"broken, a long word of it": {"# the token:\nallowed_origins: [\n", false},
	} {
		parsed, err := Parse([]byte(c.text), "config.yaml", "/h")
		why := Exposed(context.Background(), []byte(c.text), parsed, err)
		if (why != "") != c.want || strings.Contains(why, key) || strings.Contains(why, mixed) || strings.Contains(why, "known-secret") {
			t.Errorf("%s: %q (%v)", name, why, err)
		}
	}
}

const everyKey = `agents:
  x:
    harness: codex
    base_url: https://x.example
    api_key: {env: SOME_KEY}
projects: {x: {folder: /, tasks: {mode: "off", token: {file: ~/token}}}}
actions:
  x: {for: {type: Bug}, prompt: {claude: a}}
recovery: {default: ask}
alerts: {phone: true, ntfy: {enabled: true, include_text: true, server: "https://n.example", topic: t, token_env: N, priority: {needs_you: high, finished: low, limit: min}}}
public_url: https://x.example
theme: {palette: iris}
terminal: {view: tmux, history_limit: 2000, agent_screen: agent}
updates: {check: false, codex: true}
shell: [~/bin/fish, -l]
servers: [{name: a, url: https://a.example}]
`

func TestEveryKeyIsDescribed(t *testing.T) {
	r := newReader("config.yaml", "/h")
	c, err := parseWith(r, []byte(everyKey))
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`^(agents|projects|actions)\.x\.`)
	want := map[string]bool{}
	for path := range r.known {
		if !regexp.MustCompile(`\.(api_key|token)\.`).MatchString(path) {
			want[named.ReplaceAllString(path, "$1.*.")] = true
		}
	}
	// Old browser shortcuts are ignored.
	delete(want, "servers")
	// Experimental features are not offered on the page.
	delete(want, "experimental")
	delete(want, "experimental.jira")
	delete(want, "experimental.tasks")
	delete(want, "experimental.github")
	// The old block of the whole app is read and does nothing.
	maps.DeleteFunc(want, func(path string, _ bool) bool { return path == "tasks" || strings.HasPrefix(path, "tasks.") })
	for _, f := range Fields() {
		if !want[f.Path] {
			t.Errorf("%s is described and does not exist, or twice", f.Path)
		}
		delete(want, f.Path)
		top := !strings.Contains(f.Path, "*") && f.Type != "group" && f.Type != "secret" && f.Path != "default_agent"
		// Of an entry, only the source has a default: a project has none.
		top = top || f.Path == "projects.*.tasks.mode"
		if f.Description == "" || top != (len(f.Default) > 0) || string(f.Default) == "null" {
			t.Errorf("%+v", f)
		}
	}
	if len(want) > 0 {
		t.Errorf("not described: %v", want)
	}
	if !slices.Equal(c.Shell, []string{"/h/bin/fish", "-l"}) || !slices.Contains(c.Given, "agents.x.api_key.env") || slices.Contains(c.Given, "permissions") {
		t.Errorf("%v %v", c.Shell, c.Given)
	}
}

func TestChanged(t *testing.T) {
	a := loaded(t, "")
	b := loaded(t, "# all as it is\npermissions: ask\nagents: {claude: {harness: claude, command: [claude]}, codex: {harness: codex}}\n")
	if got, err := Changed(a, b); err != nil || len(got) != 0 {
		t.Errorf("%v %v", got, err)
	}
	if got, err := Changed(a, loaded(t, "shell: [zsh]\ntheme: {palette: iris}\nalerts: {phone: true}\n")); err != nil || !slices.Equal(got, []string{"alerts", "shell", "theme"}) {
		t.Errorf("%v %v", got, err)
	}
}

func TestTheDefaultShellIsTheUsers(t *testing.T) {
	other := loginshell.Find("")
	for env, want := range map[string]string{"/bin/sh": "/bin/sh", "": other, "fish": other, "/usr/sbin/nologin": other} {
		t.Setenv("SHELL", env)
		if got := loaded(t, "").ShellSpec().Command; !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %v", env, got)
		}
	}
	jira := "projects: {p: {tasks: {token: {env: JIRA_T}}}}\n"
	if got := loaded(t, jira).ShellSpec().Unset; !slices.Equal(got, []string{"JIRA_T"}) {
		t.Errorf("a shell gets the Jira token: %v", got)
	}
}
