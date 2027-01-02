package supervisor

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// The test program plays every other program too: the daemon's launch-exec, the agents and
// a wrapper around them. It is told apart by its name or its first argument.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == envelope.ExecCommand {
		fmt.Fprintln(os.Stderr, envelope.Exec(os.Args[2:]))
		os.Exit(75)
	}
	if len(os.Args) > 1 && os.Args[1] == loginshell.ReportCommand {
		if loginshell.Report(os.Stdout) != nil {
			os.Exit(75)
		}
		os.Exit(0)
	}
	// A real Claude of a test calls the test program as its hook for names.
	if len(os.Args) > 1 && os.Args[1] == harness.NameHookCommand {
		agentname.Hook(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	switch filepath.Base(os.Args[0]) {
	case "claude":
		if slices.Equal(os.Args[1:], []string{"--version"}) {
			// A version probe has no agent work to finish during the race runtime's exit delay.
			must(syscall.Exec("/bin/sh", []string{"sh", "-c", `printf '%s\n' "$1"`, "sh", "2.1.358 (Claude Code)"}, os.Environ()))
		}
		if len(os.Args) > 3 && os.Args[3] == "plugin" {
			if os.Getenv(noPluginsEnv) != "" {
				must(errors.New("plugins are disabled by your organization"))
			}
			must(syscall.Exec("/bin/sh", []string{"sh", "-c", ":"}, os.Environ()))
		}
		fakeAgent(fakeClaude)
	case "codex":
		if len(os.Args) > 1 && os.Args[1] == "app-server" {
			fakeAppServer()
		}
		fakeAgent(fakeCodex)
	case "router":
		fakeRouter()
	}
	os.Exit(m.Run())
}

const (
	logEnv      = "FAKE_LOG"      // the file that gets a line for each start of an agent
	stubbornEnv = "FAKE_STUBBORN" // the agent ignores requests to end
	childEnv    = "FAKE_CHILDREN" // the agent starts commands that leave its process tree
	deafEnv     = "FAKE_DEAF"     // the agent takes a message and begins no turn
	secretEnv   = "FAKE_SECRET"
	untilEnv    = "FAKE_UNTIL" // Codex begins its conversation once this file is there
	// noPluginsEnv has a policy forbid the option for plugins.
	noPluginsEnv = "FAKE_NO_PLUGINS"
)

// agentStart is what an agent logs when it starts.
type agentStart struct {
	PID          int
	Args         []string
	Cwd          string
	Session, Run string
	Secret       string
	Path         string
	Conversation string
	ConfigDir    string
	// ReportURL and ReportSecret are for the plugin.
	ReportURL, ReportSecret string
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(70)
	}
}

func fakeAgent(converse func(args []string) string) {
	if os.Getenv(stubbornEnv) != "" {
		signal.Ignore(syscall.SIGTERM, syscall.SIGHUP)
	}
	cwd, err := syscall.Getwd() // os.Getwd would believe $PWD, which can hold a link
	must(err)
	start := agentStart{
		PID: os.Getpid(), Args: os.Args[1:], Cwd: cwd, Session: os.Getenv("SESSIONBAY_SESSION_ID"), Run: os.Getenv("SESSIONBAY_RUN_ID"),
		Secret: os.Getenv(secretEnv), Path: os.Getenv("PATH"), Conversation: converse(os.Args[1:]),
		ConfigDir: os.Getenv("CLAUDE_CONFIG_DIR") + os.Getenv("CODEX_HOME"),
		ReportURL: os.Getenv(claudemod.URLEnv), ReportSecret: os.Getenv(claudemod.SecretEnv),
	}
	if os.Getenv(childEnv) != "" {
		must(detached("sleep", "3001"))
		must(detached("env", "-i", "/bin/sleep", "3002")) // without any mark
	}
	line, err := json.Marshal(start)
	must(err)
	f, err := os.OpenFile(os.Getenv(logEnv), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	must(err)
	_, err = f.Write(append(line, '\n'))
	must(err)
	must(f.Close())
	fakeUI(start.Conversation)
	// Not "select {}": where nothing else runs, Go takes that for a deadlock and ends the program.
	for {
		time.Sleep(time.Hour)
	}
}

func detached(args ...string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func after(args []string, option string) string {
	if i := slices.Index(args, option); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func fakeDir(h store.Harness) string {
	return cmp.Or(os.Getenv(harness.ConfigDirEnv(h)), harness.DefaultConfigDir(h, os.Getenv("HOME")))
}

// fakeClaude refuses what the real one refuses: to resume a conversation without a
// transcript, and to begin one that has a transcript. A prompt begins the transcript.
func fakeClaude(args []string) string {
	id, resumes := after(args, "--resume"), true
	if id == "" {
		id, resumes = after(args, "--session-id"), false
	}
	path := claudeTranscript(id)
	if _, err := os.Stat(path); (err == nil) != resumes {
		must(fmt.Errorf("resume %v, but the transcript: %v", resumes, err))
	}
	if slices.Contains(args, "--") {
		must(os.MkdirAll(filepath.Dir(path), 0o700))
		sayTo(path, turnEnded)
	}
	stat, err := procfs.ReadStat(os.Getpid())
	must(err)
	dir := filepath.Join(fakeDir(store.HarnessClaude), "sessions")
	must(os.MkdirAll(dir, 0o700))
	// Claude keeps the name of a conversation that it resumes, unless it is given another.
	name := ""
	if raw, err := os.ReadFile(path); err == nil {
		for _, m := range fakeTitle.FindAllStringSubmatch(string(raw), -1) {
			name = m[1]
		}
	}
	for _, arg := range args {
		if given, ok := strings.CutPrefix(arg, "--name="); ok {
			name = given
			if _, err := os.Stat(path); err == nil {
				sayTitle(path, name)
			}
		}
	}
	process := map[string]string{"sessionId": id, "procStart": harness.ClaudeStart(stat.Process)}
	if name != "" {
		process["name"], process["nameSource"] = name, "user"
	}
	raw, err := json.Marshal(process)
	must(err)
	must(os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.json", os.Getpid())), raw, 0o600))
	return id
}

var fakeTitle = regexp.MustCompile(`"customTitle":"([^"]*)"`)

// sayTitle writes a title as Claude does. It is no message. The folder, which every real transcript
// has in its messages, stands in it here.
func sayTitle(path, name string) {
	cwd, err := os.Getwd()
	must(err)
	titleIn(path, cwd, name)
}

func titleIn(path, cwd, name string) {
	must(os.MkdirAll(filepath.Dir(path), 0o700))
	title, err := json.Marshal(map[string]string{"type": "custom-title", "customTitle": name, "cwd": cwd})
	must(err)
	sayTo(path, string(title))
}

// failNames is a file in the folder of the fake Codex with which it refuses every new name.
const failNames = "fail-names"

// fakeAppServer answers a request to rename a conversation as Codex does.
func fakeAppServer() {
	dir := fakeDir(store.HarnessCodex)
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		var request struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				ThreadID string `json:"threadId"`
				Name     string `json:"name"`
			} `json:"params"`
		}
		must(json.Unmarshal(in.Bytes(), &request))
		if request.Method != "thread/name/set" {
			continue
		}
		sayTo(filepath.Join(dir, "asked"), string(in.Bytes()))
		if _, err := os.Stat(filepath.Join(dir, failNames)); err == nil {
			fmt.Printf(`{"id":%d,"error":{"code":-32600,"message":"no"}}`+"\n", request.ID)
			continue
		}
		indexCodex(dir, request.Params.ThreadID, request.Params.Name)
		fmt.Printf(`{"id":%d,"result":{}}`+"\n", request.ID)
	}
	os.Exit(0)
}

func indexCodex(dir, id, name string) {
	line, err := json.Marshal(map[string]string{"id": id, "thread_name": name, "updated_at": time.Now().UTC().Format(time.RFC3339Nano)})
	must(err)
	sayTo(filepath.Join(dir, "session_index.jsonl"), string(line))
}

const turnEnded = `{"type":"assistant","timestamp":"2026-01-02T03:04:05Z","message":{"stop_reason":"end_turn"}}`

func claudeTranscript(id string) string {
	cwd, err := syscall.Getwd()
	must(err)
	name := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(cwd, "-")
	return filepath.Join(fakeDir(store.HarnessClaude), "projects", name, id+".jsonl")
}

func sayTo(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	must(err)
	_, err = f.WriteString(line + "\n")
	must(err)
	must(f.Close())
}

// codexHeld keeps the transcript open for as long as the fake runs.
var codexHeld *os.File

func fakeCodex(args []string) string {
	dir := filepath.Join(fakeDir(store.HarnessCodex), "sessions", "2026", "01", "02")
	must(os.MkdirAll(dir, 0o700))
	for begins := os.Getenv(untilEnv); begins != ""; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(begins); err == nil {
			break
		}
	}
	id := after(args, "resume")
	fresh := id == ""
	if fresh {
		id = uuid.NewString()
	}
	f, err := os.OpenFile(filepath.Join(dir, "rollout-1-"+id+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	must(err)
	codexHeld = f
	if fresh {
		cwd, err := syscall.Getwd()
		must(err)
		_, err = fmt.Fprintf(f, `{"type":"session_meta","payload":{"id":%q,"cwd":%q,"originator":"codex-tui","source":"cli","thread_source":"user"}}`+"\n", id, cwd)
		must(err)
	}
	return id
}

// fakeRouter runs the rest of its command line as a child, as a wrapper does that stays.
func fakeRouter() {
	cmd := exec.Command(os.Args[2], os.Args[3:]...)
	if cmd.Err == nil && slices.Equal(cmd.Args[1:], []string{"--version"}) {
		must(syscall.Exec(cmd.Path, cmd.Args, os.Environ()))
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// fakeUI draws Claude's input box and answers what is sent, on a terminal. /new moves a
// Codex to a new conversation, /exit ends the agent, and Escape stops Claude's turn.
func fakeUI(conversation string) {
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = os.Stdin
	if stty.Run() != nil {
		return
	}
	say := func(line string) {
		if codexHeld == nil {
			path := claudeTranscript(conversation)
			must(os.MkdirAll(filepath.Dir(path), 0o700))
			sayTo(path, line)
		}
	}
	draw := func(text string) {
		fmt.Printf("\x1b[2J\x1b[Han answer\r\n────────\r\n❯ %s\r\n────────\r\n  mode\x1b[3;%dH", text, 3+len(text))
	}
	draw("")
	text := ""
	for in := bufio.NewReader(os.Stdin); ; {
		c, err := in.ReadByte()
		if err != nil {
			return
		}
		if c == '\x1b' {
			say(strings.TrimSpace(claudeInterrupted))
			continue
		}
		if c == '\r' && text == "/exit" {
			os.Exit(0)
		}
		if c != '\r' {
			text += string(c)
			draw(text)
			continue
		}
		if text == "/new" && codexHeld != nil {
			must(codexHeld.Close())
			fakeCodex(nil)
		} else if os.Getenv(deafEnv) == "" {
			content, err := json.Marshal(text)
			must(err)
			say(`{"type":"user","message":{"role":"user","content":` + string(content) + `}}`)
			say(turnEnded)
		}
		text = ""
		draw(text)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}
