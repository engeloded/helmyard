package harness

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/engeloded/sessionbay/internal/store"
)

// Both agents can draw full screen, on the alternate screen, with a history of their own that no
// terminal can scroll, select or search. SessionBay starts them on the normal screen, unless the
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

// maxSettings is far more than any settings file has.
const maxSettings = 4 << 20

// readSettings reads a settings file. Part of them are a project's, which may put anything
// there: only a regular file is read, without waiting for it, and no more than maxSettings. A
// folder that is not known gives a relative path, which would be read from where the daemon runs.
func readSettings(path string) ([]byte, bool) {
	// Not cleaned: behind a link, ".." leads elsewhere than the names say.
	if !strings.HasPrefix(path, string(filepath.Separator)) {
		return nil, false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSettings+1))
	return raw, err == nil && len(raw) <= maxSettings
}

func claudeFileChooses(path string) bool {
	raw, ok := readSettings(path)
	return ok && claudeSettingsChoose(raw)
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

// codexScreenKey is the setting, of all profiles or of one.
var codexScreenKey = regexp.MustCompile(`^(?:profiles\..+\.)?tui\.alternate_screen$`)

// codexFileChooses looks for the setting of the screen outside comments. A key of that name in
// another table, as a variable of an MCP server, is not it.
func codexFileChooses(path string) bool {
	raw, ok := readSettings(path)
	if !ok {
		return false
	}
	table := "" // with its dot, "" above the first
	for line := range strings.Lines(withoutMultilineStrings(string(raw))) {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			table = tomlKey(strings.Trim(line, "[]")) + "."
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		full := table + tomlKey(key)
		if codexScreenKey.MatchString(full) {
			return true
		}
		// An inline table has it after its own name.
		profile := full == "profiles" || strings.HasPrefix(full, "profiles.")
		if strings.Contains(value, "{") && strings.Contains(value, "alternate_screen") &&
			(full == "tui" || profile && (strings.HasSuffix(full, ".tui") || strings.Contains(value, "tui"))) {
			return true
		}
	}
	return false
}

// withoutMultilineStrings empties the strings of several lines, whose lines are no settings.
// Quotes in a comment or in a string of one line begin none.
func withoutMultilineStrings(toml string) string {
	var out strings.Builder
	quote := "" // what ends the string or comment that is open
	for i := 0; i < len(toml); i++ {
		rest := toml[i:]
		switch {
		case quote == "":
			switch c := toml[i]; {
			case strings.HasPrefix(rest, `"""`), strings.HasPrefix(rest, "'''"):
				quote = rest[:3]
				out.WriteString(quote)
				i += 2
				continue
			case c == '"' || c == '\'':
				quote = rest[:1]
			case c == '#':
				quote = "\n"
			}
		case toml[i] == '\\' && quote[0] == '"' && i+1 < len(toml):
			// Only a basic string has escapes.
			if len(quote) == 1 {
				out.WriteString(rest[:2])
			}
			i++
			continue
		// A string of several lines can end in up to two quotes of its own before the three.
		case strings.HasPrefix(rest, quote) && (len(quote) != 3 || len(rest) == 3 || rest[3] != quote[0]):
			out.WriteString(quote)
			i += len(quote) - 1
			quote = ""
			continue
		case len(quote) == 3:
			continue
		}
		out.WriteByte(toml[i])
	}
	return out.String()
}

// tomlKey is a key or the name of a table without quotes and blanks.
func tomlKey(s string) string {
	return strings.NewReplacer(`"`, "", "'", "", " ", "", "\t", "").Replace(s)
}

func inFolder(dir, path string) string {
	if filepath.IsAbs(path) || dir == "" {
		return path
	}
	// Not filepath.Join, which cleans: see readSettings.
	return dir + string(filepath.Separator) + path
}
