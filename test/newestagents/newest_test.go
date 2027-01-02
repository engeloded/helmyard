//go:build newestagents && linux

// These tests run the real programs, with a made-up model on this machine and no login. They cost
// nothing. The programs get a home of their own and nothing of the caller's environment. Install them
// in a folder of their own, as .github/workflows/newest-agents.yml does, and run:
//
//	SESSIONBAY_NEWEST_AGENTS=/path/to/node_modules/.bin go test -tags newestagents -v ./test/newestagents
package newestagents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	agentsEnv = "SESSIONBAY_NEWEST_AGENTS"
	// rigEnv marks all processes of a test, to end them.
	rigEnv         = "SESSIONBAY_NEWEST_RIG"
	conversationID = "11111111-1111-4111-8111-111111111111"
	helpWait       = 30 * time.Second
	turnWait       = 90 * time.Second

	madeUpCommand = "echo made-up-output"
	madeUpOutput  = "made-up-output"
	madeUpFile    = "made-up.txt"
)

var agents = []store.Harness{store.HarnessClaude, store.HarnessCodex}

// rig is a home for the agents, in which nobody is logged in.
type rig struct {
	t    *testing.T
	dir  string
	home string
	work string
	env  []string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	programs := os.Getenv(agentsEnv)
	if !filepath.IsAbs(programs) {
		t.Fatalf("set %s to the folder of the programs, see the head of this file", agentsEnv)
	}
	// Not t.TempDir: its long name does not fit a socket.
	dir, err := os.MkdirTemp("", "hynew")
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, dir: dir, home: filepath.Join(dir, "home"), work: filepath.Join(dir, "work")}
	t.Cleanup(r.clean)
	temp := filepath.Join(dir, "tmp")
	for _, folder := range []string{r.home, r.work, temp, r.config(store.HarnessClaude), r.config(store.HarnessCodex)} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r.env = []string{"HOME=" + r.home, "PATH=" + programs + ":" + os.Getenv("PATH"), "TERM=xterm-256color", "LANG=C.UTF-8", "SHELL=/bin/sh",
		"TMPDIR=" + temp, "CLAUDE_CODE_TMPDIR=" + temp, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1", rigEnv + "=" + dir}
	for _, h := range agents {
		r.env = append(r.env, harness.ConfigDirEnv(h)+"="+r.config(h))
	}
	return r
}

func (r *rig) config(h store.Harness) string { return harness.DefaultConfigDir(h, r.home) }

func (r *rig) clean() {
	_ = r.tmux("kill-server").Run()
	err := procfs.End(context.Background(), 3*time.Second, func() ([]procfs.Process, error) { return procfs.WithEnv(rigEnv, r.dir) })
	if err != nil {
		r.t.Error(err)
	}
	if err := os.RemoveAll(r.dir); err != nil {
		r.t.Error(err)
	}
}

func (r *rig) tmux(args ...string) *exec.Cmd {
	cmd := exec.Command("tmux", append([]string{"-u", "-S", filepath.Join(r.dir, "tmux.sock"), "-f", "/dev/null"}, args...)...)
	cmd.Env = r.env
	return cmd
}

// run is what a program prints, such as its --help.
func (r *rig) run(argv ...string) string {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), helpWait)
	defer cancel()
	program, err := r.program(argv[0])
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, program, argv[1:]...)
	cmd.Env, cmd.Dir, cmd.WaitDelay = r.env, r.work, time.Second
	out, err := cmd.Output()
	if err != nil {
		r.t.Fatalf("%s: %v", strings.Join(argv, " "), err)
	}
	return string(out)
}

// program finds only what was installed for this, never the user's own.
func (r *rig) program(name string) (string, error) {
	path := filepath.Join(os.Getenv(agentsEnv), name)
	_, err := os.Stat(path)
	return path, err
}

// connect has the agents ask the made-up model. They need no login for that.
func (r *rig) connect(m *model) {
	r.t.Helper()
	r.env = append(r.env, "ANTHROPIC_BASE_URL="+m.URL, "ANTHROPIC_AUTH_TOKEN=made-up", "NO_PROXY=127.0.0.1")
	claude, err := json.Marshal(map[string]any{"hasCompletedOnboarding": true, "theme": "dark",
		"projects": map[string]any{r.work: map[string]any{"hasTrustDialogAccepted": true}}})
	if err != nil {
		r.t.Fatal(err)
	}
	codex := fmt.Sprintf("model_provider = \"made-up\"\n[model_providers.made-up]\nname = \"made-up\"\nbase_url = %q\nwire_api = \"responses\"\n"+
		"[projects.%q]\ntrust_level = \"trusted\"\n", m.URL+"/v1", r.work)
	for path, text := range map[string]string{
		// Beside the variable CLAUDE_CONFIG_DIR this file is inside the folder.
		filepath.Join(r.config(store.HarnessClaude), ".claude.json"):  string(claude),
		filepath.Join(r.config(store.HarnessClaude), "settings.json"): `{"skipDangerousModePermissionPrompt":true}`,
		filepath.Join(r.config(store.HarnessCodex), "config.toml"):    codex,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			r.t.Fatal(err)
		}
	}
}

// converse starts the agent as SessionBay does, waits until the conversation is as expected, and ends
// it. It returns the file of the conversation.
func (r *rig) converse(h store.Harness, argv []string, noted *notes, want expected) string {
	r.t.Helper()
	program, err := r.program(argv[0])
	if err != nil {
		r.t.Fatal(err)
	}
	argv = append([]string{"new-session", "-d", "-s", "agent", "-x", "120", "-y", "40", "-c", r.work, "--", program}, argv[1:]...)
	argv = append(argv, ";", "set-option", "-g", "remain-on-exit", "on")
	if out, err := r.tmux(argv...).CombinedOutput(); err != nil {
		r.t.Fatalf("tmux: %v: %s", err, out)
	}
	defer func() {
		_ = r.tmux("kill-server").Run()
		if err := procfs.End(context.Background(), 5*time.Second, func() ([]procfs.Process, error) { return procfs.WithEnv(rigEnv, r.dir) }); err != nil {
			r.t.Error(err)
		}
	}()
	path, problems := "", []string{"it wrote no conversation"}
	for deadline := time.Now().Add(turnWait); time.Now().Before(deadline) && !r.ended(); time.Sleep(300 * time.Millisecond) {
		found, err := harness.Transcripts(h, r.config(h))
		if err != nil {
			r.t.Fatal(err)
		}
		if len(found) == 0 {
			continue
		}
		if path = found[0].Path; len(found) > 1 {
			problems = []string{fmt.Sprintf("it wrote %d conversations, not one", len(found))}
			continue
		}
		if problems, err = problemsOf(path, harness.FormatOf(h), want); err != nil {
			r.t.Fatal(err)
		}
		if len(problems) == 0 {
			// Without this SessionBay would open a conversation twice.
			if pid, err := harness.OpenIn(h, r.config(h), found[0].ID); err != nil || pid == 0 {
				r.t.Errorf("SessionBay does not see that the conversation is open: %v", err)
			}
			break
		}
	}
	for _, problem := range append(problems, noted.problems()...) {
		r.t.Error(problem)
	}
	if len(problems) > 0 {
		screen, _ := r.tmux("capture-pane", "-p", "-S", "-200", "-t", "=agent:").Output()
		r.t.Fatalf("the screen:\n%s", blankLines.ReplaceAllString(string(screen), "\n"))
	}
	return path
}

var blankLines = regexp.MustCompile(`\n\s*\n`)

// ended says that the agent is gone, which it should not be by itself.
func (r *rig) ended() bool {
	dead, err := r.tmux("display-message", "-p", "-t", "=agent:", "#{pane_dead}").Output()
	return err == nil && strings.TrimSpace(string(dead)) == "1"
}

func TestVersions(t *testing.T) {
	r := newRig(t)
	for _, h := range agents {
		version := (&harness.Versions{Env: func() []string { return r.env }}).Of(context.Background(), filepath.Join(os.Getenv(agentsEnv), string(h)))
		if version == "" {
			t.Errorf("%s does not tell its version", h)
		}
		note := ""
		if harness.NewerThanTested(h, version) {
			note = ", which is newer than the last tested one, " + harness.Tested(h)
		}
		t.Logf("%s %s%s", h, version, note)
	}
}

// undocumented are options that SessionBay passes and the help does not have, with what was found out
// about each. That the programs take them is seen in TestEachPermissionMode.
var undocumented = map[store.Harness][]option{
	store.HarnessClaude: {
		{"--permission-mode", "default"}, // the help of 2.1.358 calls it "manual", and takes both
	},
}

var modes = []store.PermissionMode{store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionPlan, store.PermissionAuto, store.PermissionYolo}

// started is everything that SessionBay can tell an agent at its start.
func started(h store.Harness, mode store.PermissionMode, prompt, reportURL string) harness.Options {
	o := harness.Options{PermissionMode: mode, Prompt: prompt, Effort: "high", MayBypass: true}
	if h == store.HarnessClaude {
		o.ConversationID, o.Model, o.DraftURL = conversationID, "sonnet", reportURL
	} else {
		// The settings given with -c are in no help. So Codex refuses one that it does not know.
		o.Command = []string{"codex", "--strict-config"}
	}
	return o
}

func TestTheHelpHasOurOptions(t *testing.T) {
	r := newRig(t)
	type use struct {
		help []string // the program and the subcommand
		argv []string
	}
	uses := map[store.Harness][]use{
		// What internal/agentconf runs to change MCP servers.
		store.HarnessClaude: {
			{[]string{"claude", "mcp", "add-json"}, []string{"--scope", "user"}},
			{[]string{"claude", "mcp", "remove"}, []string{"--scope", "user"}},
		},
		// What is asked of the app-server is not in any help.
		store.HarnessCodex: {{[]string{"codex", "app-server"}, nil}},
	}
	for _, h := range agents {
		program := []string{string(h)}
		again := program
		if h == store.HarnessCodex {
			again = []string{"codex", "resume"}
		}
		for _, mode := range modes {
			o := started(h, mode, "", "http://127.0.0.1:1")
			first, err := harness.LaunchArgv(h, o)
			if err != nil {
				t.Fatal(err)
			}
			o.ConversationID, o.Folder = conversationID, r.work
			later, err := harness.ResumeArgv(h, o)
			if err != nil {
				t.Fatal(err)
			}
			uses[h] = append(uses[h], use{program, first}, use{again, later})
		}
		popup, _ := harness.RulesOf(h).Popup(r.home)
		uses[h] = append(uses[h], use{program, popup})
	}
	uses[store.HarnessClaude] = append(uses[store.HarnessClaude],
		use{[]string{"claude"}, harness.Commands(store.HarnessClaude).Argv},
		use{[]string{"claude"}, harness.ModelsOf(store.HarnessClaude).Limit("made-up").Argv})

	for _, h := range agents {
		helps, told := map[string]string{}, map[string]bool{}
		for _, u := range uses[h] {
			name := strings.Join(u.help, " ")
			if helps[name] == "" {
				helps[name] = r.run(append(slices.Clone(u.help), "--help")...)
				// For a command that is gone the programs print the help of all.
				if !strings.Contains(helps[name], "Usage: "+name+" ") {
					t.Errorf("%s: there is no such command any more", name)
				}
			}
			for _, o := range notInHelp(helps[name], optionsOf(u.argv)) {
				if line := name + ": " + o.String(); !told[line] {
					told[line] = true
					if slices.Contains(undocumented[h], o) {
						t.Logf("not in the help, as expected: %s", line)
					} else {
						t.Errorf("not in the help: %s", line)
					}
				}
			}
		}
	}
}

// deprecated are the settings that SessionBay gives Codex with -c and of which Codex 0.180.0 says that
// this way to give them will go. It still takes them.
var deprecated = []string{"agents.enabled", "model", "model_reasoning_effort"}

// TestCodexSettings reads what Codex says about the settings of a command line. It does so before it
// finds that it has no terminal here, and ends.
func TestCodexSettings(t *testing.T) {
	r := newRig(t)
	o := started(store.HarnessCodex, store.PermissionAsk, "", "")
	o.Model = "made-up"
	argv, err := harness.LaunchArgv(store.HarnessCodex, o)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), helpWait)
	defer cancel()
	program, err := r.program(argv[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, program, argv[1:]...)
	cmd.Env, cmd.Dir, cmd.WaitDelay = r.env, r.work, time.Second
	out, _ := cmd.CombinedOutput() // it fails without a terminal
	if !strings.Contains(string(out), "not a terminal") {
		t.Errorf("Codex did not come as far as its terminal:\n%s", out)
	}
	for line := range strings.Lines(string(out)) {
		if !strings.Contains(line, "deprecated") {
			continue
		}
		t.Logf("Codex says: %s", strings.TrimSpace(line))
		for _, o := range optionsOf(argv) {
			if key, _, _ := strings.Cut(o.value, "="); o.name == "-c" && hasWord(line, key) && !slices.Contains(deprecated, key) {
				t.Errorf("Codex begins to give up the setting %q", key)
			}
		}
	}
}

// TestEachPermissionMode starts an agent in each mode with all options, and sees in what it wrote
// that it runs in that mode: an option that is taken and does nothing could allow it more.
func TestEachPermissionMode(t *testing.T) {
	shown := map[store.Harness]map[store.PermissionMode]string{
		store.HarnessClaude: {
			store.PermissionAsk: "manual mode", store.PermissionAcceptEdits: "accept edits", store.PermissionPlan: "plan mode",
			store.PermissionAuto: "auto mode", store.PermissionYolo: "bypass permissions",
		},
		store.HarnessCodex: {
			store.PermissionAsk: "read only, asks first", store.PermissionAcceptEdits: "workspace access, asks first",
			store.PermissionAuto: "workspace access, approvals reviewed automatically", store.PermissionYolo: "full access, never asks",
		},
	}
	for _, h := range agents {
		for _, mode := range modes {
			if harness.ModeFor(h, mode) != mode {
				continue // it is started as in another one
			}
			t.Run(string(h)+"/"+string(mode), func(t *testing.T) {
				r, noted := newRig(t), collectNotes(t)
				m := startModel(t, func([]string) []step { return nil })
				r.connect(m)
				argv, err := harness.LaunchArgv(h, started(h, mode, "Say something", m.URL+reportPath))
				if err != nil {
					t.Fatal(err)
				}
				r.converse(h, argv, noted, expected{prompts: []string{"Say something"}, words: []string{madeUpAnswer}, mode: shown[h][mode], turns: 1})
				m.check(t)
			})
		}
	}
}

func (m *model) check(t *testing.T) (reports [][]byte) {
	t.Helper()
	reports, problems := m.seen()
	for _, problem := range problems {
		t.Error(problem)
	}
	return reports
}

// claudeSteps run a command and make a file. Neither asks anybody in the mode that accepts edits.
func claudeSteps(file string) func([]string) []step {
	return func([]string) []step {
		return []step{
			{"toolu_madeup1", "Bash", object{"command": madeUpCommand, "description": "Print something"}},
			{"toolu_madeup2", "Write", object{"file_path": file, "content": "one\ntwo\n"}},
		}
	}
}

// codexSteps do the same. Which tools Codex offers depends on its model.
func codexSteps(tools []string) []step {
	patch := "*** Begin Patch\n*** Add File: " + madeUpFile + "\n+one\n+two\n*** End Patch\n"
	if slices.Contains(tools, "exec") { // it writes a script that calls the tools
		quoted, _ := json.Marshal(patch) // a text
		return []step{
			{"call_madeup1", "exec", `text(await tools.exec_command({cmd: "` + madeUpCommand + `"}))`},
			{"call_madeup2", "exec", "text(await tools.apply_patch(" + string(quoted) + "))"},
		}
	}
	return []step{{"call_madeup1", "exec_command", object{"cmd": madeUpCommand}}, {"call_madeup2", "apply_patch", patch}}
}

// TestChatReadsAConversation has each agent run a command, change a file and answer, and then go on
// with the same conversation.
func TestChatReadsAConversation(t *testing.T) {
	for _, h := range agents {
		t.Run(string(h), func(t *testing.T) {
			r, noted := newRig(t), collectNotes(t)
			// Codex needs no sandbox for a made-up command, and not every machine lets it have one.
			steps, mode, shown := codexSteps, store.PermissionYolo, "full access, never asks"
			if h == store.HarnessClaude {
				steps, mode, shown = claudeSteps(filepath.Join(r.work, madeUpFile)), store.PermissionAcceptEdits, "accept edits"
			}
			m := startModel(t, steps)
			r.connect(m)
			want := expected{prompts: []string{"Do the made-up work"}, words: []string{madeUpWords, madeUpAnswer},
				ran: madeUpCommand, printed: madeUpOutput, edited: madeUpFile, mode: shown, turns: 1}
			o := started(h, mode, want.prompts[0], m.URL+reportPath)
			argv, err := harness.LaunchArgv(h, o)
			if err != nil {
				t.Fatal(err)
			}
			path := r.converse(h, argv, noted, want)

			if h == store.HarnessCodex {
				if o.ConversationID, _ = harness.CodexRolloutName(path); o.ConversationID == "" {
					t.Fatalf("the name of the file does not tell the conversation: %s", filepath.Base(path))
				}
			}
			o.Prompt, o.Folder = "Go on", r.work
			if argv, err = harness.ResumeArgv(h, o); err != nil {
				t.Fatal(err)
			}
			want.prompts, want.turns = append(want.prompts, o.Prompt), 2
			r.converse(h, argv, noted, want)

			reports := m.check(t)
			if h == store.HarnessClaude && !slices.ContainsFunc(reports, func(report []byte) bool {
				batch, err := chat.ReadBatch(harness.TranscriptFormatClaude, report)
				return err == nil && batch.Conversation == conversationID && strings.Contains(batch.Text, madeUpAnswer)
			}) {
				t.Errorf("Claude did not report its text while it wrote: %d reports", len(reports))
			}
		})
	}
}
