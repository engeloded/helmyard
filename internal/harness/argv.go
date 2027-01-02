// Package harness knows the two agent programs: their options, and the files in which they
// keep their conversations.
package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/store"
)

// Options is what one start of an agent asks for.
type Options struct {
	// Command is the program and the arguments that come before the harness's own. It can be
	// a wrapper around the agent, which must pass the rest on.
	Command []string
	Model   string
	// Effort is how much the model thinks, "" for the agent's own choice.
	Effort         string
	PermissionMode store.PermissionMode
	Prompt         string
	// ConversationID is the conversation to continue, or for a new Claude session the id it
	// is to use. A new Codex session chooses its own.
	ConversationID string
	// Folder is where the session runs, "" to leave it to the agent. Only Codex is told, when it
	// resumes: it goes by the folder it remembers, and asks about one that was renamed.
	Folder string
	// DraftURL is where the agent reports the text of a message while it writes it, empty for
	// nowhere. Only Claude can.
	DraftURL string
	// DraftHeaders go with each report.
	DraftHeaders map[string]string
	// Name is what the conversation is called from this start on, "" to leave it as it is. Codex
	// has no option for one.
	Name string
	// NameHook is the program that hands Claude its next name with a message, "" for none.
	NameHook string
	// PluginDir is the folder of a plugin that Claude loads for this start only, "" for none.
	PluginDir string
	// OwnSubagents leaves the subagents of Codex as the user configured them.
	OwnSubagents bool
	// MayBypass lets Claude change to its most permissive mode later, whatever it begins with.
	MayBypass bool
	// UpdateCheck leaves Codex to look for a new version of itself, as the user set it up.
	// Without it, it does not: accepting its question about one quits it.
	UpdateCheck bool
	// NormalScreen keeps Codex off the alternate screen. Claude is told in its environment.
	NormalScreen bool
}

// ChoosesOwnID reports a harness that names a new conversation itself.
func ChoosesOwnID(h store.Harness) bool { return h == store.HarnessCodex }

// LaunchArgv is the command line of a new conversation, or of a shell, which gets nothing added.
func LaunchArgv(h store.Harness, o Options) ([]string, error) {
	switch h {
	case store.HarnessClaude:
		if o.ConversationID == "" {
			return nil, errors.New("harness: a new Claude session needs an id")
		}
		return claudeArgv(o, "--session-id")
	case store.HarnessCodex:
		return codexArgv(o, nil)
	case store.HarnessShell:
		if len(o.Command) == 0 || o.Prompt != "" {
			return nil, errors.New("harness: a shell needs a command and takes no prompt")
		}
		return slices.Clone(o.Command), nil
	}
	return nil, fmt.Errorf("harness: unknown harness %q", h)
}

// ResumeArgv is the command line that continues a conversation.
func ResumeArgv(h store.Harness, o Options) ([]string, error) {
	if o.ConversationID == "" {
		return nil, errors.New("harness: no conversation to resume")
	}
	switch h {
	case store.HarnessClaude:
		return claudeArgv(o, "--resume")
	case store.HarnessCodex:
		subcommand := []string{"resume", o.ConversationID}
		if o.Folder != "" {
			subcommand = append(subcommand, "--cd", o.Folder)
		}
		return codexArgv(o, subcommand)
	}
	return nil, fmt.Errorf("harness: unknown harness %q", h)
}

// ResumesConversation recognizes the arguments used to reopen a recorded conversation.
func ResumesConversation(h store.Harness, argv []string, id string) bool {
	if id == "" {
		return false
	}
	flag := "--resume"
	if h == store.HarnessCodex {
		flag = "resume"
	} else if h != store.HarnessClaude {
		return false
	}
	for i := 1; i+1 < len(argv); i++ {
		if argv[i] == flag && argv[i+1] == id {
			return true
		}
	}
	return false
}

// command returns a copy of the prefix, so that nothing appended reaches the caller's.
func (o Options) command(name string) []string {
	if len(o.Command) == 0 {
		return []string{name}
	}
	return slices.Clone(o.Command)
}

// withPrompt adds the prompt after "--": one that starts with a dash is no option. Codex runs
// one that starts with "!" in a shell, unless a space stands before it.
func (o Options) withPrompt(argv []string) []string {
	if o.Prompt == "" {
		return argv
	}
	return append(argv, "--", AsMessage(o.Prompt))
}

// ModeFor is the permission mode that an agent has for this one: Codex has no option to begin with a
// plan, and only reads instead.
func ModeFor(h store.Harness, mode store.PermissionMode) store.PermissionMode {
	if h == store.HarnessCodex && mode == store.PermissionPlan {
		return store.PermissionAsk
	}
	return mode
}

func claudeArgv(o Options, idOption string) ([]string, error) {
	argv := append(o.command("claude"), idOption, o.ConversationID)
	switch o.PermissionMode {
	case store.PermissionAsk:
		argv = append(argv, "--permission-mode", "default")
	case store.PermissionAcceptEdits:
		argv = append(argv, "--permission-mode", "acceptEdits")
	case store.PermissionPlan:
		argv = append(argv, "--permission-mode", "plan")
	case store.PermissionAuto:
		argv = append(argv, "--permission-mode", "auto")
	case store.PermissionYolo:
		argv = append(argv, "--dangerously-skip-permissions")
	default:
		return nil, fmt.Errorf("harness: unknown permission mode %q", o.PermissionMode)
	}
	if o.MayBypass && o.PermissionMode != store.PermissionYolo {
		argv = append(argv, claudeMayBypass)
	}
	if o.Model != "" {
		argv = append(argv, "--model", o.Model)
	}
	if o.Effort != "" {
		argv = append(argv, "--effort", o.Effort)
	}
	if o.Name != "" {
		argv = append(argv, NamingOf(store.HarnessClaude).AtStart(o.Name)...)
	}
	if o.PluginDir != "" {
		argv = append(argv, claudemod.PluginOption, o.PluginDir)
	}
	argv = append(argv, o.settingsFlags()...)
	return o.withPrompt(argv), nil
}

const (
	settingsFlag    = "--settings"
	claudeMayBypass = "--allow-dangerously-skip-permissions"
)

// draftTimeout is how many seconds Claude waits for an answer. It goes on writing meanwhile, but
// holds text back when several are missing.
const draftTimeout = 0.25

// nameTimeout is how many seconds Claude waits for the hook that names the conversation.
const nameTimeout = 2

// settingsFlags lets Claude report its text and ask for its name. Claude adds these settings to
// those of the user, whose own hooks run too, and whose files are not touched. Of a hook that gets
// no answer, and of one that says nothing, it shows nothing.
//
// It takes one --settings only. One that the user configured for the agent stays. Chat then shows a
// message once it is complete, and a new name arrives with the next start.
func (o Options) settingsFlags() []string {
	ownSettings := slices.ContainsFunc(o.Command, func(arg string) bool {
		return arg == settingsFlag || strings.HasPrefix(arg, settingsFlag+"=")
	})
	if ownSettings {
		return nil
	}
	type list = []map[string]any
	hooks := map[string]any{}
	if o.DraftURL != "" {
		hook := map[string]any{"type": "http", "url": o.DraftURL, "timeout": draftTimeout}
		if len(o.DraftHeaders) > 0 {
			hook["headers"] = o.DraftHeaders
		}
		hooks["MessageDisplay"] = list{{"hooks": list{hook}}}
	}
	if o.NameHook != "" {
		// A command and no address: Claude tells of an address that does not answer at every message.
		// The end keeps it quiet also when the program is gone.
		command := QuoteProgram(o.NameHook) + " " + NameHookCommand + " 2>/dev/null || true"
		hooks["UserPromptSubmit"] = list{{"hooks": list{{"type": "command", "command": command, "timeout": nameTimeout}}}}
	}
	if len(hooks) == 0 {
		return nil
	}
	settings, err := json.Marshal(map[string]any{"hooks": hooks})
	if err != nil {
		return nil // these can always be written
	}
	return []string{settingsFlag, string(settings)}
}

// NameHookCommand is what the program of NameHook is called with.
const NameHookCommand = "name-hook"

// QuoteProgram is the path of a program as one word of a shell's line.
func QuoteProgram(path string) string { return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'" }

// codexUpdateCheckOff keeps Codex from asking at its start whether to update.
const codexUpdateCheckOff = "check_for_update_on_startup=false"

// codexSubagentsOff keeps Codex from starting agents within itself: its setting for them, and both
// generations of the feature.
var codexSubagentsOff = []string{"-c", "agents.enabled=false", "-c", "features.multi_agent=false", "-c", "features.multi_agent_v2=false"}

func codexArgv(o Options, subcommand []string) ([]string, error) {
	argv := append(o.command("codex"), subcommand...)
	// Without this Codex hands the conversation to a background server that all its windows
	// share. The agent would then be outside the session: stopping would not end it, and
	// its transcript would not be found below the pane.
	argv = append(argv, "--no-daemon")
	if !o.UpdateCheck {
		argv = append(argv, "-c", codexUpdateCheckOff)
	}
	switch ModeFor(store.HarnessCodex, o.PermissionMode) {
	case store.PermissionAsk:
		argv = append(argv, "--ask-for-approval", "on-request", "--sandbox", "read-only")
	case store.PermissionAcceptEdits:
		argv = append(argv, "--ask-for-approval", "on-request", "--sandbox", "workspace-write")
	case store.PermissionAuto:
		argv = append(argv, "--approve-for-me")
	case store.PermissionYolo:
		argv = append(argv, "--dangerously-bypass-approvals-and-sandbox")
	default:
		return nil, fmt.Errorf("harness: unknown permission mode %q", o.PermissionMode)
	}
	if o.NormalScreen {
		argv = append(argv, "-c", codexNormalScreen)
	}
	if !o.OwnSubagents {
		argv = append(argv, codexSubagentsOff...)
	}
	if o.Model != "" {
		argv = append(argv, "-c", "model="+o.Model)
	}
	if o.Effort != "" { // it has no option of its own
		argv = append(argv, "-c", "model_reasoning_effort="+o.Effort)
	}
	return o.withPrompt(argv), nil
}
