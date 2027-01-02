package supervisor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// leaves has the user leave the agent, and waits for the shell that takes its place.
func (r *rig) leaves(row store.Session) {
	r.t.Helper()
	r.tmux("send-keys", "-t", row.TmuxSession, "/exit", "Enter")
	waitFor(r.t, "the end of the agent", func() bool { _, ended, err := r.readExit(r.run(row.ID).ID); return err == nil && ended })
}

// types has the user start an agent in a pane's shell. It returns once the agent shows its box.
func (r *rig) types(pane, name, args string) agentStart {
	r.t.Helper()
	before := len(r.starts())
	r.tmux("send-keys", "-t", pane, fmt.Sprintf("clear; %s=%s %s %s", logEnv, r.logFile(), filepath.Join(r.dir, "bin", name), args), "Enter")
	start := r.started(before + 1)
	waitFor(r.t, "the input box", func() bool { return strings.Contains(r.tmux("capture-pane", "-p", "-t", pane), "❯") })
	return start
}

func (r *rig) wantEnded(id string, want bool) {
	r.t.Helper()
	if ended, err := r.AgentEnded(id); err != nil || ended != want {
		r.t.Fatalf("ended = %v, %v; want %v", ended, err, want)
	}
}

func (r *rig) wantConversation(id, want string) {
	r.t.Helper()
	if file, err := r.Conversation(ctx, id); err != nil || file.ID != want {
		r.t.Fatalf("conversation %q, %v; want %s", file.ID, err, want)
	}
}

func TestClaudeStartedAgainInItsShell(t *testing.T) {
	r := newRig(t)
	row, transcript := r.idleClaude("plain-claude")
	r.leaves(row)
	r.wantEnded(row.ID, true)
	r.wantRefusal(row.ID, store.RefusedDead)

	again := r.types(row.TmuxSession, "claude", "--resume "+row.ConversationID)
	r.wantEnded(row.ID, false)
	if runID, ended, err := r.AgentRun(row.ID); err != nil || ended || runID != "" {
		t.Fatalf("hand-started agent advertised as restartable: %q, %v, %v", runID, ended, err)
	}
	r.wantConversation(row.ID, row.ConversationID)
	if file, err := r.Conversation(ctx, row.ID); err != nil || !file.ByHand {
		t.Errorf("not known as started by hand: %+v, %v", file, err)
	}
	if got, why, err := r.Deliver(ctx, row.ID, "hello again", nil); got != store.MessageDelivered || err != nil {
		t.Fatalf("%s %s %v", got, why, err)
	}
	if result, err := r.Resume(ctx, row.ID, ""); err != nil || !result.AlreadyRunning {
		t.Fatalf("resume beside it: %+v, %v", result, err)
	}
	sayTo(transcript, strings.TrimSpace(claudeWorking))
	if got, err := r.StopAgent(ctx, row.ID, nil, true); err != nil || got.Outcome != StopDone {
		t.Fatalf("stop: %+v, %v", got, err)
	}

	// While it is suspended the shell gets the keys.
	if err := syscall.Kill(again.PID, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the shell", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && ended })
	r.wantRefusal(row.ID, store.RefusedDead)
	if got, err := r.StopAgent(ctx, row.ID, nil, true); err != nil || got.Reason != store.RefusedDead {
		t.Fatalf("stop of a shell: %+v, %v", got, err)
	}
	r.tmux("send-keys", "-t", row.TmuxSession, "fg", "Enter")
	waitFor(t, "the agent", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && !ended })

	r.leaves(row)
	waitFor(t, "the shell", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && ended })
	other := uuid.NewString()
	r.types(row.TmuxSession, "claude", "--session-id "+other+" -- begin")
	r.wantConversation(row.ID, other)
	r.reconcile()
	if got := r.row(row.ID).ConversationID; got != other {
		t.Fatalf("the ledger has %s, want %s", got, other)
	}
	if sent, err := r.SendFromChat(ctx, row.ID, uuid.NewString(), UserMessage{Text: "hello"}); err != nil || sent.Outcome != store.MessageDelivered {
		t.Fatalf("%+v, %v", sent, err)
	}
}

// An agent that the user starts in a pane of their own is not the session's.
func TestAgentStartedInAnotherPane(t *testing.T) {
	r := newRig(t)
	row, _ := r.idleClaude("plain-claude")
	r.leaves(row)
	pane := r.tmux("split-window", "-P", "-F", "#{pane_id}", "-c", row.Cwd, "-t", row.TmuxSession, "bash --norc")
	r.types(pane, "claude", "--resume "+row.ConversationID)
	r.wantEnded(row.ID, true)
	r.wantRefusal(row.ID, store.RefusedDead)
}

func TestCodexStartedAgainInItsShell(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-codex"))
	id := r.started(1).Conversation
	waitFor(t, "the input box", func() bool { return strings.Contains(r.tmux("capture-pane", "-p", "-t", row.TmuxSession), "❯") })
	r.leaves(row)
	r.wantEnded(row.ID, true)
	r.types(row.TmuxSession, "codex", "resume "+id)
	r.wantEnded(row.ID, false)
	r.wantConversation(row.ID, id)
	r.leaves(row)
	waitFor(t, "the shell", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && ended })

	// Before its first turn Codex has no conversation open, and only its program tells.
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(shell)
	program := filepath.Join(r.dir, "codex")
	if err := errors.Join(err, os.WriteFile(program, raw, 0o700)); err != nil {
		t.Fatal(err)
	}
	waits := program + " -c 'sleep 300; :'"
	r.tmux("send-keys", "-t", row.TmuxSession, "stty sane", "Enter") // the fake left it raw, without Ctrl+C
	// The same program can do what takes no message.
	for _, command := range []string{"exec", "mcp-server"} {
		r.tmux("send-keys", "-t", row.TmuxSession, waits+" "+command, "Enter")
		waitFor(t, command, func() bool { return strings.HasSuffix(r.front(row), command) })
		r.wantEnded(row.ID, true)
		r.wantRefusal(row.ID, store.RefusedDead)
		r.tmux("send-keys", "-t", row.TmuxSession, "C-c")
		waitFor(t, "the shell", func() bool { return !strings.HasSuffix(r.front(row), command) })
	}
	r.tmux("send-keys", "-t", row.TmuxSession, waits, "Enter")
	waitFor(t, "the program", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && !ended })
	if to, refusal, err := r.recipientOf(ctx, row.ID); err != nil || refusal != "" || len(to.talks) != 0 || to.queue.AddKey != harness.QueueOf(store.HarnessCodex).AddKey {
		t.Fatalf("%+v %q %v", to, refusal, err)
	}
	// Whether it works is not known, so nothing is typed that no person sent.
	r.wantRefusal(row.ID, store.RefusedTurn)
}

// front is the command line of what gets the keys in the session's pane.
func (r *rig) front(row store.Session) string {
	r.t.Helper()
	shell, err := strconv.Atoi(r.tmux("display-message", "-p", "-t", row.TmuxSession, "#{pane_pid}"))
	if err != nil {
		r.t.Fatal(err)
	}
	tree, err := procfs.Tree(shell)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, p := range tree {
		if stat, err := procfs.ReadStat(p.PID); err == nil && stat.InFront {
			args, _ := procfs.Args(p.PID)
			return strings.Join(args, " ")
		}
	}
	return ""
}

// What the ledger says of the first agent's end is not how the session stands, once another runs.
func TestALedgerFollowsTheAgentStartedAgain(t *testing.T) {
	r := newRig(t)
	row, _ := r.idleClaude("plain-claude")
	lists := func(what string, wantCrashed, wantReopened bool) {
		t.Helper()
		r.reconcile()
		crashed, err := r.store.CrashedSessions(ctx)
		if err != nil || (len(crashed) == 1) != wantCrashed {
			t.Errorf("%s: crashed %v, %v", what, crashed, err)
		}
		// As if the host went down now.
		closed, err := r.store.ClosedByReboot(ctx, time.Now().Add(time.Second))
		if err != nil || (len(closed) == 1) != wantReopened {
			t.Errorf("%s: closed by a reboot %v, %v", what, closed, err)
		}
	}
	if err := syscall.Kill(r.started(1).PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the shell", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && ended })
	lists("it crashed", true, false)
	again := func() {
		r.types(row.TmuxSession, "claude", "--resume "+row.ConversationID)
	}
	again()
	lists("started again", false, true)
	r.tmux("send-keys", "-t", row.TmuxSession, "/exit", "Enter")
	waitFor(t, "the shell", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && ended })
	lists("left", false, false)
	again()
	lists("started once more", false, true)
	r.tmux("kill-session", "-t", row.TmuxSession)
	r.reconcile()
	if crashed, err := r.store.CrashedSessions(ctx); err != nil || len(crashed) != 1 {
		t.Errorf("its terminal vanished: %v, %v", crashed, err)
	}
	if runs, err := r.store.LastRuns([]string{row.ID}); err != nil || runs[row.ID].End == nil || runs[row.ID].End.Outcome != store.OutcomeLost {
		t.Errorf("its last run: %+v, %v", runs[row.ID].End, err)
	}
}
