package supervisor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

func TestKillLeavesNothingBehind(t *testing.T) {
	for _, name := range []string{"plain-claude", "routed-claude"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			spec := r.agents[name]
			spec.Env = map[string]string{stubbornEnv: "1", childEnv: "1"}
			req := r.request(name)
			req.Agent = spec
			row := r.launched(req)
			agent := r.started(1)
			// The command without any mark is found by its parent.
			tree, err := procfs.Tree(agent.PID)
			if err != nil || len(tree) < 3 {
				t.Fatalf("%v %v", tree, err)
			}
			r.tmux("split-window", "-d", "-t", "="+row.TmuxSession+":", "sleep 3004")
			other := r.launched(r.request("plain-codex"))
			bystander := r.started(2)
			r.killed(row.ID)
			if left, err := procfs.StillAlive(tree); err != nil || len(left) != 0 {
				t.Fatalf("left behind %v, %v", left, err)
			}
			if r.hasTerminal(row) {
				t.Fatal("the terminal is still there")
			}
			if !alive(bystander.PID) || !r.hasTerminal(other) {
				t.Fatal("another session was stopped too")
			}
			for _, p := range r.processes() {
				if p.PID != bystander.PID {
					t.Fatalf("process %d is left", p.PID)
				}
			}
		})
	}
}

func TestKillRecordsHowTheAgentEnded(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.killed(row.ID)
	events, err := r.store.ListEvents(row.ID)
	if err != nil || len(events) != 2 || events[0].Kind != store.EventAgentExit || events[0].Signal != "SIGTERM" || events[1].Kind != store.EventKilled {
		t.Fatalf("%+v %v", events, err)
	}
	if left, err := os.ReadDir(r.exits); err != nil || len(left) != 0 {
		t.Fatalf("%v %v", left, err)
	}
}

func TestARepeatedKillSparesALaterRun(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	first := r.run(row.ID)
	for range 2 {
		result, err := r.Kill(ctx, row.ID, KillOptions{RequestID: "q"})
		if err != nil || !result.Done {
			t.Fatalf("%+v %v", result, err)
		}
	}
	r.resumed(row.ID)
	agent := r.started(2)
	if result, err := r.Kill(ctx, row.ID, KillOptions{RequestID: "q"}); err != nil || !result.Done {
		t.Fatalf("%+v %v", result, err)
	}
	if _, err := r.Kill(ctx, row.ID, KillOptions{RunID: first.ID}); !errors.Is(err, store.ErrRunChanged) {
		t.Fatalf("got %v", err)
	}
	if !alive(agent.PID) || r.row(row.ID).State != store.StateRunning {
		t.Fatal("the later run was stopped")
	}
}

// launchedWithChildren starts an agent with two children that left its terminal, one of them
// without any mark, and returns the processes of all three.
func (r *rig) launchedWithChildren() (store.Session, agentStart, []procfs.Process) {
	r.t.Helper()
	req := r.request("plain-claude")
	req.Agent.Env = map[string]string{childEnv: "1"}
	row := r.launched(req)
	agent := r.started(1)
	tree, err := procfs.Tree(agent.PID)
	if err != nil || len(tree) < 3 {
		r.t.Fatalf("%v %v", tree, err)
	}
	r.t.Cleanup(func() { // the rig cannot find the one without a mark
		if err := procfs.End(ctx, time.Second, func() ([]procfs.Process, error) { return procfs.StillAlive(tree) }); err != nil {
			r.t.Error(err)
		}
	})
	return row, agent, tree
}

func TestAKillThatCannotBeProvedIsFinishedLater(t *testing.T) {
	r := newRig(t)
	row, agent, tree := r.launchedWithChildren()
	socket := r.cfg.Tmux.Socket()
	if err := os.Rename(socket, socket+".hidden"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(socket+".hidden", socket) }) // for the rig, if this fails before
	result, err := r.Kill(ctx, row.ID, KillOptions{})
	if err != nil || result.Done || result.Reason == "" || result.Session.State != store.StateStopping {
		t.Fatalf("%+v %v", result, err)
	}
	// Its terminal cannot be asked for, which must not leave the agent at work.
	if left, err := procfs.StillAlive(tree); err != nil || len(left) != 0 {
		t.Fatalf("left behind %v, %v", left, err)
	}
	if _, err := r.Resume(ctx, row.ID, ""); !errors.Is(err, ErrStopping) {
		t.Fatalf("got %v", err)
	}
	if err := os.Rename(socket+".hidden", socket); err != nil {
		t.Fatal(err)
	}
	r.restart()
	r.reconcile()
	if r.row(row.ID).State != store.StateDead || alive(agent.PID) || r.hasTerminal(row) {
		t.Fatal("the kill was not finished")
	}
}

func TestAKillSurvivesTheDaemon(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	agent := r.started(1)
	if _, err := r.store.AcceptKill(store.KillRequest{SessionID: row.ID, RequestID: "q", Owner: "a daemon that died"}); err != nil {
		t.Fatal(err)
	}
	r.reconcile() // another caller has it
	if r.row(row.ID).State != store.StateStopping || !alive(agent.PID) {
		t.Fatal("took over a kill that is being carried out")
	}
	r.restart()
	r.reconcile()
	if r.row(row.ID).State != store.StateDead || alive(agent.PID) {
		t.Fatal("the kill was not finished")
	}
}

func TestAKillEndsTheAgentThoughItsNameIsTaken(t *testing.T) {
	r := newRig(t)
	row, _, tree := r.launchedWithChildren()
	r.tmux("rename-session", "-t", "="+row.TmuxSession, "moved")
	r.tmux("new-session", "-d", "-s", row.TmuxSession, "sleep 3006")
	result, err := r.Kill(ctx, row.ID, KillOptions{})
	if err != nil || result.Done || result.Reason == "" {
		t.Fatalf("%+v %v", result, err)
	}
	if left, err := procfs.StillAlive(tree); err != nil || len(left) != 0 {
		t.Fatalf("left behind %v, %v", left, err)
	}
	if !r.hasTerminal(row) {
		t.Fatal("the terminal of another was ended")
	}
	r.tmux("kill-session", "-t", "="+row.TmuxSession)
	r.restart()
	r.reconcile()
	if r.row(row.ID).State != store.StateDead {
		t.Fatal("the kill was not finished")
	}
}

// The child without a mark can only be found below its parent, which must not end before it.
func TestAKillThatIsCutShortKeepsWhatLeadsToTheRest(t *testing.T) {
	r := newRig(t)
	row, agent, tree := r.launchedWithChildren()
	r.tmux("rename-session", "-t", "="+row.TmuxSession, "moved")
	r.tmux("new-session", "-d", "-s", row.TmuxSession, "sleep 3007")
	short, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.endWithoutTerminal(short, r.run(row.ID).ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	time.Sleep(200 * time.Millisecond) // for a signal to do its work
	if !alive(agent.PID) {
		t.Fatal("the agent ended first")
	}
	if result, err := r.Kill(ctx, row.ID, KillOptions{}); err != nil || result.Done {
		t.Fatalf("%+v %v", result, err)
	}
	if left, err := procfs.StillAlive(tree); err != nil || len(left) != 0 {
		t.Fatalf("left behind %v, %v", left, err)
	}
}

// A daemon that was started from a session is below it.
func TestAKillWithoutATerminalSparesTheDaemon(t *testing.T) {
	r := newRig(t)
	child := exec.Command("sleep", "3008")
	child.Env = []string{tmux.RunEnv + "=marked"} // as a scan could take it for one of the run
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	above, err := procfs.ReadStat(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	all, err := withBelow([]procfs.Process{above.Process})
	if err != nil || !slices.Contains(all, above.Process) {
		t.Fatalf("%v %v", all, err)
	}
	for _, p := range all {
		if p.PID == os.Getpid() || p.PID == child.Process.Pid {
			t.Fatalf("%d would be ended", p.PID)
		}
	}
	if marked, err := r.processesOf("marked", 0); err != nil || len(marked) != 0 {
		t.Fatalf("%v would be ended, %v", marked, err)
	}
}

func TestAForeignTerminalIsSpared(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.killed(row.ID)
	r.tmux("new-session", "-d", "-s", row.TmuxSession, "sleep 3005")
	if _, err := r.Resume(ctx, row.ID, ""); !errors.Is(err, ErrForeignTerminal) {
		t.Fatalf("got %v", err)
	}
	if err := r.Delete(ctx, row.ID); !errors.Is(err, ErrForeignTerminal) {
		t.Fatalf("got %v", err)
	}
	r.reconcile()
	if !r.hasTerminal(row) || r.row(row.ID).State != store.StateDead {
		t.Fatal("it was ended")
	}
}

// A daemon can die while its tmux command still runs, so a pane can come up after its run
// was given up. It must not start an agent, nor stand in the way of a later run.
func TestALatePaneStartsNoAgent(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.killed(row.ID)
	old := r.run(row.ID)
	late := func() {
		t.Helper()
		err := r.cfg.Tmux.Start(ctx, tmux.NewSession{
			Name: row.TmuxSession, RunID: old.ID, Cwd: row.Cwd,
			Argv: paneArgv(store.HarnessClaude, r.login.Load().shell, r.exitFile(old.ID), old.ID, []string{r.cfg.Executable, envelope.ExecCommand, r.launch, old.ID}),
		})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the late pane", func() bool { _, ended, err := r.readExit(old.ID); return err == nil && ended })
	}
	late()
	if n := len(r.starts()); n != 1 {
		t.Fatalf("%d agents were started", n)
	}
	r.reconcile()
	if r.hasTerminal(row) {
		t.Fatal("the late pane was left")
	}
	late()
	r.resumed(row.ID)
	if again := r.started(2); again.Run != r.run(row.ID).ID {
		t.Fatalf("%+v", again)
	}
}

func TestDelete(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	agent := r.started(1)
	if err := r.Delete(ctx, row.ID); !errors.Is(err, ErrNotDead) || !alive(agent.PID) {
		t.Fatalf("got %v", err)
	}
	r.killed(row.ID)
	if err := r.Delete(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.GetSession(row.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := r.Kill(ctx, row.ID, KillOptions{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestPaneArgvIsData(t *testing.T) {
	command := []string{"/bin/x", "$(touch y)", "it's"}
	argv := paneArgv(store.HarnessClaude, loginshell.Shell{}, "/x/a.json", "run", command)
	if strings.Contains(argv[2], "touch") || argv[len(argv)-1] != "it's" || argv[0] != "/bin/sh" {
		t.Fatalf("%q", argv)
	}
	// What is asked for its environment stays open afterwards. A session that is a shell reads .zshrc itself.
	zsh := loginshell.Shell{Path: "/bin/zsh", Flags: []string{"-l", "-i"}}
	argv = paneArgv(store.HarnessClaude, zsh, "/x/a.json", "run", command)
	if !slices.Equal(argv[6:8], []string{"/bin/zsh", "-l"}) || !slices.Equal(argv[len(argv)-3:], []string{"/bin/zsh", "-l", "-i"}) {
		t.Fatalf("%q", argv)
	}
	if argv = paneArgv(store.HarnessShell, zsh, "/x/a.json", "run", command); !slices.Equal(argv[len(argv)-2:], []string{"/bin/zsh", "-l"}) {
		t.Fatalf("%q", argv)
	}
}
