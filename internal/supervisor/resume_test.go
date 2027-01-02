package supervisor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

func itoa(n int) string { return strconv.Itoa(n) }

func readScore(t *testing.T, pid int) int {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("only Linux can prefer a process when memory runs out")
	}
	raw, err := os.ReadFile(filepath.Join("/proc", itoa(pid), "oom_score_adj"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// endByItself ends the agent as if it had crashed, and waits for its exit record.
func (r *rig) endByItself(agent agentStart, row store.Session) {
	r.t.Helper()
	if err := syscall.Kill(agent.PID, syscall.SIGTERM); err != nil {
		r.t.Fatal(err)
	}
	waitFor(r.t, "the exit record", func() bool { _, ended, err := r.readExit(r.run(row.ID).ID); return err == nil && ended })
}

// resumeAtOnce lets several callers resume the session at the same time.
func (r *rig) resumeAtOnce(id string) (started int) {
	r.t.Helper()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			result, err := r.Resume(ctx, id, "")
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				r.t.Error(err)
			} else if !result.AlreadyRunning {
				started++
			}
		})
	}
	wg.Wait()
	return started
}

func TestResumeOfARunningSessionStartsNothing(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.restart() // also for a daemon that did not start it
	result, err := r.Resume(ctx, row.ID, "ignored")
	if err != nil || !result.AlreadyRunning || result.Session.ID != row.ID {
		t.Fatalf("%+v %v", result, err)
	}
	if n := len(r.starts()); n != 1 {
		t.Fatalf("%d agents were started", n)
	}
}

func TestResumeAfterTheTmuxServerWasKilled(t *testing.T) {
	for _, name := range []string{"plain-claude", "routed-codex"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			spec := r.agents[name]
			spec.Env = map[string]string{stubbornEnv: "1"} // it outlives its terminal
			r.agents[name] = spec
			row := r.launched(r.request(name))
			first := r.started(1)
			waitFor(t, "the conversation", func() bool { r.reconcile(); return r.row(row.ID).ConversationID != "" })
			r.tmux("kill-server")
			if err := r.CheckTerminal(ctx, row.ID); !errors.Is(err, ErrNoTerminal) {
				t.Fatalf("got %v", err)
			}
			if n := r.resumeAtOnce(row.ID); n != 1 {
				t.Fatalf("%d callers started it", n)
			}
			second := r.started(2)
			if second.Conversation != first.Conversation || alive(first.PID) || !alive(second.PID) {
				t.Fatalf("first %+v\nsecond %+v", first, second)
			}
			if runs, err := r.store.ListRuns(row.ID); err != nil || len(runs) != 2 {
				t.Fatalf("%d runs, %v", len(runs), err)
			}
		})
	}
}

func TestReconcileSeesThatTheServerIsGone(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.tmux("kill-server")
	r.reconcile()
	if got := r.row(row.ID); got.State != store.StateDead {
		t.Fatalf("state %s", got.State)
	}
	r.reconcile()
	r.resumed(row.ID)
	r.started(2)
}

func TestAnEndedAgentIsResumedInANewTerminal(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("routed-claude"))
	agent := r.started(1)
	r.endByItself(agent, row)
	r.reconcile()
	if got := r.row(row.ID); got.State != store.StateRunning {
		t.Fatalf("its last screen is gone: state %s", got.State)
	}
	if text, err := r.TerminalText(ctx, row.ID, false); err != nil || !strings.Contains(text.Text, "The agent ended with status 1.") {
		t.Fatalf("%q %v", text.Text, err)
	}
	events, err := r.store.ListEvents(row.ID)
	if err != nil || len(events) != 1 || events[0].Kind != store.EventAgentExit || *events[0].ExitCode != 1 {
		t.Fatalf("%+v %v", events, err)
	}
	if n := r.resumeAtOnce(row.ID); n != 1 {
		t.Fatalf("%d callers started it", n)
	}
	if again := r.started(2); again.Conversation != agent.Conversation {
		t.Fatalf("%+v", again)
	}
}

func TestAConversationOpenElsewhereIsNotResumed(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.killed(row.ID)
	stat, err := procfs.ReadStat(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(r.dir, ".claude", "sessions", itoa(os.Getpid())+".json")
	if err := os.WriteFile(file, fmt.Appendf(nil, `{"sessionId":%q,"procStart":%q}`, row.ConversationID, harness.ClaudeStart(stat.Process)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Resume(ctx, row.ID, ""); !errors.Is(err, ErrConversationOpen) {
		t.Fatalf("got %v", err)
	}
	if got := r.row(row.ID); got.State != store.StateDead {
		t.Fatalf("state %s", got.State)
	}
}

func TestResumeRefusals(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	r.started(1)
	r.killed(row.ID)
	good := r.agents["plain-claude"]
	refuse := func(what string) {
		t.Helper()
		result, err := r.Resume(ctx, row.ID, "")
		if err == nil || result.Session.State != store.StateDead {
			t.Errorf("%s: %+v, %v", what, result, err)
		}
	}
	delete(r.agents, "plain-claude")
	refuse("an agent that is not configured any more")
	changed := good
	changed.Harness = store.HarnessCodex
	r.agents["plain-claude"] = changed
	refuse("an agent of another harness")
	r.agents["plain-claude"] = good
	if err := os.Rename(row.Cwd, row.Cwd+"2"); err != nil {
		t.Fatal(err)
	}
	refuse("a missing folder")
	if _, err := r.Resume(ctx, "nobody", ""); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown session: %v", err)
	}
	if runs, err := r.store.ListRuns(row.ID); err != nil || len(runs) != 1 {
		t.Fatalf("a refused resume left a run: %d, %v", len(runs), err)
	}
}

func TestResumeNeedsAConversation(t *testing.T) {
	r := newRig(t)
	silent := AgentSpec{Name: "silent", Harness: store.HarnessCodex, Command: []string{"sleep", "3003", "||"}}
	r.agents["silent"] = silent
	req := r.request("silent")
	row := r.launched(req) // it fails at once, without a conversation
	waitFor(t, "its end", func() bool { ended, err := r.AgentEnded(row.ID); return err == nil && ended })
	if _, err := r.Resume(ctx, row.ID, ""); !errors.Is(err, ErrNoConversation) {
		t.Fatalf("got %v", err)
	}
	if !r.hasTerminal(row) {
		t.Fatal("the terminal that tells why it failed was closed")
	}
}

// An agent can be told to keep its files elsewhere, by its own settings or the daemon's. The
// session finds them there, also after the setting changed.
func TestAnAgentWithAnotherFolderForItsFiles(t *testing.T) {
	for _, name := range []string{"plain-claude", "routed-codex"} {
		for _, from := range []string{"agent", "process"} {
			t.Run(name+"/"+from, func(t *testing.T) {
				r := newRig(t)
				plain := r.agents[name]
				key, dir := harness.ConfigDirEnv(plain.Harness), filepath.Join(r.dir, "elsewhere")
				if from == "agent" {
					t.Setenv(key, "/not/this/one")
					spec := plain
					spec.Env = map[string]string{key: dir}
					r.agents[name] = spec
				} else {
					t.Setenv(key, dir)
					r.restart()
				}
				row := r.launched(r.request(name))
				first := r.started(1)
				waitFor(t, "the conversation", func() bool { r.reconcile(); return r.row(row.ID).ConversationID != "" })
				if pid, err := harness.OpenIn(row.Harness, dir, first.Conversation); err != nil || pid != first.PID {
					t.Fatalf("open in %d, want %d: %v", pid, first.PID, err)
				}
				r.killed(row.ID)
				r.agents[name] = plain
				t.Setenv(key, "")
				r.restart()
				r.resumed(row.ID)
				if second := r.started(2); second.Conversation != first.Conversation || second.ConfigDir != dir {
					t.Fatalf("%+v", second)
				}
			})
		}
	}
	r := newRig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "relative")
	r.restart()
	if _, err := r.Launch(ctx, r.request("plain-claude")); err == nil {
		t.Fatal("accepted a folder that depends on where the agent runs")
	}
}

// The login profile has its say in the pane, after the daemon's environment. The ledger must
// know the folder it names, and a session that began in another one must stay there.
func TestTheLoginProfileNamesTheFolder(t *testing.T) {
	for _, name := range []string{"plain-claude", "routed-codex"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			key, dir := harness.ConfigDirEnv(r.agents[name].Harness), filepath.Join(r.dir, "of the profile")
			req := r.request(name)
			req.Prompt = "begin"
			profile := filepath.Join(r.dir, ".bash_profile")
			known := func(row store.Session, agent agentStart, dir string) {
				t.Helper()
				waitFor(t, "the conversation", func() bool { r.reconcile(); return r.row(row.ID).ConversationID != "" })
				if agent.ConfigDir != dir || r.row(row.ID).ConfigDir != dir || r.row(row.ID).ConversationID != agent.Conversation {
					t.Fatalf("the agent is in %+v, the ledger has %+v", agent, r.row(row.ID))
				}
			}
			usual := r.launched(req)
			known(usual, r.started(1), "")
			r.killed(usual.ID)

			if err := os.WriteFile(profile, fmt.Appendf(nil, "echo hello\nexport %s='%s'\n", key, dir), 0o600); err != nil {
				t.Fatal(err)
			}
			r.restart()
			moved := r.launched(req)
			known(moved, r.started(2), dir)
			r.killed(moved.ID)
			r.resumed(usual.ID)
			known(usual, r.started(3), "")
			if err := os.Remove(profile); err != nil {
				t.Fatal(err)
			}
			r.restart()
			r.resumed(moved.ID)
			known(moved, r.started(4), dir)
		})
	}
}

func TestAProjectFolderBehindALink(t *testing.T) {
	for _, name := range []string{"plain-claude", "plain-codex"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			req := r.request(name)
			real := req.Cwd
			req.Cwd, req.Prompt = filepath.Join(r.dir, "link"), "begin"
			if err := os.Symlink(real, req.Cwd); err != nil {
				t.Fatal(err)
			}
			row := r.launched(req)
			agent := r.started(1)
			r.reconcile()
			if row = r.row(row.ID); row.Cwd != real || agent.Cwd != real || row.ConversationID != agent.Conversation {
				t.Fatalf("%+v\n%+v", row, agent)
			}
			r.killed(row.ID)
			r.resumed(row.ID)
			if again := r.started(2); again.Conversation != agent.Conversation || again.Cwd != real {
				t.Fatalf("%+v", again)
			}
		})
	}
}

// Claude writes nothing before the first message, and does not resume what it has not written.
func TestAClaudeWithoutATranscriptBeginsAgainUnderItsID(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	first := r.started(1)
	r.killed(row.ID)
	result, err := r.Resume(ctx, row.ID, "now")
	if err != nil {
		t.Fatal(err)
	}
	second := r.started(2)
	if second.Conversation != first.Conversation || after(second.Args, "--session-id") != row.ConversationID || result.Session.ConversationID != row.ConversationID {
		t.Fatalf("%+v", second)
	}
	r.killed(row.ID)
	r.resumed(row.ID)
	if third := r.started(3); after(third.Args, "--resume") != row.ConversationID {
		t.Fatalf("%+v", third)
	}
}

func TestACodexThatMovesToANewConversation(t *testing.T) {
	r := newRig(t)
	req := r.request("routed-codex")
	req.Prompt = "begin"
	row := r.launched(req)
	first := r.started(1)
	waitFor(t, "the conversation", func() bool { r.reconcile(); return r.row(row.ID).ConversationID == first.Conversation })
	r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "/new", "Enter")
	waitFor(t, "the new conversation", func() bool { r.reconcile(); return r.row(row.ID).ConversationID != first.Conversation })
	now := r.row(row.ID).ConversationID
	r.killed(row.ID)
	r.resumed(row.ID)
	if again := r.started(2); again.Conversation != now {
		t.Fatalf("resumed %s, not %s", again.Conversation, now)
	}
}
