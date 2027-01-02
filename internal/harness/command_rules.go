package harness

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/store"
)

// CommandRules is how Chat treats an agent's commands. It names only what is special: any other
// command, also a new one, is offered and typed as it is.
type CommandRules struct {
	// First stand on top of the others.
	First []string
	// Shows are those that by themselves only open a page or show something. The menu sends them at
	// once. Any other goes into the message box, since it can start a turn: also one that is new.
	Shows []string
	// Model are those that choose the model or its effort. Typed, they would do that for all new
	// sessions, so Chat has a list of its own for it.
	Model []string
	// Defaults save something that counts for new sessions too, so the user has to be sure. Each is
	// what the message begins with, and "*" stands for any text after it.
	Defaults []string
	// Loses are those that give something up, such as the conversation so far.
	Loses []string
	// Asks are not offered, since they leave the session or start something beside it. Typed by
	// hand they are sent once the user is sure.
	Asks []string
	// Elsewhere are not offered, since Chat has the same in its own place. Typed by hand they are
	// sent as they are.
	Elsewhere []string
	// Terminal are never typed from Chat: they end the session, or are about the terminal itself.
	Terminal []string
	// Quits are words without a "/" that end the session too, when they are the whole message.
	Quits []string
	// Reads are among the Defaults by their name, but save nothing.
	Reads []string
	// OnScreen says that what a command answers stands on the screen only, not in the conversation.
	OnScreen bool
	// Loading is a row of such an answer that stands there as long as the agent still waits for the
	// rest, nil when it writes none.
	Loading *regexp.Regexp
	// Servers is how the agent shows its MCP servers.
	Servers ServerPages
	// Shell is how the agent runs a line that begins with "!", nil when Chat has it run none.
	Shell *ShellRules
	// Popup is the program with an empty home, whose list of commands is read from its screen: it
	// tells the built-in ones nowhere else. files are put into that home first.
	Popup func(home string) (argv []string, files map[string]string)
}

// ShellRules is what differs between the agents about a shell line. The same in all is that a "!"
// at the start of an empty message box changes that to shell mode, with the "!" as its mark.
type ShellRules struct {
	// Untold says that the conversation has nothing of the line until it ended. Only the agent's
	// process says that it is busy, and Runs.
	Untold bool
	// Runs reads from the rows below the message box whether a turn or a line runs, which subagents
	// alone are not. It is not known without the row that tells.
	Runs func(below []string) (runs, known bool)
	// ComesBack says that a line which the user stops is in the message box again.
	ComesBack bool
}

// claudeToStop is in the row of the mode while a turn or a line runs. A narrow terminal cuts the row.
var claudeToStop = regexp.MustCompile(`\besc to (?:interrupt|i\w*…)`)

// claudeRuns reads the row of the mode, which every mode has. The agents ("← 2 agents") come last
// there, so a row that is cut before them can have lost the rest.
func claudeRuns(below []string) (runs, known bool) {
	at := slices.IndexFunc(below, claudeMode.MatchString)
	if at < 0 {
		return false, false
	}
	row := strings.TrimSpace(below[at])
	runs = claudeToStop.MatchString(row)
	return runs, runs || !strings.HasSuffix(row, "…") || strings.Contains(row, "← ")
}

var claudeRules = CommandRules{
	First: []string{"/mcp", "/permissions", "/status", "/usage", "/compact", "/clear", "/resume"},
	Shows: []string{"/add-dir", "/autocompact", "/changelog", "/config", "/context", "/export", "/help", "/hooks", "/list-agents", "/mcp", "/memory",
		"/output-style", "/permissions", "/plugin", "/resume", "/rewind", "/sandbox", "/skills", "/status", "/tasks", "/usage", "/workflows"},
	Model: []string{"/model", "/effort"},
	Defaults: []string{"/fast", "/autocompact *", "/config *", "/settings *", "/output-style *", "/plugin *", "/plugins *", "/marketplace *",
		"/sandbox *", "/mcp enable", "/mcp disable"},
	Loses:     []string{"/compact", "/clear"},
	Asks:      []string{"/background", "/batch", "/branch", "/fork", "/rc", "/remote-control", "/subtask"},
	Elsewhere: []string{"/diff"},
	Terminal: []string{"/exit", "/quit", "/q", "/login", "/logout", "/color", "/copy", "/focus", "/ide", "/keybindings", "/mobile", "/radio",
		"/scroll-speed", "/statusline", "/stickers", "/terminal-setup", "/theme", "/tui", "/vim"},
	Quits:   []string{"exit", "quit", ":q", ":wq", ":q!", ":wq!"},
	Reads:   []string{"/plugin list", "/plugins list"},
	Servers: claudeServers,
	Shell:   &ShellRules{Untold: true, ComesBack: true, Runs: claudeRuns},
	Popup: func(home string) ([]string, map[string]string) {
		config, _ := json.Marshal(map[string]any{ // strings and bools only
			"hasCompletedOnboarding": true, "theme": "dark",
			"projects":              map[string]any{home: map[string]any{"hasTrustDialogAccepted": true}},
			"customApiKeyResponses": map[string]any{"approved": []string{"none"}},
		})
		return []string{"claude", "--strict-mcp-config", "--settings", claudeOffline}, map[string]string{".claude.json": string(config)}
	},
}

var codexRules = CommandRules{
	First: []string{"/mcp", "/permissions", "/status", "/compact", "/clear", "/new", "/resume"},
	Shows: []string{"/agents", "/config", "/experimental", "/export", "/hooks", "/mcp", "/permissions", "/plugins", "/ps", "/pwd",
		"/resume", "/skills", "/status", "/warnings"},
	Model:     []string{"/model", "/effort"},
	Defaults:  []string{"/fast", "/import", "/config *", "/experimental *", "/plugins *", "/mcp login", "/mcp logout"},
	Loses:     []string{"/compact", "/clear", "/new"},
	Asks:      []string{"/archive", "/daemon", "/fork", "/persistent", "/rc", "/worktree"},
	Elsewhere: []string{"/diff"},
	// /memories and /subagents ask above the message box, which stays in sight with the keys gone
	// from it. Chat cannot tell that from a conversation that shows the same.
	Terminal: []string{"/exit", "/quit", "/logout", "/delete", "/copy", "/ide", "/keymap", "/memories", "/pets", "/raw", "/statusline",
		"/subagents", "/theme", "/title", "/tui", "/vim", "/voice"},
	OnScreen: true,
	Loading:  codexLoading,
	Servers:  codexServers,
	Shell:    &ShellRules{},
	Popup: func(home string) ([]string, map[string]string) {
		config := "model_provider = \"none\"\n[model_providers.none]\nname = \"none\"\nbase_url = \"http://127.0.0.1:1/v1\"\nwire_api = \"responses\"\n" +
			"[projects.\"" + home + "\"]\ntrust_level = \"trusted\"\n"
		return []string{"codex", "--no-daemon", "-c", codexUpdateCheckOff}, map[string]string{filepath.Join(".codex", "config.toml"): config}
	},
}

// RulesOf is how Chat treats the commands of an agent. A shell has none.
func RulesOf(h store.Harness) CommandRules {
	switch h {
	case store.HarnessClaude:
		return claudeRules
	case store.HarnessCodex:
		return codexRules
	default:
		return CommandRules{}
	}
}

// CommandRule is what Chat does with a command, "" when nothing special.
type CommandRule string

const (
	RuleFirst     CommandRule = "first"
	RuleModel     CommandRule = "model"
	RuleDefault   CommandRule = "default"
	RuleAsk       CommandRule = "ask"
	RuleTerminal  CommandRule = "terminal"
	RuleElsewhere CommandRule = "elsewhere"
)

// CommandName is what a message begins with, up to any white space: a line break ends the name of
// a command as well as a blank does.
func CommandName(message string) string {
	if words := strings.Fields(message); len(words) > 0 {
		return words[0]
	}
	return ""
}

// Of finds the rule for the command that a message begins with.
func (r CommandRules) Of(message string) CommandRule {
	name := strings.ToLower(CommandName(message))
	starts := func(entry string) bool { return begins(message, entry) }
	switch {
	case slices.Contains(r.Terminal, name), slices.Contains(r.Quits, strings.ToLower(strings.TrimSpace(message))):
		return RuleTerminal
	case slices.Contains(r.Model, name):
		return RuleModel
	case slices.ContainsFunc(r.Defaults, starts) && !slices.ContainsFunc(r.Reads, starts):
		return RuleDefault
	case slices.Contains(r.Asks, name):
		return RuleAsk
	case slices.Contains(r.Elsewhere, name):
		return RuleElsewhere
	case slices.Contains(r.First, name):
		return RuleFirst
	}
	return ""
}

// begins says whether the message has the words of the entry first. A "*" at its end is any word.
func begins(message, entry string) bool {
	words, want := strings.Fields(strings.ToLower(message)), strings.Fields(entry)
	if len(words) < len(want) {
		return false
	}
	for i, w := range want {
		if w != "*" && w != words[i] {
			return false
		}
	}
	return true
}

// Arrange puts the program's built-in commands before what it told itself, the first ones on top,
// and marks each with its rule. What both name keeps the longer description.
func (r CommandRules) Arrange(builtin, told []Command) []Command {
	var all []Command
	for _, c := range append(slices.Clone(builtin), told...) {
		if at := slices.IndexFunc(all, func(known Command) bool { return known.Name == c.Name }); at >= 0 {
			c.Skill = c.Skill && all[at].Skill
			all[at] = c
			continue
		}
		all = append(all, c)
	}
	for i := range all {
		name := all[i].Name
		all[i].Rule, all[i].Loses = r.Of(name), slices.Contains(r.Loses, name)
		all[i].Shows = !all[i].Skill && slices.Contains(r.Shows, name)
	}
	place := func(c Command) int {
		if at := slices.Index(r.First, c.Name); at >= 0 {
			return at
		}
		if c.Skill {
			return len(r.First) + 1
		}
		return len(r.First)
	}
	slices.SortStableFunc(all, func(a, b Command) int { return place(a) - place(b) })
	return all
}

var popupRow = regexp.MustCompile(`^\s*[❯›]?\s*(/[a-z][a-z0-9:_-]*)\s{2,}(\S.*?)\s*$`)

// PopupCommands are those in the rows of a program's own list.
func PopupCommands(rows []string) []Command {
	var found []Command
	for _, row := range rows {
		if m := popupRow.FindStringSubmatch(row); m != nil {
			found = append(found, Command{Name: m[1], Description: m[2]})
		}
	}
	return found
}
