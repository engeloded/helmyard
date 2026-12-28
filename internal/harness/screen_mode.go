package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/engeloded/helmyard/internal/store"
)

// Both agents can draw full screen, on the alternate screen, with a history of their own that no
// terminal can scroll, select or search. Helmyard starts them on the normal screen, unless the
// user chose a screen for them.
const (
	// ClaudeNormalScreen keeps Claude on the normal screen. An older one does not know it.
	ClaudeNormalScreen = "CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN"
	claudeFullScreen   = "CLAUDE_CODE_NO_FLICKER"
	// codexNormalScreen is what --no-alt-screen says, as a setting: an older Codex ignores a
	// setting that it does not know, and does not start with an unknown option.
	codexNormalScreen = `tui.alternate_screen="never"`
)

// ScreenEnv are the variables with which a user chooses the screen of Claude.
var ScreenEnv = []string{ClaudeNormalScreen, claudeFullScreen}

// Where the host's administrator sets the agents up, for all users.
var (
	claudeManagedDirs = []string{"/etc/claude-code", "/Library/Application Support/ClaudeCode"}
	codexSystemDir    = "/etc/codex"
)

// ScreenSetup is what can say which screen an agent of a session draws on.
type ScreenSetup struct {
	// ConfigDir is the folder of the agent's own files, and Cwd the one it starts in.
	ConfigDir, Cwd string
	Command        []string
	// HasEnv reports that the agent gets the variable.
	HasEnv func(name string) bool
}

// ScreenChosen reports that the user chose the screen for the agent: in its configuration, its
// environment or its command. A file that cannot be read chooses nothing.
func ScreenChosen(h store.Harness, s ScreenSetup) bool {
	switch h {
	case store.HarnessClaude:
		return claudeScreenChosen(s)
	case store.HarnessCodex:
		return codexScreenChosen(s)
	}
	return false
}

func claudeScreenChosen(s ScreenSetup) bool {
	if slices.ContainsFunc(ScreenEnv, s.HasEnv) {
		return true
	}
	for i, arg := range s.Command {
		if slices.ContainsFunc(ScreenEnv, func(name string) bool { return strings.Contains(arg, name) }) {
			return true
		}
		value, ok := strings.CutPrefix(arg, settingsFlag+"=")
		if !ok && arg == settingsFlag && i+1 < len(s.Command) {
			value, ok = s.Command[i+1], true
		}
		if !ok {
			continue
		}
		// The option takes the settings themselves or the name of their file.
		if strings.HasPrefix(strings.TrimSpace(value), "{") {
			if claudeSettingsChoose([]byte(value)) {
				return true
			}
		} else if claudeFileChooses(inFolder(s.Cwd, value)) {
			return true
		}
	}
	files := []string{
		filepath.Join(s.ConfigDir, "settings.json"),
		filepath.Join(s.Cwd, ".claude", "settings.json"),
		filepath.Join(s.Cwd, ".claude", "settings.local.json"),
	}
	for _, dir := range claudeManagedDirs {
		parts, _ := filepath.Glob(filepath.Join(dir, "managed-settings.d", "*.json")) // the pattern is good
		files = append(append(files, filepath.Join(dir, "managed-settings.json")), parts...)
	}
	return slices.ContainsFunc(files, claudeFileChooses)
}

func claudeFileChooses(path string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && claudeSettingsChoose(raw)
}

// claudeSettingsChoose looks for the renderer that /tui saves, and for the variables, which the
// settings give Claude too.
func claudeSettingsChoose(raw []byte) bool {
	var settings struct {
		TUI json.RawMessage            `json:"tui"`
		Env map[string]json.RawMessage `json:"env"`
	}
	if json.Unmarshal(raw, &settings) != nil {
		return false
	}
	return settings.TUI != nil || slices.ContainsFunc(ScreenEnv, func(name string) bool { return settings.Env[name] != nil })
}

func codexScreenChosen(s ScreenSetup) bool {
	if slices.ContainsFunc(s.Command, func(arg string) bool { return arg == "--no-alt-screen" || strings.Contains(arg, "alternate_screen") }) {
		return true
	}
	files := []string{
		filepath.Join(s.ConfigDir, "config.toml"),
		filepath.Join(codexSystemDir, "config.toml"),
		filepath.Join(codexSystemDir, "managed_config.toml"),
	}
	// A profile has a file of its own.
	for _, name := range codexProfiles(s.Command) {
		files = append(files, filepath.Join(s.ConfigDir, name+".config.toml"))
	}
	// A project can have its own, in its folder or above.
	for dir := s.Cwd; filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		files = append(files, filepath.Join(dir, ".codex", "config.toml"))
		if dir == filepath.Dir(dir) {
			break
		}
	}
	return slices.ContainsFunc(files, codexFileChooses)
}

// codexProfiles are the ones that the command names.
func codexProfiles(command []string) (names []string) {
	for i, arg := range command {
		name, ok := strings.CutPrefix(arg, "--profile=")
		if !ok && (arg == "--profile" || arg == "-p") && i+1 < len(command) {
			name, ok = command[i+1], true
		}
		if ok && name != "" && name == filepath.Base(name) {
			names = append(names, name)
		}
	}
	return names
}

// codexFileChooses looks for the key in any table or profile, outside comments.
func codexFileChooses(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(raw)) {
		line, _, _ = strings.Cut(line, "#")
		if key, _, ok := strings.Cut(line, "="); ok && strings.Contains(key, "alternate_screen") {
			return true
		}
		// An inline table has it after its own name.
		if strings.Contains(line, "{") && strings.Contains(line, "alternate_screen") {
			return true
		}
	}
	return false
}

func inFolder(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}
