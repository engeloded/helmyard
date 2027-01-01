// Package agentconf shows and changes the agents' own global configuration: Claude Code's
// settings.json and CLAUDE.md, and Codex's config.toml and AGENTS.md.
//
// Their files are the truth, and hold much that is none of the app's business. So only the values
// that Fields names are read into an answer, never a variable's value, a header or an argument.
// A change writes only the keys that it is about, after a backup, and only while the file is the
// one that was shown.
//
// The keys are those of the agents' documentation, and were tried with Claude Code 2.1.358 and
// Codex 0.180.0.
package agentconf

import "github.com/engeloded/sessionbay/internal/store"

// Choice is one value of a setting.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	// Risk is said before it is saved.
	Risk string `json:"risk,omitempty"`
}

// Spec is where one agent keeps a setting, and what it can be.
type Spec struct {
	// Key is what the agent calls it, for the user to read.
	Key     string   `json:"key"`
	Choices []Choice `json:"choices,omitempty"`
	// Default says what holds while nothing is set.
	Default string `json:"default,omitempty"`
	Note    string `json:"note,omitempty"`

	path []string
	// open admits values besides the choices, which come from the agent's list of models.
	open bool
}

// Kind is how a setting is changed.
type Kind string

// The kinds.
const (
	KindModel  Kind = "model"
	KindEffort Kind = "effort"
	KindChoice Kind = "choice"
	KindFlag   Kind = "flag"
	KindNumber Kind = "number"
	KindText   Kind = "text"
)

// Field is one setting. One that several agents have is shared, and stands in the list once.
type Field struct {
	ID     string                 `json:"id"`
	Label  string                 `json:"label"`
	About  string                 `json:"about"`
	Kind   Kind                   `json:"kind"`
	Agents map[store.Harness]Spec `json:"agents"`
}

func words(values ...string) (out []Choice) {
	for _, v := range values {
		out = append(out, Choice{Value: v, Label: v})
	}
	return out
}

func claude(s Spec) map[store.Harness]Spec { return map[store.Harness]Spec{store.HarnessClaude: s} }
func codex(s Spec) map[store.Harness]Spec  { return map[store.Harness]Spec{store.HarnessCodex: s} }
func both(a, b Spec) map[store.Harness]Spec {
	return map[store.Harness]Spec{store.HarnessClaude: a, store.HarnessCodex: b}
}

// The settings that are not one key with one value.
const (
	idModel     = "model"
	idEffort    = "effort"
	idSubagents = "subagents"
	idSandbox   = "sandbox"
)

const (
	defaultOn = "on"
	launched  = "Sessions started from SessionBay use the permission mode chosen there instead."
)

var fields = []Field{
	{ID: idModel, Label: "Model", About: "The model of a new session.", Kind: KindModel, Agents: both(
		Spec{Key: "model", path: []string{"model"}, open: true},
		Spec{Key: "model", path: []string{"model"}, open: true},
	)},
	{ID: idEffort, Label: "Reasoning effort", About: "How much the model thinks. More takes longer and uses more tokens.", Kind: KindEffort, Agents: both(
		Spec{Key: "modelSettings.<model>.effortLevel", Choices: words("low", "medium", "high", "xhigh"), Default: "the model's own",
			Note: "Claude Code keeps a level for each model. This is the one of the model above."},
		Spec{Key: "model_reasoning_effort", path: []string{"model_reasoning_effort"}, open: true, Default: "the model's own",
			Choices: words("low", "medium", "high", "xhigh", "max")},
	)},
	{ID: idSubagents, Label: "Subagents", About: "Whether the agent may start helpers of its own. They use more tokens.", Kind: KindFlag, Agents: both(
		Spec{Key: "permissions.deny: Agent", Default: defaultOn},
		Spec{Key: "agents.enabled", path: []string{"agents", "enabled"}, Default: defaultOn},
	)},
	{ID: "subagent_model", Label: "Subagent model", About: "The model of subagents that name none themselves.", Kind: KindModel, Agents: both(
		Spec{Key: "env.CLAUDE_CODE_SUBAGENT_MODEL", path: []string{"env", "CLAUDE_CODE_SUBAGENT_MODEL"}, open: true,
			Note: "The built-in Explore and Plan subagents keep their own model."},
		Spec{Key: "agents.default_subagent_model", path: []string{"agents", "default_subagent_model"}, open: true},
	)},
	{ID: "subagent_effort", Label: "Subagent effort", About: "The reasoning effort of subagents that name none themselves.", Kind: KindChoice, Agents: both(
		Spec{Key: "env.CLAUDE_CODE_SUBAGENT_EFFORT", path: []string{"env", "CLAUDE_CODE_SUBAGENT_EFFORT"}, Choices: words("low", "medium", "high", "xhigh", "max")},
		Spec{Key: "agents.default_subagent_reasoning_effort", path: []string{"agents", "default_subagent_reasoning_effort"}, open: true,
			Choices: words("low", "medium", "high", "xhigh", "max")},
	)},
	{ID: "permissions", Label: "Permission mode", About: "What the agent does without asking. " + launched, Kind: KindChoice, Agents: both(
		Spec{Key: "permissions.defaultMode", path: []string{"permissions", "defaultMode"}, Choices: []Choice{
			{Value: "default", Label: "Ask before edits and commands"},
			{Value: "acceptEdits", Label: "Accept edits"},
			{Value: "plan", Label: "Plan only"},
			{Value: "auto", Label: "Auto: a classifier decides"},
			{Value: "dontAsk", Label: "Refuse whatever would ask"},
			{Value: "bypassPermissions", Label: "Never ask", Risk: "Claude Code then runs everything without asking."},
		}},
		Spec{Key: "approval_policy", path: []string{"approval_policy"}, Choices: []Choice{
			{Value: "on-request", Label: "Ask when the model wants to"},
			{Value: "never", Label: "Never ask", Risk: "Codex then never asks. Only its sandbox limits what it does."},
		}},
	)},
	{ID: idSandbox, Label: "Sandbox", About: "Limits which files and network the agent's commands reach.", Kind: KindChoice, Agents: both(
		Spec{Key: "sandbox.enabled", path: []string{"sandbox", "enabled"}, Default: "off", Choices: []Choice{{Value: "true", Label: "On"}, {Value: "false", Label: "Off"}},
			Note: "On Linux it needs bubblewrap and socat. Without them commands run outside a sandbox."},
		Spec{Key: "sandbox_mode", path: []string{"sandbox_mode"}, Note: launched, Choices: []Choice{
			{Value: "read-only", Label: "Read only"},
			{Value: "workspace-write", Label: "Write in the project"},
			{Value: "danger-full-access", Label: "No sandbox", Risk: "Codex's commands then reach all your files and the network."},
		}},
	)},

	{ID: "claude_sandbox_auto", Label: "Sandboxed commands run without asking", About: "Only while the sandbox is on.", Kind: KindFlag, Agents: claude(
		Spec{Key: "sandbox.autoAllowBashIfSandboxed", path: []string{"sandbox", "autoAllowBashIfSandboxed"}, Default: "off"})},
	{ID: "claude_thinking", Label: "Extended thinking", About: "Newer models always think, whatever this says.", Kind: KindFlag, Agents: claude(
		Spec{Key: "alwaysThinkingEnabled", path: []string{"alwaysThinkingEnabled"}, Default: defaultOn})},
	{ID: "claude_compact", Label: "Compact by itself", About: "Sums up a conversation that nears the end of its context.", Kind: KindFlag, Agents: claude(
		Spec{Key: "autoCompactEnabled", path: []string{"autoCompactEnabled"}, Default: defaultOn})},
	{ID: "claude_memory", Label: "Auto memory", About: "Claude keeps notes for later sessions.", Kind: KindFlag, Agents: claude(
		Spec{Key: "autoMemoryEnabled", path: []string{"autoMemoryEnabled"}, Default: defaultOn})},
	{ID: "claude_language", Label: "Language", About: "The language that Claude answers in, such as japanese.", Kind: KindText, Agents: claude(
		Spec{Key: "language", path: []string{"language"}})},
	{ID: "claude_updates", Label: "Update channel", About: "Which releases Claude Code updates itself to.", Kind: KindChoice, Agents: claude(
		Spec{Key: "autoUpdatesChannel", path: []string{"autoUpdatesChannel"}, Default: "latest", Choices: words("latest", "stable")})},

	{ID: "codex_reviewer", Label: "Who reviews approvals", About: "Whether you or an automatic review answers what Codex asks.", Kind: KindChoice, Agents: codex(
		Spec{Key: "approvals_reviewer", path: []string{"approvals_reviewer"}, Default: "you", Choices: []Choice{
			{Value: "user", Label: "You"},
			{Value: "auto_review", Label: "Automatic review", Risk: "A model then answers Codex's requests for approval in your place."},
		}})},
	{ID: "codex_network", Label: "Network in the sandbox", About: "Lets commands use the network in the sandbox that can write in the project.", Kind: KindFlag, Agents: codex(
		Spec{Key: "sandbox_workspace_write.network_access", path: []string{"sandbox_workspace_write", "network_access"}, Default: "off"})},
	{ID: "codex_web", Label: "Web search", About: "Cached reads an index of OpenAI, live reads the web.", Kind: KindChoice, Agents: codex(
		Spec{Key: "web_search", path: []string{"web_search"}, Default: "cached", Choices: words("disabled", "cached", "indexed", "live")})},
	{ID: "codex_threads", Label: "Subagents at once", About: "The most that one session has open.", Kind: KindNumber, Agents: codex(
		Spec{Key: "agents.max_concurrent_threads_per_session", path: []string{"agents", "max_concurrent_threads_per_session"}})},
	{ID: "codex_plan_effort", Label: "Effort in Plan mode", About: "The reasoning effort while Codex plans.", Kind: KindChoice, Agents: codex(
		Spec{Key: "plan_mode_reasoning_effort", path: []string{"plan_mode_reasoning_effort"}, open: true, Choices: words("low", "medium", "high", "xhigh", "max")})},
	{ID: "codex_summary", Label: "Reasoning summary", About: "How much of its reasoning Codex shows.", Kind: KindChoice, Agents: codex(
		Spec{Key: "model_reasoning_summary", path: []string{"model_reasoning_summary"}, Choices: words("auto", "concise", "detailed", "none")})},
	{ID: "codex_verbosity", Label: "Length of answers", About: "How long the model's answers are.", Kind: KindChoice, Agents: codex(
		Spec{Key: "model_verbosity", path: []string{"model_verbosity"}, Choices: words("low", "medium", "high")})},
}

// Fields are the settings of these agents, the shared ones first.
func Fields(agents []store.Harness) []Field {
	out := []Field{}
	for _, f := range fields {
		has := map[store.Harness]Spec{}
		for _, h := range agents {
			if spec, ok := f.Agents[h]; ok {
				has[h] = spec
			}
		}
		if len(has) > 0 {
			f.Agents = has
			out = append(out, f)
		}
	}
	return out
}
