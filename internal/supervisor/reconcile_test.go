package supervisor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// halfStarted puts a session in the ledger as a daemon leaves it that dies while starting.
func (r *rig) halfStarted(withPane bool) (store.Session, store.Run) {
	r.t.Helper()
	row, err := newRow(r.request("plain-claude"))
	if err != nil {
		r.t.Fatal(err)
	}
	run := store.Run{ID: uuid.NewString(), SessionID: row.ID, Kind: store.RunLaunch, ConversationID: row.ConversationID,
		Argv: []string{filepath.Join(r.dir, "bin", "claude"), "--session-id", row.ConversationID}}
	if row, err = r.store.CreateLaunch(row, run, nil); err != nil {
		r.t.Fatal(err)
	}
	command, err := envelope.Write(r.launch, envelope.Launch{RunID: run.ID, Argv: run.Argv, Cwd: row.Cwd, Env: agentEnv(r, row, run.ID)})
	if err != nil {
		r.t.Fatal(err)
	}
	if withPane {
		if err := r.cfg.Tmux.Start(ctx, tmux.NewSession{Name: row.TmuxSession, RunID: run.ID, Cwd: row.Cwd,
			Argv: paneArgv(store.HarnessClaude, r.login.Load().shell, r.exitFile(run.ID), run.ID, append([]string{r.cfg.Executable}, command...))}); err != nil {
			r.t.Fatal(err)
		}
	}
	return row, run
}

func TestAStartTheDaemonDidNotFinish(t *testing.T) {
	r := newRig(t)
	came, _ := r.halfStarted(true)
	never, _ := r.halfStarted(false)
	agent := r.started(1)
	r.reconcile() // the start may still be under way
	if a, b := r.row(came.ID).State, r.row(never.ID).State; a != store.StatePending && a != store.StateRunning || b != store.StatePending {
		t.Fatalf("states %s and %s", a, b)
	}
	r.restart()
	r.reconcile()
	if got := r.row(came.ID).State; got != store.StateRunning || !alive(agent.PID) {
		t.Fatalf("the one that came up is %s", got)
	}
	if got := r.row(never.ID).State; got != store.StateDead {
		t.Fatalf("the one that did not is %s", got)
	}
	if left, err := envelope.Leftovers(r.launch); err != nil || len(left) != 0 {
		t.Fatalf("launches left: %v, %v", left, err)
	}
	r.resumed(never.ID)
}

func TestReconcileKeepsWhatRuns(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	agent := r.started(1)
	socket := r.cfg.Tmux.Socket()
	if err := os.Rename(socket, socket+".hidden"); err != nil {
		t.Fatal(err)
	}
	if err := r.Reconcile(ctx); err == nil {
		t.Fatal("no error although tmux could not be asked")
	}
	if r.row(row.ID).State != store.StateRunning || !alive(agent.PID) {
		t.Fatal("not knowing was taken for gone")
	}
	if err := os.Rename(socket+".hidden", socket); err != nil {
		t.Fatal(err)
	}
	r.reconcile()
	if r.row(row.ID).State != store.StateRunning {
		t.Fatal("a running session was given up")
	}
}

func TestReconcileFollowsClaudeToAnotherConversation(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("routed-claude"))
	agent := r.started(1)
	stat, err := procfs.ReadStat(agent.PID)
	if err != nil {
		t.Fatal(err)
	}
	next := uuid.NewString()
	file := filepath.Join(r.dir, ".claude", "sessions", itoa(agent.PID)+".json")
	if err := os.WriteFile(file, fmt.Appendf(nil, `{"sessionId":%q,"procStart":%q}`, next, harness.ClaudeStart(stat.Process)), 0o600); err != nil {
		t.Fatal(err)
	}
	r.reconcile()
	if got := r.row(row.ID).ConversationID; got != next {
		t.Fatalf("conversation %q, want %q", got, next)
	}
	r.killed(row.ID)
	r.resumed(row.ID)
	if got := r.started(2).Conversation; got != next {
		t.Fatalf("resumed %q, want %q", got, next)
	}
}

func agentEnv(r *rig, row store.Session, runID string) map[string]string {
	env, _ := r.env(r.agents["plain-claude"], row, runID)
	return env
}
