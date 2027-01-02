package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

var ctx = context.Background()

// rigEnv marks every process of a rig, so that its cleanup finds them all.
const rigEnv = "SESSIONBAY_TEST_RIG"

// rig is a supervisor with a ledger, a tmux server and agents of the test's own.
type rig struct {
	*Supervisor
	t      *testing.T
	dir    string
	store  *store.Store
	agents map[string]AgentSpec
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir, err := os.MkdirTemp("", "hy") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("TMUX_TMPDIR", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", "") // the test itself can run below an agent
	t.Setenv("CODEX_HOME", "")
	r := &rig{t: t, dir: dir, agents: map[string]AgentSpec{}}
	t.Cleanup(r.clean)
	for _, sub := range []string{"bin", "work"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex", "router"} {
		if err := os.Symlink(self, filepath.Join(dir, "bin", name)); err != nil {
			t.Fatal(err)
		}
	}
	router := []string{"router", "--stay"}
	for _, spec := range []AgentSpec{
		{Name: "plain-claude", Harness: store.HarnessClaude},
		{Name: "plain-codex", Harness: store.HarnessCodex},
		{Name: "routed-claude", Harness: store.HarnessClaude, Command: append(router[:2:2], filepath.Join(dir, "bin", "claude"))},
		{Name: "routed-codex", Harness: store.HarnessCodex, Command: append(router[:2:2], filepath.Join(dir, "bin", "codex"))},
	} {
		r.agents[spec.Name] = spec
	}
	r.open()
	return r
}

// open starts the supervisor, as a new daemon would.
func (r *rig) open() {
	r.t.Helper()
	server, err := tmux.New(tmux.Options{Dir: filepath.Join(r.dir, "run"), NoSystemd: true})
	if err != nil {
		r.t.Fatal(err)
	}
	if r.store, err = store.Open(filepath.Join(r.dir, "data", "ledger.db")); err != nil {
		r.t.Fatal(err)
	}
	r.Supervisor, err = New(Config{
		Store: r.store, Tmux: server, DataDir: filepath.Join(r.dir, "data"), Home: r.dir,
		SessionPath: filepath.Join(r.dir, "bin") + ":/usr/bin:/bin",
		Env:         map[string]string{logEnv: r.logFile(), rigEnv: r.dir},
		Questions:   func(string, time.Time) (bool, error) { return false, nil },
		Resolve: func(_ context.Context, name string) (AgentSpec, error) {
			spec, ok := r.agents[name]
			if !ok {
				return AgentSpec{}, errors.New("no such agent")
			}
			return spec, nil
		},
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

// restart is a daemon that ends and starts again.
func (r *rig) restart() {
	r.t.Helper()
	if err := r.store.Close(); err != nil {
		r.t.Fatal(err)
	}
	r.open()
}

func (r *rig) clean() {
	if r.Supervisor != nil {
		// An agent's command can have dropped its marks, and then only a kill finds it.
		rows, err := r.store.ListSessions(store.Filter{States: []store.State{store.StateRunning}}, 0, 0)
		if err != nil {
			r.t.Error(err)
		}
		for _, row := range rows {
			if _, err := r.Kill(ctx, row.ID, KillOptions{}); err != nil {
				r.t.Error(err)
			}
		}
		_ = exec.Command("tmux", "-S", r.cfg.Tmux.Socket(), "kill-server").Run()
		_ = r.store.Close()
	}
	if err := procfs.End(ctx, time.Second, func() ([]procfs.Process, error) { return procfs.WithEnv(rigEnv, r.dir) }); err != nil {
		r.t.Error(err)
	}
	_ = os.RemoveAll(r.dir)
}

func (r *rig) logFile() string { return filepath.Join(r.dir, "starts") }

// tmux runs a command on the rig's server.
func (r *rig) tmux(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("tmux", append([]string{"-S", r.cfg.Tmux.Socket()}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("tmux %v: %v: %s", args, err, out)
	}
	return string(bytes.TrimSpace(out))
}

// starts returns the agents that were started so far.
func (r *rig) starts() []agentStart {
	r.t.Helper()
	raw, err := os.ReadFile(r.logFile())
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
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

// started waits for the n-th start and returns it.
func (r *rig) started(n int) agentStart {
	r.t.Helper()
	defer func() {
		if r.t.Failed() && len(r.starts()) < n { // what the panes show tells why
			r.t.Log(r.allPanes())
		}
	}()
	waitFor(r.t, "the start of an agent", func() bool { return len(r.starts()) >= n })
	return r.starts()[n-1]
}

func (r *rig) request(agent string) LaunchRequest {
	return LaunchRequest{Agent: r.agents[agent], Cwd: filepath.Join(r.dir, "work")}
}

func (r *rig) launched(req LaunchRequest) store.Session {
	r.t.Helper()
	row, err := r.Launch(ctx, req)
	if err != nil {
		r.t.Fatal(err)
	}
	if row.State != store.StateRunning {
		r.t.Fatalf("state %s", row.State)
	}
	return row
}

func (r *rig) resumed(id string) store.Session {
	r.t.Helper()
	result, err := r.Resume(ctx, id, "")
	if err != nil || result.AlreadyRunning || result.Session.State != store.StateRunning {
		r.t.Fatalf("%+v %v", result, err)
	}
	return result.Session
}

func (r *rig) killed(id string) {
	r.t.Helper()
	result, err := r.Kill(ctx, id, KillOptions{})
	if err != nil || !result.Done || result.Session.State != store.StateDead {
		r.t.Fatalf("%+v %v", result, err)
	}
}

func (r *rig) row(id string) store.Session {
	r.t.Helper()
	row, err := r.store.GetSession(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return row
}

func (r *rig) run(id string) store.Run {
	r.t.Helper()
	run, err := r.store.LatestRun(id)
	if err != nil {
		r.t.Fatal(err)
	}
	return run
}

func (r *rig) reconcile() {
	r.t.Helper()
	if err := r.Reconcile(ctx); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) hasTerminal(row store.Session) bool {
	r.t.Helper()
	_, found, err := r.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil {
		r.t.Fatal(err)
	}
	return found
}

// processes are all of the rig's agents and what they started, except what hides its
// environment. Those of the panes' shells do not count.
func (r *rig) processes() []procfs.Process {
	r.t.Helper()
	all, err := procfs.WithEnv(rigEnv, r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	return all
}

func alive(pid int) bool {
	stat, err := procfs.ReadStat(pid)
	return err == nil && !stat.Ended
}

// allPanes is what all panes show.
func (r *rig) allPanes() string {
	tmux := func(args ...string) string {
		out, err := exec.Command("tmux", append([]string{"-S", r.cfg.Tmux.Socket()}, args...)...).CombinedOutput()
		if err != nil {
			return err.Error()
		}
		return string(out)
	}
	var all strings.Builder
	for pane := range strings.Lines(tmux("list-panes", "-a", "-F", "#{pane_id}")) {
		all.WriteString(pane + tmux("capture-pane", "-p", "-t", strings.TrimSpace(pane)))
	}
	return all.String()
}
