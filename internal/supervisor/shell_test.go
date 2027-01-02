package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// typed types a command into the session's terminal and returns what it wrote to $OUT.
func (r *rig) typed(row store.Session, command string) string {
	r.t.Helper()
	out := filepath.Join(r.dir, "out")
	_ = os.Remove(out)
	r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "{ "+command+"; } > "+out+".new; mv "+out+".new "+out, "Enter")
	waitFor(r.t, "the shell", func() bool { _, err := os.Stat(out); return err == nil })
	raw, err := os.ReadFile(out)
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func (r *rig) shell() LaunchRequest {
	return LaunchRequest{Agent: r.cfg.Shell(), Cwd: filepath.Join(r.dir, "work"), Label: "a shell"}
}

func TestAShellIsASession(t *testing.T) {
	r := newRig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "/of/the/user")
	row := r.launched(r.shell())
	if row.Harness != store.HarnessShell || row.PermissionMode != "" || row.ConversationID != "" || row.ConfigDir != "" {
		t.Fatalf("%+v", row)
	}
	if got := r.typed(row, "pwd -P; echo $SESSIONBAY_SESSION_ID; echo $CLAUDE_CONFIG_DIR"); got != row.Cwd+"\n"+row.ID+"\n/of/the/user" {
		t.Fatalf("%q", got)
	}
	r.typed(row, "kept=yes")

	r.restart()
	r.reconcile()
	if now := r.row(row.ID); now.State != store.StateRunning || r.typed(row, "echo $kept") != "yes" {
		t.Fatalf("after a restart: %s", now.State)
	}
	// An agent that is run in it is the user's own.
	r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "CLAUDE_CONFIG_DIR= claude --session-id 7b0d6c1e-3a5f-4a37-9a50-0c2f7d9f1a11", "Enter")
	r.started(1)
	r.reconcile()
	if now := r.row(row.ID); now.ConversationID != "" {
		t.Errorf("the shell took the conversation %s", now.ConversationID)
	}

	r.killed(row.ID)
	if left := r.processes(); len(left) != 0 || r.hasTerminal(row) {
		t.Fatalf("left behind: %v", left)
	}
	if _, err := r.Resume(ctx, row.ID, "words"); !errors.Is(err, ErrInvalid) {
		t.Errorf("a prompt: %v", err)
	}
	if again := r.resumed(row.ID); r.typed(again, "pwd -P; echo [$kept]") != row.Cwd+"\n[]" {
		t.Error("not a fresh shell in the same folder")
	}
}

func TestTemporaryIsKeptWithTheSession(t *testing.T) {
	r := newRig(t)
	for _, on := range []bool{false, true} {
		row, err := newRow(LaunchRequest{Agent: r.cfg.Shell(), Cwd: r.dir, Temporary: on})
		if on != errors.Is(err, ErrInvalid) || row.Temporary {
			t.Errorf("shell, temporary %v: %+v %v", on, row, err)
		}
		row, err = newRow(LaunchRequest{Agent: AgentSpec{Name: "a", Harness: store.HarnessClaude}, Cwd: r.dir, Temporary: on})
		if err != nil || row.Temporary != on {
			t.Errorf("agent, temporary %v: %+v %v", on, row, err)
		}
	}
}

// A shell reacts to no request to end, so waiting for that would make every stop slow.
func TestAnIdleShellStopsAtOnce(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.shell())
	r.typed(row, "true")
	begun := time.Now()
	r.killed(row.ID)
	if took := time.Since(begun); took >= stopGrace {
		t.Errorf("took %s", took)
	}
}

func TestLeavingAShellEndsItsSession(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.shell())
	r.typed(row, "true")
	r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "exit 3", "Enter")
	waitFor(t, "the end of the terminal", func() bool { return !r.hasTerminal(row) })
	r.reconcile()
	if now := r.row(row.ID); now.State != store.StateDead {
		t.Errorf("state %s", now.State)
	}
	if crashed, err := r.store.CrashedSessions(ctx); err != nil || len(crashed) != 0 {
		t.Errorf("crashed: %+v %v", crashed, err)
	}
}

func TestAShellTakesNothingOfAnAgent(t *testing.T) {
	r := newRig(t)
	for name, change := range map[string]func(*LaunchRequest){
		"prompt":      func(q *LaunchRequest) { q.Prompt = "x" },
		"model":       func(q *LaunchRequest) { q.Model = "x" },
		"permissions": func(q *LaunchRequest) { q.PermissionMode = store.PermissionAsk },
		"temporary":   func(q *LaunchRequest) { q.Temporary = true },
		"no program":  func(q *LaunchRequest) { q.Agent.Command = []string{"no-such-shell"} },
	} {
		req := r.shell()
		change(&req)
		if row, err := r.Launch(ctx, req); !errors.Is(err, ErrInvalid) || row.ID != "" {
			t.Errorf("%s: %+v %v", name, row, err)
		}
	}
}
