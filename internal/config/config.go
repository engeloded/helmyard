// Package config reads the user's configuration. It is strict: a file with anything in it
// that is not understood is refused whole, with every problem and its line, so that a typing
// mistake never turns into a default the user did not ask for.
//
// Secrets are kept as references and read when an agent is started, so the configuration in
// memory, and anything printed of it, holds none.
package config

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/store"
)

// maxFile is far more than a configuration needs.
const maxFile = 1 << 20

// Tasks modes.
const (
	TasksOff     = "off"
	TasksJira    = "jira"
	TasksGitHub  = "github"
	TasksBuiltin = "builtin"
)

// Palettes are the colours the pages can have. The first is the default.
var Palettes = []string{"bay", "fern", "lichen", "lagoon", "iris", "paper", "graphite"}

// PaletteChoices are the palettes, and the choice that has the pages take the one of the season.
var PaletteChoices = append([]string{"seasons"}, Palettes...)

// DefaultListen is reached from this machine only.
const DefaultListen = "127.0.0.1:7171"

const (
	defaultTicketPattern = `[A-Z][A-Z0-9]+-[0-9]+`
	defaultMyTickets     = "assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC"
)

// Config is the configuration with its defaults filled in.
type Config struct {
	Agents       []Agent // in the file's order
	DefaultAgent string
	// Shell is what a session without an agent runs.
	Shell []string
	// OldTasks is the block that once named one source for the whole app. It does nothing; its token
	// is still kept from the sessions.
	OldTasks Tasks
	// Experimental turns on what is not tested enough to be offered.
	Experimental Experimental
	Projects     map[string]Project
	ProjectOrder []string // the keys of Projects in the file's order
	Actions      []Action // in the file's order: the first match is the main button
	// GroupBy lists what sessions are grouped by; the first that applies counts.
	GroupBy       []string
	TicketPattern *regexp.Regexp
	Permissions   store.PermissionMode
	Recovery      Recovery
	Alerts        Alerts
	Theme         Theme
	Updates       Updates
	Terminal      Terminal
	// HookFolders are folders whose sessions report also when the app did not start them.
	HookFolders []string
	// Listen is the IP address and the port that the daemon serves, where neither its flag nor its
	// variable names one.
	Listen         string
	AllowedOrigins []string
	// PublicURL is the address that links to the app open, "" to take one from the others.
	PublicURL string
	// Warnings are problems that do not keep the file from being used.
	Warnings []string
	// OldTasksWarning is the one of them about the top-level tasks block, "" without that block. Whoever has only that
	// has lost the tickets.
	OldTasksWarning string
	// Given are the paths of the keys that the file has, such as agents.work.models.
	Given []string
}

// Tasks says where the tickets of a project come from.
type Tasks struct {
	Mode string
	Site string // an https origin
	// CloudID sends the requests through Atlassian's address, for a token with scopes.
	CloudID   string
	Email     string
	Token     SecretRef
	MyTickets string
	// Boards are the projects of Jira or the repositories of GitHub that the page offers beside
	// the user's own tickets.
	Boards []string
	// OnlyBoards says that no ticket outside Boards is one of the project. It is false only for a
	// Jira without boards, whose tickets are all that the login can see.
	OnlyBoards bool
	// Pattern finds the keys of the project's tickets in the names of its sessions.
	Pattern *regexp.Regexp
	// Write lets the pages change tickets in Jira and on GitHub.
	Write bool
	// StartMoves moves a ticket to In Progress when the user starts a session from it.
	StartMoves bool
}

// Experimental holds the features that are off unless the file turns them on.
type Experimental struct {
	// Jira allows a project's tasks.mode jira, and GitHub github.
	Jira, GitHub bool
	// Tasks allows the ticket board: sessionbay tasks, sessionbay taskctl and a project's tasks.mode builtin.
	Tasks bool
}

// Modes are the values of a project's tasks.mode that are switched on, beside off. Without any, nothing of
// tickets and their actions is there.
func (e Experimental) Modes() (modes []string) {
	for _, one := range e.switches() {
		if one.on {
			modes = append(modes, one.mode)
		}
	}
	return modes
}

type modeSwitch struct {
	mode, path string
	on         bool
}

func (e Experimental) switches() []modeSwitch {
	return []modeSwitch{
		{TasksJira, "experimental.jira", e.Jira}, {TasksGitHub, "experimental.github", e.GitHub}, {TasksBuiltin, "experimental.tasks", e.Tasks},
	}
}

// Project is a folder to work in, and where its tickets come from, if it has any.
type Project struct {
	Folder string
	Tasks  Tasks
}

// HasTasks reports that some project has a source of tickets.
func (c *Config) HasTasks() bool {
	for _, p := range c.Projects {
		if p.Tasks.Mode != TasksOff {
			return true
		}
	}
	return false
}

// Recovery holds what happens after a reboot.
type Recovery struct {
	Default store.Recovery
	Helpers recovery.Helpers
	// Prompt is what a session that is to go on is asked to do.
	Prompt string
}

// Alerts says how the user is told that a session needs them.
type Alerts struct {
	Browser, Phone, HideTitles bool
	// SeenWithinMinutes is how long after the last input a page still counts as looked at, so
	// that a finished turn on it is seen; 0 means that a visible page is enough.
	SeenWithinMinutes int
	Ntfy              Ntfy
}

// Theme says how the pages look.
type Theme struct {
	Palette string
	Clock   bool
}

// Updates says whether the app looks for its own new releases. Codex leaves on Codex's check for
// its own at its start, which else is off.
type Updates struct{ Check, Codex bool }

func defaults() *Config {
	return &Config{
		Agents:        []Agent{{Name: "claude", Harness: store.HarnessClaude}, {Name: "codex", Harness: store.HarnessCodex}},
		DefaultAgent:  "claude",
		Shell:         defaultShell(),
		GroupBy:       []string{"epic", "ticket", "parent_session"},
		TicketPattern: regexp.MustCompile(defaultTicketPattern),
		Permissions:   store.PermissionAsk,
		Recovery:      Recovery{Default: store.RecoveryResume, Helpers: recovery.HelpersWithParent, Prompt: recovery.DefaultPrompt},
		Alerts: Alerts{Browser: true, HideTitles: true, SeenWithinMinutes: 5, Ntfy: Ntfy{
			Server: defaultNtfyServer, IncludeText: true, Priority: NtfyPriority{"high", "high", "high"},
		}},
		Theme:    Theme{Palette: Palettes[0], Clock: true},
		Updates:  Updates{Check: true},
		Terminal: Terminal{View: TerminalViewOwn, HistoryLimit: DefaultHistoryLimit, AgentScreen: AgentScreenNormal},
		Listen:   DefaultListen,
	}
}

// Load reads the file at path. Without one, the defaults apply. home is what ~/ stands for.
func Load(path, home string) (*Config, error) {
	file, err := ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !file.Exists {
		return defaults(), nil
	}
	return Parse(file.Text, path, home)
}

func parse(raw []byte, path, home string) (*Config, error) {
	return parseWith(newReader(path, home), raw)
}

func parseWith(r *reader, raw []byte) (*Config, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var document, second yaml.Node
	if err := decoder.Decode(&document); errors.Is(err, io.EOF) {
		return defaults(), nil
	} else if err != nil {
		return nil, r.syntax(err)
	}
	if err := decoder.Decode(&second); err == nil {
		r.fail(&second, field{}, "only one YAML document is allowed")
		return nil, r.err()
	} else if !errors.Is(err, io.EOF) {
		return nil, r.syntax(err)
	}
	// An alias could make the walk below visit one node very often.
	if r.refuseReferences(&document); r.err() != nil {
		return nil, r.err()
	}
	c := defaults()
	if root := document.Content[0]; !isNull(root) {
		r.top(root, c)
	}
	r.check(c)
	if err := r.err(); err != nil {
		return nil, err
	}
	c.Warnings, c.Given = r.warnings, slices.Sorted(maps.Keys(r.at))
	return c, nil
}
