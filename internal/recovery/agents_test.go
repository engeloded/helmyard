package recovery

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tmux"
)

const (
	rigEnv  = "SESSIONBAY_TEST_RIG" // marks every process of a rig
	failEnv = "FAKE_FAIL"           // the agent ends at once while this file exists
)

// The test program also plays the daemon's launch-exec, a Claude, a Codex and a wrapper.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == envelope.ExecCommand {
		fmt.Fprintln(os.Stderr, envelope.Exec(os.Args[2:]))
		os.Exit(75)
	}
	switch name := filepath.Base(os.Args[0]); name {
	case "claude", "codex":
		if err := fakeAgent(name, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(70)
		}
	case "router":
		cmd := exec.Command(os.Args[1], os.Args[2:]...)
		if cmd.Err == nil && slices.Equal(cmd.Args[1:], []string{"--version"}) {
			fmt.Fprintln(os.Stderr, syscall.Exec(cmd.Path, cmd.Args, os.Environ()))
			os.Exit(1)
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if cmd.Run() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type agentStart struct {
	PID          int
	Conversation string
	Prompt       string
}

// fakeAgent claims its conversation the way the real program does, logs its start and stays.
func fakeAgent(name string, args []string) error {
	if name == "claude" && slices.Equal(args, []string{"--version"}) {
		version := harness.Tested(store.HarnessClaude) + " (Claude Code)"
		return syscall.Exec("/bin/sh", []string{"sh", "-c", `printf '%s\n' "$1"`, "sh", version}, os.Environ())
	}
	if _, err := os.Stat(os.Getenv(failEnv)); err == nil {
		return errors.New("no network")
	}
	start := agentStart{PID: os.Getpid()}
	after := func(option string) string {
		if i := slices.Index(args, option); i >= 0 {
			return args[i+1]
		}
		return ""
	}
	start.Prompt = after("--")
	home := os.Getenv("HOME")
	if name == "claude" {
		start.Conversation = cmp.Or(after("--resume"), after("--session-id"))
		stat, err := procfs.ReadStat(start.PID)
		if err != nil {
			return err
		}
		file := filepath.Join(home, ".claude", "sessions", fmt.Sprintf("%d.json", start.PID))
		if err := os.WriteFile(file, fmt.Appendf(nil, `{"sessionId":%q,"procStart":%q}`, start.Conversation, harness.ClaudeStart(stat.Process)), 0o600); err != nil {
			return err
		}
	} else {
		id := after("resume")
		start.Conversation = cmp.Or(id, uuid.NewString())
		f, err := os.OpenFile(filepath.Join(home, ".codex", "sessions", "2026", "01", "02", "rollout-1-"+start.Conversation+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if id == "" {
			cwd, err := syscall.Getwd()
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(f, `{"type":"session_meta","payload":{"id":%q,"cwd":%q,"originator":"codex-tui","source":"cli","thread_source":"user"}}`+"\n", start.Conversation, cwd); err != nil {
				return err
			}
		}
	}
	line, err := json.Marshal(start)
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(home, "starts"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := log.Write(append(line, '\n')); err != nil {
		return err
	}
	// Not "select {}": where nothing else runs, Go takes that for a deadlock and ends the program.
	for {
		time.Sleep(time.Hour)
	}
}

// machine is a host of the test's own: a real supervisor on a private tmux, with fake agents.
type machine struct {
	t      *testing.T
	dir    string
	boot   procfs.Boot
	store  *store.Store
	tmux   *tmux.Server
	sup    *supervisor.Supervisor
	recov  *Recovery
	agents map[string]supervisor.AgentSpec
	// stopping is what the host says about its shutdown.
	stopping bool
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	dir, err := os.MkdirTemp("", "hyr") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"HOME": dir, "TMUX_TMPDIR": dir, "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": ""} {
		t.Setenv(key, value)
	}
	m := &machine{t: t, dir: dir, boot: procfs.Boot{ID: "first", StartedAt: time.Now()}}
	t.Cleanup(func() {
		m.powerOff()
		_ = os.RemoveAll(dir)
	})
	for _, sub := range []string{"bin", "work", ".claude/sessions", ".codex/sessions/2026/01/02"} {
		m.check(os.MkdirAll(filepath.Join(dir, sub), 0o700))
	}
	self, err := os.Executable()
	m.check(err)
	for _, name := range []string{"claude", "codex", "router"} {
		m.check(os.Symlink(self, filepath.Join(dir, "bin", name)))
	}
	m.agents = map[string]supervisor.AgentSpec{
		"claude":        {Name: "claude", Harness: store.HarnessClaude},
		"routed-claude": {Name: "routed-claude", Harness: store.HarnessClaude, Command: []string{"router", filepath.Join(dir, "bin", "claude")}},
		"routed-codex":  {Name: "routed-codex", Harness: store.HarnessCodex, Command: []string{"router", filepath.Join(dir, "bin", "codex")}},
	}
	m.daemon()
	m.check(m.recov.Note(ctx))
	return m
}

func (m *machine) check(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
}

// daemon starts the daemon, or starts it again.
func (m *machine) daemon() {
	m.t.Helper()
	if m.store != nil {
		m.check(m.store.Close())
	}
	var err error
	m.tmux, err = tmux.New(tmux.Options{Dir: filepath.Join(m.dir, "run"), NoSystemd: true})
	m.check(err)
	m.store, err = store.Open(filepath.Join(m.dir, "data", "ledger.db"))
	m.check(err)
	m.sup, err = supervisor.New(supervisor.Config{
		Store: m.store, Tmux: m.tmux, DataDir: filepath.Join(m.dir, "data"), Home: m.dir,
		SessionPath:  filepath.Join(m.dir, "bin") + ":/usr/bin:/bin",
		Env:          map[string]string{rigEnv: m.dir, failEnv: filepath.Join(m.dir, "fail")},
		HostStopping: func(context.Context) (bool, error) { return m.stopping, nil },
		Resolve: func(_ context.Context, name string) (supervisor.AgentSpec, error) {
			return m.agents[name], nil
		},
	})
	m.check(err)
	m.recov, err = New(Config{Store: m.store, Supervisor: m.sup, Boot: m.boot})
	m.check(err)
	m.recov.watch = time.Second
	m.recov.wait = func(ctx context.Context, pause time.Duration) bool {
		return pauseFor(ctx, min(pause, m.recov.watch))
	}
}

// powerOff ends all processes at once and closes the ledger.
func (m *machine) powerOff() {
	m.t.Helper()
	if m.tmux != nil {
		_ = exec.Command("tmux", "-S", m.tmux.Socket(), "kill-server").Run()
	}
	if err := procfs.End(ctx, 0, func() ([]procfs.Process, error) { return procfs.WithEnv(rigEnv, m.dir) }); err != nil {
		m.t.Error(err)
	}
	if m.store != nil {
		if err := m.store.Close(); err != nil {
			m.t.Error(err)
		}
		m.store = nil
	}
}

func (m *machine) reboot() {
	m.t.Helper()
	m.powerOff()
	m.stopping = false
	m.boot = procfs.Boot{ID: "after " + m.boot.ID, StartedAt: time.Now()}
	m.daemon()
}

func (m *machine) launch(agent string, recovery store.Recovery, parent string) store.Session {
	m.t.Helper()
	before := len(m.starts())
	row, err := m.sup.Launch(ctx, supervisor.LaunchRequest{Agent: m.agents[agent], Cwd: filepath.Join(m.dir, "work"), Recovery: recovery, ParentSessionID: parent, Label: agent})
	m.check(err)
	m.waitFor("the agent", func() bool { return len(m.starts()) > before })
	m.waitFor("the conversation", func() bool {
		row, err = m.sup.Settle(ctx, row.ID)
		return err == nil && row.ConversationID != ""
	})
	return row
}

func (m *machine) waitFor(what string, ok func() bool) {
	m.t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			m.t.Fatalf("timed out: %s", what)
		}
	}
}

func (m *machine) starts() []agentStart {
	m.t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.dir, "starts"))
	if err != nil && !os.IsNotExist(err) {
		m.t.Fatal(err)
	}
	var out []agentStart
	for line := range bytes.Lines(raw) {
		var one agentStart
		if json.Unmarshal(line, &one) != nil {
			break // still being written
		}
		out = append(out, one)
	}
	return out
}

// startsOf are the starts of the session's agent, the first launch included.
func (m *machine) startsOf(row store.Session) []agentStart {
	m.t.Helper()
	return slices.DeleteFunc(m.starts(), func(s agentStart) bool { return s.Conversation != row.ConversationID })
}

func (m *machine) state(row store.Session) store.RecoveryState {
	m.t.Helper()
	items, err := m.store.BootRecoveries(ctx)
	m.check(err)
	for _, item := range items {
		if item.SessionID == row.ID {
			return item.State
		}
	}
	return ""
}
