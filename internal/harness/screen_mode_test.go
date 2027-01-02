package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestScreenChosen(t *testing.T) {
	claude, codex := store.HarnessClaude, store.HarnessCodex
	for _, tc := range []struct {
		name    string
		h       store.Harness
		command []string
		env     []string
		files   map[string]string // below the folder of the test: config/, work/
		want    bool
	}{
		{name: "nothing", h: claude},
		{name: "nothing of Codex", h: codex},
		{name: "a shell", h: store.HarnessShell, env: []string{ClaudeNormalScreen}},
		{name: "the variable", h: claude, env: []string{ClaudeNormalScreen}, want: true},
		{name: "full screen by variable", h: claude, env: []string{claudeFullScreen}, want: true},
		{name: "a wrapper that sets it", h: claude, command: []string{"env", ClaudeNormalScreen + "=0", "claude"}, want: true},
		{name: "settings in the command", h: claude, command: []string{"claude", "--settings", `{"tui":"fullscreen"}`}, want: true},
		{name: "other settings in the command", h: claude, command: []string{"claude", `--settings={"model":"x"}`}},
		{name: "a settings file in the command", h: claude, command: []string{"claude", "--settings", "mine.json"}, files: map[string]string{"work/mine.json": `{"tui":"default"}`}, want: true},
		{name: "the renderer of /tui", h: claude, files: map[string]string{"config/settings.json": `{"tui":"fullscreen"}`}, want: true},
		{name: "the variable in the settings", h: claude, files: map[string]string{"config/settings.json": `{"env":{"CLAUDE_CODE_NO_FLICKER":"1"}}`}, want: true},
		{name: "a project's settings", h: claude, files: map[string]string{"work/.claude/settings.json": `{"tui":"default"}`}, want: true},
		{name: "a project's local settings", h: claude, files: map[string]string{"work/.claude/settings.local.json": `{"tui":"default"}`}, want: true},
		{name: "other settings", h: claude, files: map[string]string{"config/settings.json": `{"theme":"dark","env":{"A":"1"}}`}},
		{name: "settings that are broken", h: claude, files: map[string]string{"config/settings.json": `{`}},
		{name: "the option", h: codex, command: []string{"codex", "--no-alt-screen"}, want: true},
		{name: "a setting in the command", h: codex, command: []string{"codex", "-c", `tui.alternate_screen="always"`}, want: true},
		{name: "the configuration", h: codex, files: map[string]string{"config/config.toml": "[tui]\nalternate_screen = \"always\"\n"}, want: true},
		{name: "a dotted key", h: codex, files: map[string]string{"config/config.toml": "tui.alternate_screen=\"auto\"\n"}, want: true},
		{name: "an inline table", h: codex, files: map[string]string{"config/config.toml": "tui = { alternate_screen = \"auto\" }\n"}, want: true},
		{name: "a project's", h: codex, files: map[string]string{"work/.codex/config.toml": "[tui]\nalternate_screen = \"always\"\n"}, want: true},
		{name: "a profile's file", h: codex, command: []string{"codex", "--profile", "work"}, files: map[string]string{"config/work.config.toml": "[tui]\nalternate_screen = \"always\"\n"}, want: true},
		{name: "a profile in one word", h: codex, command: []string{"codex", "--profile=work"}, files: map[string]string{"config/work.config.toml": "tui.alternate_screen = \"always\"\n"}, want: true},
		{name: "a profile by its short option", h: codex, command: []string{"codex", "-p", "work"}, files: map[string]string{"config/work.config.toml": "tui.alternate_screen = \"always\"\n"}, want: true},
		{name: "a profile that is not used", h: codex, files: map[string]string{"config/work.config.toml": "tui.alternate_screen = \"always\"\n"}},
		{name: "Claude's managed parts", h: claude, files: map[string]string{"managed/managed-settings.d/10-screen.json": `{"tui":"default"}`}, want: true},
		{name: "other managed parts", h: claude, files: map[string]string{"managed/managed-settings.d/10-theme.json": `{"theme":"x"}`}},
		{name: "Codex's managed configuration", h: codex, files: map[string]string{"managed/managed_config.toml": "[tui]\nalternate_screen = \"always\"\n"}, want: true},
		{name: "a server's variable", h: codex, files: map[string]string{"config/config.toml": "[mcp_servers.a.env]\nalternate_screen = \"1\"\n"}},
		{name: "an inline variable", h: codex, files: map[string]string{"config/config.toml": "[mcp_servers.a]\nenv = { alternate_screen = \"1\" }\n"}},
		{name: "another table's", h: codex, files: map[string]string{"config/config.toml": "[other]\nalternate_screen = true\n"}},
		{name: "a table of a profile", h: codex, files: map[string]string{"config/config.toml": "[profiles.work.tui] # mine\nalternate_screen = \"always\"\n"}, want: true},
		{name: "a dotted key in a profile", h: codex, files: map[string]string{"config/config.toml": "[profiles.\"a.b\"]\ntui.alternate_screen = \"always\"\n"}, want: true},
		{name: "an inline table of a profile", h: codex, files: map[string]string{"config/config.toml": "[profiles]\nwork = { tui = { alternate_screen = \"always\" } }\n"}, want: true},
		{name: "settings too large to be any", h: claude, files: map[string]string{"work/.claude/settings.json": `{"tui":"default","x":"` + strings.Repeat("x", maxSettings) + `"}`}},
		{name: "a multiline string", h: codex, files: map[string]string{"config/config.toml": "x = \"\"\"\n[tui]\nalternate_screen = \"never\"\n\"\"\"\n"}},
		{name: "a multiline literal string", h: codex, files: map[string]string{"config/config.toml": "x = '''\n[tui]\nalternate_screen = \"never\"\n'''\n"}},
		{name: "after a multiline string", h: codex, files: map[string]string{"config/config.toml": "x = \"\"\"\n\\\"\"\" # '''\n\"\"\"\n[tui]\nalternate_screen = \"never\"\n"}, want: true},
		{name: "after quotes in a comment and in a string", h: codex, files: map[string]string{"config/config.toml": "# \"\"\"\ny = '\"\"\"'\n[tui]\nalternate_screen = \"never\"\n"}, want: true},
		{name: "a multiline string that ends in 4 double quotes", h: codex, files: map[string]string{"config/config.toml": "x = \"\"\"a\"\"\"\"\ny = \"\"\"\n[tui]\nalternate_screen = \"never\"\n\"\"\"\n"}},
		{name: "a multiline string that ends in 5 double quotes", h: codex, files: map[string]string{"config/config.toml": "x = \"\"\"a\"\"\"\"\"\ny = \"\"\"\n[tui]\nalternate_screen = \"never\"\n\"\"\"\n"}},
		{name: "a multiline string that ends in 4 single quotes", h: codex, files: map[string]string{"config/config.toml": "x = '''a''''\ny = '''\n[tui]\nalternate_screen = \"never\"\n'''\n"}},
		{name: "a multiline string that ends in 5 single quotes", h: codex, files: map[string]string{"config/config.toml": "x = '''a'''''\ny = '''\n[tui]\nalternate_screen = \"never\"\n'''\n"}},
		{name: "a comment", h: codex, files: map[string]string{"config/config.toml": "# alternate_screen = \"always\"\n[tui]\ntheme = \"x\" # alternate_screen\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "work"), 0o700); err != nil {
				t.Fatal(err)
			}
			for name, text := range tc.files {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// The folders of the host's administrator.
			claudeDirs, codexDir := claudeManagedDirs, codexSystemDir
			t.Cleanup(func() { claudeManagedDirs, codexSystemDir = claudeDirs, codexDir })
			claudeManagedDirs, codexSystemDir = []string{filepath.Join(dir, "managed")}, filepath.Join(dir, "managed")
			got := ScreenChosen(tc.h, ScreenSetup{
				ConfigDir: filepath.Join(dir, "config"), Cwd: filepath.Join(dir, "work"), Command: tc.command,
				HasEnv: func(name string) bool { return slices.Contains(tc.env, name) },
			})
			if got != tc.want {
				t.Errorf("chosen is %t", got)
			}
		})
	}
}

func TestNormalScreenOfCodex(t *testing.T) {
	o := Options{PermissionMode: store.PermissionAsk, Prompt: "hi", ConversationID: "id"}
	for _, build := range []func(store.Harness, Options) ([]string, error){LaunchArgv, ResumeArgv} {
		for _, normal := range []bool{false, true} {
			o.NormalScreen = normal
			argv, err := build(store.HarnessCodex, o)
			if err != nil {
				t.Fatal(err)
			}
			at := slices.Index(argv, codexNormalScreen)
			if (at > 0 && argv[at-1] == "-c" && at < slices.Index(argv, "--")) != normal {
				t.Errorf("%t: %q", normal, argv)
			}
		}
	}
}

func TestScreenChosenReadsNothingRelativeToTheDaemon(t *testing.T) {
	here := t.TempDir()
	if err := os.WriteFile(filepath.Join(here, "settings.json"), []byte(`{"tui":"fullscreen"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(here)
	unknownFolder := ScreenSetup{HasEnv: func(string) bool { return false }}
	if ScreenChosen(store.HarnessClaude, unknownFolder) {
		t.Error("a settings file in the daemon's own folder chose the screen")
	}
}

// Behind a link, ".." leads to the parent of where the link points, not back along the name.
func TestScreenChosenFollowsLinksBeforeDotDot(t *testing.T) {
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	for _, d := range []string{work, filepath.Join(dir, "projects", "app")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "projects", "app"), filepath.Join(work, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "projects", "mine.json"), []byte(`{"tui":"default"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"link/../mine.json", work + "/link/../mine.json"} {
		s := ScreenSetup{
			ConfigDir: filepath.Join(dir, "config"), Cwd: work,
			Command: []string{"claude", "--settings", path},
			HasEnv:  func(string) bool { return false },
		}
		if !ScreenChosen(store.HarnessClaude, s) {
			t.Errorf("%s: the file was not read", path)
		}
	}
}
