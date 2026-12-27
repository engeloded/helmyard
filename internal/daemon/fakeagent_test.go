package daemon

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/procfs"
)

// cliEnv names the built program, which a fake agent runs as a real one would.
const cliEnv = "HELMYARD_TEST_CLI"

// startQuestion is a file in the home with what a fake agent asks when it starts.
const startQuestion = "start-question"

type agentStart struct {
	PID                             int
	Args                            []string
	Conversation, Key, DataDir, Bin string
}

type agent struct {
	harness, conversation, transcript string
	rollout                           *os.File // Codex keeps its transcript open
}

// fakeAgent claims its conversation the way the real program does, logs its start and then
// does what is typed into its terminal.
func fakeAgent(harness string, args []string) error {
	after := func(option string) string {
		if i := slices.Index(args, option); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	a := &agent{harness: harness, conversation: after("--resume") + after("--session-id")}
	if harness == "codex" {
		if a.conversation = after("resume"); a.conversation == "" {
			a.conversation = uuid.NewString()
		}
	}
	input := bufio.NewScanner(os.Stdin)
	// What it asks before it says anything of itself, until it is answered.
	if question, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), startQuestion)); err == nil {
		fmt.Print("\x1b[2J\x1b[H" + strings.ReplaceAll(string(question), "\n", "\r\n"))
		if err := appendTo(filepath.Join(os.Getenv("HOME"), "start-answers"), "asked"); err != nil {
			return err
		}
		input.Scan()
		if err := appendTo(filepath.Join(os.Getenv("HOME"), "start-answers"), input.Text()); err != nil {
			return err
		}
		fmt.Print("\x1b[2J\x1b[H────\r\n❯ \r\n────\x1b[2;3H")
	}
	if err := a.open(); err != nil {
		return err
	}
	line, err := json.Marshal(agentStart{
		PID: os.Getpid(), Args: args, Conversation: a.conversation,
		Key: os.Getenv("ANTHROPIC_API_KEY"), DataDir: os.Getenv("HELMYARD_DATA_DIR"), Bin: os.Getenv("HELMYARD_BIN"),
	})
	if err != nil {
		return err
	}
	if err := appendTo(os.Getenv(logEnv), string(line)); err != nil {
		return err
	}
	for input.Scan() {
		words := strings.Fields(input.Text())
		if len(words) == 0 {
			continue
		}
		var err error
		switch words[0] {
		case "ask":
			err = a.ask()
		case "answer":
			err = a.answer()
		case "exit":
			return nil
		case "cli":
			out, failed := exec.Command(os.Getenv(cliEnv), words[1:]...).CombinedOutput()
			err = appendTo(filepath.Join(os.Getenv("HOME"), "cli.out"), fmt.Sprintf("%s: %v %s", input.Text(), failed, out))
		}
		if err != nil {
			return err
		}
	}
	// Not "select {}": where nothing else runs, Go takes that for a deadlock and ends the program.
	for {
		time.Sleep(time.Hour)
	}
}

func appendTo(path, line string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	return errors.Join(err, f.Close())
}

func (a *agent) open() error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if a.harness == "codex" {
		// In the folder of a day, as Codex does: Helmyard looks through the days beside it, which
		// in a flat folder would be the whole shared temporary folder.
		a.transcript = filepath.Join(os.Getenv("HOME"), ".codex", "sessions", "2026", "01", "02", "rollout-x-"+a.conversation+".jsonl")
		if _, err := os.Stat(a.transcript); err != nil {
			meta := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"originator":"codex-tui","source":"cli","thread_source":"user"}}`,
				a.conversation, cwd)
			if err := appendTo(a.transcript, meta); err != nil {
				return err
			}
		}
		a.rollout, err = os.OpenFile(a.transcript, os.O_APPEND|os.O_WRONLY, 0)
		return err
	}
	dir := filepath.Join(os.Getenv("HOME"), ".claude")
	a.transcript = filepath.Join(dir, "projects", "p", a.conversation+".jsonl")
	if err := appendTo(a.transcript, "{}"); err != nil {
		return err
	}
	stat, err := procfs.ReadStat(os.Getpid())
	if err != nil {
		return err
	}
	return appendTo(filepath.Join(dir, "sessions", fmt.Sprintf("%d.json", os.Getpid())),
		fmt.Sprintf(`{"sessionId":%q,"procStart":%q}`, a.conversation, harness.ClaudeStart(stat.Process)))
}

func (a *agent) say(kind, block string) error {
	return appendTo(a.transcript, fmt.Sprintf(`{"type":%q,"timestamp":%q,"message":{"content":[%s]}}`,
		kind, time.Now().UTC().Format(time.RFC3339Nano), block))
}

// hook runs what the installed hooks file has for the event, as the agents do.
func (a *agent) hook(event string, more map[string]any) error {
	name := ".claude/settings.json"
	if a.harness == "codex" {
		name = ".codex/hooks.json"
	}
	raw, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), name))
	if err != nil {
		return err
	}
	var file struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	payload := map[string]any{"session_id": a.conversation, "cwd": cwd, "transcript_path": a.transcript, "hook_event_name": event}
	for k, v := range more {
		payload[k] = v
	}
	input, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	cmd := exec.Command("sh", "-c", file.Hooks[event][0].Hooks[0].Command)
	cmd.Stdin = strings.NewReader(string(input))
	return cmd.Run()
}

func (a *agent) ask() error {
	if a.harness == "codex" {
		return a.hook("PermissionRequest", map[string]any{"tool_name": "shell", "tool_input": map[string]any{"description": "Merge now?"}})
	}
	if err := a.say("assistant", `{"type":"tool_use","id":"toolu_1","name":"AskUserQuestion"}`); err != nil {
		return err
	}
	return a.hook("PreToolUse", map[string]any{"tool_name": "AskUserQuestion", "tool_use_id": "toolu_1",
		"tool_input": map[string]any{"questions": []any{map[string]any{"question": "Merge now?"}}}})
}

func (a *agent) answer() error {
	if a.harness == "codex" {
		_, err := a.rollout.WriteString(`{"type":"response_item","payload":{}}` + "\n")
		return err
	}
	return a.say("user", `{"type":"tool_result","tool_use_id":"toolu_1"}`)
}
