//go:build realagents

// TestRealHooks runs the real claude and codex programs with the installer's hook commands,
// and so costs model turns: two for Claude and one for Codex. It never runs by default. Run
// it with a clean environment, so that no agent reports to anything that variables of the
// calling shell point at:
//
//	go test -c -tags realagents -o /tmp/hy-hooks.test ./internal/daemon
//	cd internal/daemon && env -i HOME="$HOME" PATH="$PATH" TERM=xterm-256color /tmp/hy-hooks.test -test.v -test.run TestRealHooks
//
// The hooks are given for the run only (Claude: --settings; Codex: -c), so no settings file
// of the user is changed. The agents keep their conversations in the user's home, as they
// always do. HELMYARD_REAL_CODEX_MODEL sets the Codex model.
package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/client"
	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/hooks"
	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/supervisor"
)

const realWait = 2 * time.Minute

// realHooks is a daemon with one real agent whose hooks are the installed ones, beside a
// recorder of what each hook was given.
type realHooks struct {
	*rig
	d        *Daemon
	row      store.Session
	payloads string // one line for each hook call
}

func realSetup(t *testing.T, kind store.Harness, prompt string) *realHooks {
	t.Helper()
	allowed := []string{"HOME", "PATH", "TERM", "LANG", "USER", "SHELL", "HELMYARD_REAL_CODEX_MODEL", rigEnv}
	for _, kv := range os.Environ() {
		if key, _, _ := strings.Cut(kv, "="); !slices.Contains(allowed, key) {
			t.Fatalf("%s is set: run this with a clean environment, as the file's comment says", key)
		}
	}
	dir, err := os.MkdirTemp("", "hyhook") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := &realHooks{rig: &rig{t: t, dir: dir}, payloads: filepath.Join(dir, "payloads")}
	t.Cleanup(r.clean)
	t.Setenv(rigEnv, dir)
	work := filepath.Join(dir, "work")
	r.check(os.Mkdir(work, 0o700))
	program := buildProgram(t, r.rig, os.Environ())

	// The installer writes the commands into a file of the test, from which they are taken.
	file := hooks.File{Harness: kind, Path: filepath.Join(dir, "settings.json")}
	_, err = hooks.Install(file, program, false)
	r.check(err)
	raw, err := os.ReadFile(file.Path)
	r.check(err)
	var settings struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	r.check(json.Unmarshal(raw, &settings))
	// Only the names of the app's variables are recorded, never a value of the environment.
	record := fmt.Sprintf("{ cat; echo; env | grep -o '^HELMYARD_[A-Z_]*' | tr '\\n' ' '; echo; } >> '%s'", r.payloads)
	for event := range settings.Hooks {
		settings.Hooks[event] = append(settings.Hooks[event], map[string]any{
			"matcher": settings.Hooks[event][0]["matcher"], "hooks": []any{map[string]any{"type": "command", "command": record}},
		})
	}

	model := "haiku"
	command := []string{"claude", "--setting-sources", "project,local", "--strict-mcp-config", "--settings", file.Path}
	if kind == store.HarnessCodex {
		model = cmp.Or(os.Getenv("HELMYARD_REAL_CODEX_MODEL"), "gpt-6.2-sol")
		command = []string{"codex", "--dangerously-bypass-hook-trust", "--disable", "memories",
			"-c", "check_for_update_on_startup=false", "-c", `model_reasoning_effort="low"`,
			"-c", fmt.Sprintf(`projects={%q={trust_level="trusted"}}`, work)}
		for event, entries := range settings.Hooks {
			var all []string
			for _, entry := range entries {
				handler := entry["hooks"].([]any)[0].(map[string]any)
				all = append(all, fmt.Sprintf(`{matcher=".*",hooks=[{type="command",command=%s,timeout=5}]}`,
					strconv.Quote(handler["command"].(string))))
			}
			command = append(command, "-c", "hooks."+event+"=["+strings.Join(all, ",")+"]")
		}
	} else {
		raw, err = json.Marshal(settings)
		r.check(err)
		r.check(os.WriteFile(file.Path, raw, 0o600))
	}
	listed, err := json.Marshal(command) // a JSON list is a YAML one
	r.check(err)
	yaml := fmt.Sprintf("agents:\n  real:\n    harness: %s\n    command: %s\n", kind, listed)
	r.check(os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o600))
	cfg, err := config.Load(filepath.Join(dir, "config.yaml"), dir)
	r.check(err)
	r.opts = Options{
		Config: cfg, DataDir: filepath.Join(dir, "data"), Addr: "127.0.0.1:0", TmuxDir: filepath.Join(dir, "run"),
		Executable: program, NoSystemd: true, SessionPath: os.Getenv("PATH"),
		HostStopping: func(context.Context) (bool, error) { return false, nil },
	}
	r.d, _ = r.serve()
	spec, err := cfg.Resolve(context.Background(), "real")
	r.check(err)
	r.row, err = r.d.Supervisor().Launch(context.Background(), supervisor.LaunchRequest{
		Agent: spec, Cwd: work, Model: model, Prompt: prompt, PermissionMode: store.PermissionAsk,
	})
	r.check(err)
	return r
}

func (r *realHooks) tmux(args ...string) string {
	out, _ := exec.Command("tmux", append([]string{"-u", "-S", filepath.Join(r.dir, "run", "tmux.sock")}, args...)...).Output()
	return strings.TrimSpace(string(out))
}

func (r *realHooks) keys(keys ...string) {
	r.tmux(append([]string{"send-keys", "-t", "=" + r.row.TmuxSession + ":"}, keys...)...)
}

// await polls, answers a question about trust in the folder, and shows the screen and what
// the hooks said when it gives up.
func (r *realHooks) await(what string, ok func() bool) {
	r.t.Helper()
	answered := false
	for deadline := time.Now().Add(realWait); !ok(); time.Sleep(500 * time.Millisecond) {
		shown := r.tmux("capture-pane", "-p", "-J", "-S", "-100", "-t", "="+r.row.TmuxSession+":")
		if !answered && (strings.Contains(shown, "trust this folder") || strings.Contains(shown, "Do you trust")) {
			r.t.Log("answering the folder trust question")
			r.keys("Enter")
			answered = true
		}
		if time.Now().After(deadline) || strings.Contains(shown, "[helmyard] The agent ended") {
			r.t.Fatalf("gave up: %s\nwaits: %+v\nhooks: %s\nscreen:\n%s", what, r.d.Waits(), r.seen(), shown)
		}
	}
}

// asks reports that the session is listed as needing the user for this.
func (r *realHooks) asks(kind marker.Kind) bool {
	for _, w := range r.d.Waits() {
		if w.LedgerID == r.row.ID && w.Asks == kind && !w.Outside {
			return true
		}
	}
	return false
}

// seen is the events that reached the hooks, with the fields of each payload and the names
// of the app's variables there.
func (r *realHooks) seen() string {
	raw, _ := os.ReadFile(r.payloads)
	var out []string
	var event string
	for line := range strings.Lines(string(raw)) {
		var payload map[string]any
		switch line = strings.TrimSpace(line); {
		case json.Unmarshal([]byte(line), &payload) == nil:
			fields := make([]string, 0, len(payload))
			for name := range payload {
				fields = append(fields, name)
			}
			slices.Sort(fields)
			event = fmt.Sprintf("%v %v %v %v", payload["hook_event_name"], payload["tool_name"], payload["notification_type"], fields)
		case line != "":
			out = append(out, event+" env: "+line)
		}
	}
	return "\n" + strings.Join(out, "\n")
}

// reached checks that the event's payload came, with the app's variables beside it.
func (r *realHooks) reached(event string) {
	r.t.Helper()
	for line := range strings.Lines(r.seen()) {
		if strings.HasPrefix(line, event) && strings.Contains(line, "HELMYARD_SESSION_ID") &&
			strings.Contains(line, "HELMYARD_DATA_DIR") {
			return
		}
	}
	r.t.Fatalf("no %q hook with the app's variables: %s", event, r.seen())
}

// listedByTheAPI checks that the dashboard's snapshot holds the wait.
func (r *realHooks) listedByTheAPI(kind marker.Kind) {
	r.t.Helper()
	caller, err := client.Open(r.opts.DataDir)
	r.check(err)
	r.await("the API to list the wait", func() bool {
		raw, err := caller.Do(context.Background(), "GET", "/api/sessions/derived", nil)
		r.check(err)
		return strings.Contains(string(raw), `"asks":"`+string(kind)+`"`) && strings.Contains(string(raw), r.row.ID)
	})
}

func TestRealHooks(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		r := realSetup(t, store.HarnessClaude,
			"Use the AskUserQuestion tool once to ask me whether I prefer tea or coffee. After my answer reply with only: ok")
		r.await("the question", func() bool { return r.asks(marker.Question) })
		r.listedByTheAPI(marker.Question)
		r.reached("PreToolUse AskUserQuestion")
		time.Sleep(8 * time.Second) // Claude notifies about a dialog after some seconds
		if !r.asks(marker.Question) {
			t.Fatalf("a later notice hid the question: %+v %s", r.d.Waits(), r.seen())
		}
		r.keys("Enter")
		r.await("the question to clear and the turn to end", func() bool { return !r.asks(marker.Question) && r.asks(marker.Message) })
		r.reached("Stop")

		r.keys("-l", "Run this exact command with the Bash tool: touch made-by-test . Then reply with only: ok")
		time.Sleep(time.Second)
		r.keys("Enter")
		r.await("the permission dialog", func() bool { return r.asks(marker.Dialog) })
		r.listedByTheAPI(marker.Dialog)
		r.reached("Notification <nil> permission_prompt")
		r.keys("Enter")
		r.await("the dialog to clear", func() bool { return !r.asks(marker.Dialog) })
		r.await("the end of the turn", func() bool { return r.asks(marker.Message) })
		t.Log(r.seen())
	})
	t.Run("codex", func(t *testing.T) {
		r := realSetup(t, store.HarnessCodex, "Run the shell command `touch made-by-test` here. The sandbox is read-only, so "+
			"ask for approval to run it outside the sandbox. Then reply with only: ok")
		r.await("the permission dialog", func() bool { return r.asks(marker.Dialog) })
		r.listedByTheAPI(marker.Dialog)
		r.reached("PermissionRequest")
		r.keys("y")
		r.await("the dialog to clear and the turn to end", func() bool { return !r.asks(marker.Dialog) && r.asks(marker.Message) })
		r.reached("Stop")
		t.Log(r.seen())
	})
}
