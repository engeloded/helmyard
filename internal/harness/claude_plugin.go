package harness

import (
	"cmp"
	"context"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/claudemod"
)

// pluginTimeout is how long the start of a session waits at most to hear whether Claude takes a plugin.
const pluginTimeout = 5 * time.Second

// ClaudeTellsSettings reports that this version can run the plugin that tells what Claude runs with.
func ClaudeTellsSettings(version string) bool {
	// Claude Code 2.1.333 gave plugins the permission mode.
	return slices.Compare(versionParts(version), []int{2, 1, 333}) >= 0
}

// ClaudeTakesPlugin asks the command that will launch Claude to list its plugins along with this one.
// Where a policy forbids the option Claude ends with an error, as it then would at the start.
func ClaudeTakesPlugin(ctx context.Context, command []string, dir string, env []string, pluginDir string) bool {
	ctx, cancel := context.WithTimeout(ctx, pluginTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], append(slices.Clone(command[1:]), claudemod.PluginOption, pluginDir, "plugin", "list", "--json")...)
	cmd.Dir, cmd.Env = dir, env
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil
}

// ClaudeModelEnv names a model for Claude where no option does.
const ClaudeModelEnv = "ANTHROPIC_MODEL"

// claudeModelNames are the variables that say which model a name of Claude's stands for, and those that
// have another service than the maker's say it.
var claudeModelNames = []string{
	"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_ANTHROPIC_AWS",
}

// ClaudeServiceNames are the variables that ClaudeHasOwnModels looks up.
var ClaudeServiceNames = append([]string{claudeBaseURL}, claudeModelNames...)

// ClaudeHasOwnModels reports that a Claude with these variables and the settings in this folder, which
// count more, has its models from another service than the maker's, or its own names for them.
func ClaudeHasOwnModels(configDir string, env func(string) string) bool {
	get := claudeSettings(configDir).variable(env)
	return ClaudeGateway(configDir, env) != nil || slices.ContainsFunc(claudeModelNames, func(name string) bool { return get(name) != "" })
}

// ClaudeModelOption is the model that a command line of Claude names, "" for none.
func ClaudeModelOption(argv []string) (model string) {
	for i, arg := range argv {
		if arg == "--" {
			break // the prompt comes next
		}
		if value, ok := strings.CutPrefix(arg, "--model="); ok {
			model = value
		} else if arg == "--model" && i+1 < len(argv) {
			model = argv[i+1]
		}
	}
	return model
}

// ClaudeReported is what Claude said of itself through SessionBay's plugin. An ID without the mark of the
// larger window says nothing: some models have no other.
func ClaudeReported(modelID, mode, effort string) Setup {
	set := Setup{Model: ModelName(modelID), ModelID: strings.TrimSuffix(modelID, claudeLarger), Effort: effort, Mode: cmp.Or(ClaudeMode(mode), mode)}
	if set.ModelID != modelID {
		set.Window = WindowLarger
	}
	return set
}
