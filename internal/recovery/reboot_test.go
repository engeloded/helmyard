package recovery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

func TestWrappedAgentsComeBackAfterAReboot(t *testing.T) {
	m := newMachine(t)
	claude := m.launch("routed-claude", store.RecoveryContinue, "")
	codex := m.launch("routed-codex", "", "")
	helper := m.launch("claude", "", claude.ID)
	stopped := m.launch("claude", "", "")
	_, err := m.sup.Kill(ctx, stopped.ID, supervisor.KillOptions{})
	m.check(err)
	m.reboot()
	m.check(m.sup.Reconcile(ctx)) // in the wrong order, on purpose
	m.check(m.recov.Note(ctx))
	m.check(m.recov.Run(ctx))
	for _, row := range []store.Session{claude, codex} {
		starts := m.startsOf(row)
		if len(starts) != 2 || m.state(row) != store.RecoveryBack {
			t.Fatalf("%s is %s: %+v", row.Label, m.state(row), starts)
		}
		if told := strings.Contains(starts[1].Prompt, helper.ID); told != (row.ID == claude.ID) {
			t.Errorf("%s was told %q", row.Label, starts[1].Prompt)
		}
	}
	if len(m.startsOf(helper)) != 1 || m.state(helper) != store.RecoveryLeft {
		t.Errorf("the helper is %s", m.state(helper))
	}
	if len(m.startsOf(stopped)) != 1 || m.state(stopped) != "" {
		t.Errorf("the stopped one is %s", m.state(stopped))
	}
	m.daemon() // a second start in the same boot
	m.check(m.recov.Note(ctx))
	m.check(m.recov.Run(ctx))
	if n := len(m.starts()); n != 6 {
		t.Fatalf("%d starts", n)
	}
}

// The host asks its processes to end, so the pane's script has time to record the end of the
// agent, and the daemon can still see that or that the terminal is gone. That is no crash.
func TestAnOrderlyShutdown(t *testing.T) {
	m := newMachine(t)
	unseen := m.launch("claude", "", "")
	m.endAgent(unseen)
	m.reboot()
	m.check(m.recov.Run(ctx))
	ended := m.launch("claude", "", "")
	gone := m.launch("claude", "", "")
	m.stopping = true
	m.endAgent(ended)
	m.check(m.tmux.Kill(ctx, gone.TmuxSession, m.run(gone)))
	for range 2 {
		m.check(m.sup.Reconcile(ctx))
	}
	if list := listed(t, m.recov); len(list) != 0 {
		t.Fatalf("listed as crashed: %+v", list)
	}
	m.reboot()
	m.check(m.recov.Run(ctx))
	for row, starts := range map[store.Session]int{unseen: 3, ended: 2, gone: 2} {
		if m.state(row) != store.RecoveryBack || len(m.startsOf(row)) != starts {
			t.Errorf("it is %q after %d starts, want %d", m.state(row), len(m.startsOf(row)), starts)
		}
	}
}

func (m *machine) run(row store.Session) string {
	m.t.Helper()
	run, err := m.store.LatestRun(row.ID)
	m.check(err)
	return run.ID
}

// endAgent asks the session's agent to end and waits for the pane's record of it.
func (m *machine) endAgent(row store.Session) {
	m.t.Helper()
	starts := m.startsOf(row)
	m.check(syscall.Kill(starts[len(starts)-1].PID, syscall.SIGTERM))
	m.waitFor("the exit record", func() bool {
		_, err := os.Stat(filepath.Join(m.dir, "data", "exits", m.run(row)+".json"))
		return err == nil
	})
}

func TestACrashIsOnlyListed(t *testing.T) {
	m := newMachine(t)
	row := m.launch("routed-claude", store.RecoveryContinue, "")
	m.check(syscall.Kill(m.starts()[0].PID, syscall.SIGKILL))
	onlyListed := func(when string) {
		t.Helper()
		m.waitFor(when, func() bool {
			m.check(m.sup.Reconcile(ctx))
			return len(listed(t, m.recov)) == 1
		})
		m.check(m.recov.Run(ctx))
		entry := listed(t, m.recov)[row.ID]
		if entry.Reason != "its agent ended with status 1" || entry.AfterReboot || len(m.starts()) != 1 {
			t.Fatalf("%s: %+v, %d starts", when, entry, len(m.starts()))
		}
	}
	onlyListed("after the crash")
	m.daemon()
	onlyListed("after a daemon restart")
	m.reboot()
	onlyListed("after a reboot")
	_, err := m.sup.Resume(ctx, row.ID, "")
	m.check(err)
	if list := listed(t, m.recov); len(list) != 0 {
		t.Fatalf("still listed after its resume: %+v", list)
	}
}

func TestStoppingASessionThatWaits(t *testing.T) {
	m := newMachine(t)
	row := m.launch("claude", "", "")
	helper := m.launch("claude", "", row.ID)
	m.reboot()
	m.check(m.recov.Note(ctx))
	m.check(m.sup.Reconcile(ctx))
	if result, err := m.sup.Kill(ctx, row.ID, supervisor.KillOptions{}); err != nil || !result.Done {
		t.Fatalf("%+v %v", result, err)
	}
	m.check(m.recov.Run(ctx))
	if m.state(row) != store.RecoveryClosed || len(m.startsOf(row)) != 1 {
		t.Fatalf("%s: %+v", m.state(row), m.startsOf(row))
	}
	if list := listed(t, m.recov); len(list) != 1 || list[helper.ID].Reason != reasonNoParent {
		t.Fatalf("%+v", list)
	}
	_, err := m.sup.Resume(ctx, row.ID, "") // the user can still change their mind
	m.check(err)
}

func TestADaemonRestartWhileASessionComesBack(t *testing.T) {
	m := newMachine(t)
	cut := m.launch("claude", store.RecoveryContinue, "")
	claimed := m.launch("claude", store.RecoveryContinue, "")
	m.reboot()
	m.check(m.recov.Note(ctx))
	m.check(m.sup.Reconcile(ctx))
	// This one was claimed by a daemon that was killed before it could start anything.
	run := store.Run{ID: uuid.NewString(), SessionID: claimed.ID, Kind: store.RunResume, ConversationID: claimed.ConversationID, Argv: []string{"claude"}}
	_, err := m.store.BeginResume(store.StateDead, run)
	m.check(err)
	// The other was started by it, and nobody saw it come up.
	seen, err := m.store.LatestRun(cut.ID)
	m.check(err)
	_, err = m.sup.Reopen(ctx, cut.ID, seen.ID, "the notice")
	m.check(err)
	for range 2 {
		m.daemon()
		m.check(m.recov.Note(ctx))
		m.check(m.recov.Run(ctx))
	}
	for _, row := range []store.Session{cut, claimed} {
		starts := m.startsOf(row)
		if m.state(row) != store.RecoveryBack || len(starts) != 2 || starts[1].Prompt == "" {
			t.Errorf("%s: %+v", m.state(row), starts)
		}
	}
}

func TestAStoppingDaemonFinishesTheStartUnderWay(t *testing.T) {
	m := newMachine(t)
	row := m.launch("claude", store.RecoveryContinue, "")
	m.reboot()
	stopping, stop := context.WithCancel(ctx)
	wait := m.recov.wait
	m.recov.wait = func(ctx context.Context, _ time.Duration) bool { stop(); return wait(ctx, 0) }
	if err := m.recov.Run(stopping); err == nil {
		t.Fatal("no word that it was cut off")
	}
	m.daemon()
	m.check(m.recov.Run(ctx))
	// Nobody watched it for a while here, so it can be back before it has logged its start.
	m.waitFor("the start under way", func() bool { return len(m.startsOf(row)) >= 2 })
	if m.state(row) != store.RecoveryBack || len(m.startsOf(row)) != 2 {
		t.Fatalf("%s: %+v", m.state(row), m.startsOf(row))
	}
}

func TestAWrapperThatFailsAtFirst(t *testing.T) {
	m := newMachine(t)
	row := m.launch("routed-claude", store.RecoveryContinue, "")
	m.reboot()
	fail := filepath.Join(m.dir, "fail")
	m.check(os.WriteFile(fail, nil, 0o600))
	wait, waits := m.recov.wait, 0
	m.recov.wait = func(ctx context.Context, pause time.Duration) bool {
		if waits++; waits == 4 { // watched, paused, watched, paused
			m.check(os.Remove(fail))
		}
		return wait(ctx, pause)
	}
	m.check(m.recov.Run(ctx))
	if starts := m.startsOf(row); m.state(row) != store.RecoveryBack || len(starts) != 2 {
		t.Fatalf("%s: %+v", m.state(row), starts)
	}
	runs, err := m.store.ListRuns(row.ID)
	if err != nil || len(runs) != 4 {
		t.Fatalf("%d runs, %v", len(runs), err)
	}
}

func TestAConversationOpenElsewhereIsNotOpenedTwice(t *testing.T) {
	m := newMachine(t)
	row := m.launch("claude", "", "")
	m.reboot()
	m.check(m.recov.Note(ctx))
	// The user has it open in a terminal of their own.
	t.Setenv(rigEnv, m.dir)
	other := startClaude(t, m, row.ConversationID)
	waits := 0
	wait := m.recov.wait
	m.recov.wait = func(ctx context.Context, _ time.Duration) bool { waits++; return wait(ctx, 0) }
	m.check(m.recov.Run(ctx))
	entry := listed(t, m.recov)[row.ID]
	if waits != maxAttempts || !strings.Contains(entry.Reason, "still open in another terminal") || len(m.startsOf(row)) != 2 {
		t.Fatalf("%+v after %d waits, beside process %d", entry, waits, other)
	}
}

func startClaude(t *testing.T, m *machine, conversation string) int {
	t.Helper()
	before := len(m.starts())
	cmd := exec.Command(filepath.Join(m.dir, "bin", "claude"), "--resume", conversation)
	m.check(cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	m.waitFor("the other agent", func() bool { return len(m.starts()) > before })
	return cmd.Process.Pid
}
