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
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
)

// cliEnv names the built program, which a fake agent runs as a real one would.
const cliEnv = "SESSIONBAY_TEST_CLI"

// startQuestion is a file in the home with what a fake agent asks when it starts.
const startQuestion = "start-question"

type agentStart struct {
	PID                             int
	Args                            []string
	Conversation, Key, DataDir, Bin string
}

type agent struct {
	args []string
	// name is what Claude calls the conversation, and named who said so.
	name, named                       string
	harness, conversation, transcript string
	rollout                           *os.File // Codex keeps its transcript open
	queued                            bool     // a message waits for the next turn
}

// fakeAgent claims its conversation the way the real program does, logs its start and then
// does what is typed into its terminal.
func fakeAgent(harness string, args []string) error {
	if harness == "claude" && slices.Equal(args, []string{"--version"}) {
		// A version response need not wait for the racing fixture's exit delay.
		return syscall.Exec("/bin/sh", []string{"sh", "-c", `printf '%s\n' "$1"`, "sh", "2.1.358 (Claude Code)"}, os.Environ())
	}
	if harness == "claude" && len(args) > 2 && args[2] == "plugin" {
		return syscall.Exec("/bin/sh", []string{"sh", "-c", ":"}, os.Environ()) // it takes the app's plugin
	}
	if harness == "codex" && slices.Equal(args, []string{"app-server"}) {
		return fakeAppServer()
	}
	after := func(option string) string {
		if i := slices.Index(args, option); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	a := &agent{harness: harness, conversation: after("--resume") + after("--session-id"), args: args}
	for _, arg := range args {
		if name, ok := strings.CutPrefix(arg, "--name="); ok {
			a.name, a.named = name, "user"
		}
	}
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
		Key: os.Getenv("ANTHROPIC_API_KEY"), DataDir: os.Getenv("SESSIONBAY_DATA_DIR"), Bin: os.Getenv("SESSIONBAY_BIN"),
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
		case "finish": // its turn, with a message still queued if it says so
			err = a.finish(len(words) > 1 && words[1] == "queued")
		case "exit":
			return nil
		case "rename": // the user's /rename
			a.name, a.named = strings.Join(words[1:], " "), "user"
			err = a.writeProcess()
		case "message": // one of the user, before which the hooks of the launch run
			err = a.message()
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
		// In the folder of a day, as Codex does: SessionBay looks through the days beside it, which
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
	return a.writeProcess()
}

// writeProcess writes what Claude says of its process, in one step.
func (a *agent) writeProcess() error {
	stat, err := procfs.ReadStat(os.Getpid())
	if err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]string{"sessionId": a.conversation, "procStart": harness.ClaudeStart(stat.Process),
		"name": a.name, "nameSource": a.named})
	if err != nil {
		return err
	}
	file := filepath.Join(os.Getenv("HOME"), ".claude", "sessions", fmt.Sprintf("%d.json", os.Getpid()))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

// message runs the hook of --settings for a message and takes the title that it answers.
func (a *agent) message() error {
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	at := slices.Index(a.args, "--settings")
	if at < 0 {
		return errors.New("no settings")
	}
	if err := json.Unmarshal([]byte(a.args[at+1]), &settings); err != nil {
		return err
	}
	input, err := json.Marshal(map[string]string{"session_id": a.conversation, "session_title": a.name, "prompt": "hi"})
	if err != nil {
		return err
	}
	cmd := exec.Command("sh", "-c", settings.Hooks["UserPromptSubmit"][0].Hooks[0].Command)
	cmd.Stdin = strings.NewReader(string(input))
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return err
	}
	var answer struct {
		Hook struct {
			Title string `json:"sessionTitle"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return err
	}
	a.name, a.named = answer.Hook.Title, "hook"
	return a.writeProcess()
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

// finish ends the turn and shows an empty message box. The turn read what was queued before it.
func (a *agent) finish(queued bool) error {
	queue := func(operation string) error {
		return appendTo(a.transcript, fmt.Sprintf(`{"type":"queue-operation","operation":%q,"timestamp":%q,"content":"and then this"}`,
			operation, time.Now().UTC().Format(time.RFC3339Nano)))
	}
	if a.queued {
		if err := queue("remove"); err != nil {
			return err
		}
	}
	if err := appendTo(a.transcript, fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"stop_reason":"end_turn"}}`,
		time.Now().UTC().Format(time.RFC3339Nano))); err != nil {
		return err
	}
	if a.queued = queued; queued {
		if err := queue("enqueue"); err != nil {
			return err
		}
	}
	fmt.Print("\x1b[2J\x1b[H────\r\n❯ \r\n────\x1b[2;3H")
	if a.harness == "codex" {
		return a.hook("Stop", nil)
	}
	return a.hook("Notification", map[string]any{"notification_type": "idle_prompt", "message": "Claude is waiting for your input"})
}

// fakeAppServer answers a request to rename a conversation as Codex does.
func fakeAppServer() error {
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		var request struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				ThreadID string `json:"threadId"`
				Name     string `json:"name"`
			} `json:"params"`
		}
		if err := json.Unmarshal(in.Bytes(), &request); err != nil {
			return err
		}
		if request.Method != "thread/name/set" {
			continue
		}
		line, err := json.Marshal(map[string]string{"id": request.Params.ThreadID, "thread_name": request.Params.Name,
			"updated_at": time.Now().UTC().Format(time.RFC3339Nano)})
		if err != nil {
			return err
		}
		if err := appendTo(filepath.Join(os.Getenv("HOME"), ".codex", "session_index.jsonl"), string(line)); err != nil {
			return err
		}
		fmt.Printf(`{"id":%d,"result":{}}`+"\n", request.ID)
	}
	return nil
}
