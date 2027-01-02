package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// foreign writes a conversation that the app never started, in the folder cwd.
func (r *rig) foreign(h store.Harness, cwd string) string {
	r.t.Helper()
	id := uuid.NewString()
	path := filepath.Join(r.dir, ".claude", "projects", harness.ClaudeProject(cwd), id+".jsonl")
	text := fmt.Sprintf(`{"type":"ai-title","aiTitle":"The build"}`+"\n"+`{"type":"user","cwd":%q,"message":{"content":"fix it"}}`+"\n", cwd)
	if h == store.HarnessCodex {
		path = filepath.Join(r.dir, ".codex", "sessions", "2026", "01", "02", "rollout-1-"+id+".jsonl")
		text = fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"originator":"codex-tui","source":"cli","thread_source":"user"}}`+"\n"+
			`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":"fix it"}]}}}`+"\n", id, cwd)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
	return id
}

// processFile is where Claude notes what the process does.
func (r *rig) processFile(pid int) string {
	return filepath.Join(r.dir, ".claude", "sessions", itoa(pid)+".json")
}

// holdClaude makes this process one that has the conversation open.
func (r *rig) holdClaude(id string) {
	r.t.Helper()
	stat, err := procfs.ReadStat(os.Getpid())
	if err != nil {
		r.t.Fatal(err)
	}
	path := r.processFile(os.Getpid())
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, fmt.Appendf(nil, `{"sessionId":%q,"procStart":%q}`, id, harness.ClaudeStart(stat.Process)), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) work() string { return filepath.Join(r.dir, "work") }

func TestAForeignConversationBecomesASession(t *testing.T) {
	for name, option := range map[string]string{"plain-claude": "--resume", "plain-codex": "resume"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			agent := r.agents[name]
			id := r.foreign(agent.Harness, r.work())
			found, err := r.FindConversations(ctx, agent, "fix", 5)
			if err != nil || len(found.Items) != 1 || found.Items[0].ID != id || found.Items[0].OpenIn != 0 {
				t.Fatalf("%+v %v", found, err)
			}
			// The caller's folder and prompt are not used.
			result, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: agent, Cwd: "/", Prompt: "never sent"}, store.PermissionAsk)
			if err != nil || result.AlreadyRunning {
				t.Fatalf("%+v %v", result, err)
			}
			row, began := result.Session, r.started(1)
			if row.State != store.StateRunning || row.ConversationID != id || row.Cwd != r.work() || began.Cwd != r.work() || after(began.Args, option) != id || slices.Contains(began.Args, "never sent") {
				t.Fatalf("%+v\n%+v", row, began)
			}
			if agent.Harness == store.HarnessClaude && row.Label != "The build" {
				t.Errorf("label %q", row.Label)
			}
			// Once more is the same session, live and after its end.
			if again, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: agent}, store.PermissionAsk); err != nil || !again.AlreadyRunning || again.Session.ID != row.ID {
				t.Fatalf("%+v %v", again, err)
			}
			r.killed(row.ID)
			if again, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: agent}, store.PermissionAsk); err != nil || again.AlreadyRunning || again.Session.ID != row.ID {
				t.Fatalf("%+v %v", again, err)
			}
			r.started(2)
		})
	}
}

func TestAConversationIsOpenedOnce(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessClaude, r.work())
	sessions := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			result, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["plain-claude"]}, store.PermissionAsk)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				sessions[result.Session.ID] = true
			} else if !errors.Is(err, store.ErrConversationClaimed) && !errors.Is(err, ErrConversationOpen) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r.started(1)
	if len(sessions) != 1 || len(r.starts()) != 1 {
		t.Fatalf("%d sessions, %d starts", len(sessions), len(r.starts()))
	}
}

func TestAConversationThatIsOpenElsewhereIsRefused(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessClaude, r.work())
	r.holdClaude(id)
	codex := r.foreign(store.HarnessCodex, r.work())
	held, err := os.OpenFile(filepath.Join(r.dir, ".codex", "sessions", "2026", "01", "02", "rollout-1-"+codex+".jsonl"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	for name, id := range map[string]string{"plain-claude": id, "plain-codex": codex} {
		agent := r.agents[name]
		if found, err := r.FindConversations(ctx, agent, id, 5); err != nil || len(found.Items) != 1 || found.Items[0].OpenIn != os.Getpid() {
			t.Errorf("%s: %+v %v", name, found, err)
		}
		if _, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: agent}, store.PermissionAsk); !errors.Is(err, ErrConversationOpen) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if rows, err := r.store.ListSessions(store.Filter{}, 0, 0); err != nil || len(rows) != 0 {
		t.Errorf("%d sessions, %v", len(rows), err)
	}
}

func TestConversationsThatCannotGoOn(t *testing.T) {
	r := newRig(t)
	claude := LaunchRequest{Agent: r.agents["plain-claude"]}
	gone := r.foreign(store.HarnessClaude, filepath.Join(r.dir, "gone"))
	for name, id := range map[string]string{
		"its folder is gone": gone, "unknown": uuid.NewString(), "a path": "../../" + gone, "an option": "--help", "another spelling": strings.ToUpper(gone), "none": "",
	} {
		if _, err := r.ResumeConversation(ctx, id, claude, store.PermissionAsk); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.ResumeConversation(ctx, gone, LaunchRequest{Agent: AgentSpec{Name: "shell", Harness: store.HarnessShell}}, store.PermissionAsk); !errors.Is(err, ErrInvalid) {
		t.Errorf("a shell: %v", err)
	}
	over, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.FindConversations(over, r.agents["plain-claude"], "", 5); !errors.Is(err, context.Canceled) {
		t.Errorf("a caller that left: %v", err)
	}
	if len(r.starts()) != 0 {
		t.Error("something was started")
	}
}

func TestAnotherAgentGoesOnInASessionOfItsOwn(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessClaude, r.work())
	first, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["plain-claude"]}, store.PermissionAsk)
	if err != nil {
		t.Fatal(err)
	}
	r.started(1)
	r.killed(first.Session.ID)
	second, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["routed-claude"]}, store.PermissionAsk)
	if err != nil || second.Session.ID == first.Session.ID || second.Session.Agent != "routed-claude" || second.Session.ConversationID != id {
		t.Fatalf("%+v %v", second, err)
	}
	r.started(2)
	// The first one cannot open it as well.
	if _, err := r.Resume(ctx, first.Session.ID, ""); err == nil {
		t.Error("the conversation was opened twice")
	}
}

func TestAnotherAgentTakesOverFromOneThatLeftItsTerminalOpen(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessClaude, r.work())
	first, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["plain-claude"]}, store.PermissionAsk)
	if err != nil {
		t.Fatal(err)
	}
	other := LaunchRequest{Agent: r.agents["routed-claude"]}
	began := r.started(1)
	// While its agent runs, the session is only opened.
	if got, err := r.ResumeConversation(ctx, id, other, store.PermissionAsk); err != nil || !got.AlreadyRunning || got.Session.ID != first.Session.ID {
		t.Fatalf("%+v %v", got, err)
	}
	r.endByItself(began, first.Session)
	second, err := r.ResumeConversation(ctx, id, other, store.PermissionAsk)
	if err != nil || second.AlreadyRunning || second.Session.ID == first.Session.ID || second.Session.Agent != "routed-claude" {
		t.Fatalf("%+v %v", second, err)
	}
	r.started(2)
	if old := r.row(first.Session.ID); old.State != store.StateDead || r.hasTerminal(old) {
		t.Errorf("the first session is left: %+v", old)
	}
}

func TestASessionThatCannotBeReplacedIsNotEnded(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessClaude, r.work())
	first, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["plain-claude"]}, store.PermissionAsk)
	if err != nil {
		t.Fatal(err)
	}
	r.endByItself(r.started(1), first.Session)
	r.holdClaude(id)
	if _, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["routed-claude"]}, store.PermissionAsk); !errors.Is(err, ErrConversationOpen) {
		t.Fatal(err)
	}
	missing := AgentSpec{Name: "missing", Harness: store.HarnessClaude, Command: []string{"no-such-program"}}
	if err := os.Remove(r.processFile(os.Getpid())); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: missing}, store.PermissionAsk); err == nil {
		t.Fatal("a missing program was started")
	}
	if old := r.row(first.Session.ID); old.State != store.StateRunning || !r.hasTerminal(old) {
		t.Errorf("its terminal was ended: %+v", old)
	}
}

func TestASessionKeepsItsPermissionMode(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessClaude, r.work())
	req := LaunchRequest{Agent: r.agents["plain-claude"], PermissionMode: store.PermissionYolo}
	first, err := r.ResumeConversation(ctx, id, req, store.PermissionAsk)
	if err != nil {
		t.Fatal(err)
	}
	r.started(1)
	r.killed(first.Session.ID)
	req.PermissionMode = store.PermissionAsk
	if got, err := r.ResumeConversation(ctx, id, req, store.PermissionAsk); !errors.Is(err, ErrKeepsMode) {
		t.Fatalf("asked for %s and got %s", req.PermissionMode, got.Session.PermissionMode)
	}
	if len(r.starts()) != 1 {
		t.Error("it was started")
	}
	for name, keeps := range map[string]bool{"plain-claude": true, "routed-claude": false} {
		if found, err := r.FindConversations(ctx, r.agents[name], id, 5); err != nil || len(found.Items) != 1 || found.Items[0].Keeps != keeps || found.Items[0].Live {
			t.Errorf("%s: %+v %v", name, found, err)
		}
	}
	req.PermissionMode = ""
	if got, err := r.ResumeConversation(ctx, id, req, store.PermissionAsk); err != nil || got.Session.PermissionMode != store.PermissionYolo {
		t.Errorf("without a choice: %+v %v", got, err)
	}
}

func TestASessionGoesOnWithAChosenModel(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessClaude, r.work())
	req := LaunchRequest{Agent: r.agents["plain-claude"], Model: "first", KeptModel: ""}
	for i, c := range []struct{ kept, want string }{{"", "first"}, {"second", "second"}, {"", "second"}} {
		req.KeptModel = c.kept
		got, err := r.ResumeConversation(ctx, id, req, store.PermissionAsk)
		if err != nil || r.row(got.Session.ID).Model != c.want {
			t.Fatalf("%d: %+v %v", i, got, err)
		}
		if args := r.started(i + 1).Args; !slices.Contains(args, c.want) {
			t.Errorf("%d: started with %v", i, args)
		}
		r.killed(got.Session.ID)
	}
	req.KeptModel = "--bad"
	if _, err := r.ResumeConversation(ctx, id, req, store.PermissionAsk); err == nil || len(r.starts()) != 3 {
		t.Errorf("an option was taken for a model: %v", err)
	}
}

func TestAListToleratesAProcessThatCannotBeRead(t *testing.T) {
	r := newRig(t)
	open, id := r.foreign(store.HarnessClaude, r.work()), r.foreign(store.HarnessClaude, r.work())
	r.holdClaude(open)
	// The parent runs, so nothing says that this file is an old one.
	if err := os.WriteFile(r.processFile(os.Getppid()), []byte(`{"sess`), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err := r.FindConversations(ctx, r.agents["plain-claude"], "", 5)
	if err != nil || len(found.Items) != 2 {
		t.Fatalf("%+v %v", found, err)
	}
	for _, c := range found.Items {
		if (c.OpenIn != 0) != (c.ID == open) {
			t.Errorf("%s is open in %d", c.ID, c.OpenIn)
		}
	}
	if _, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["plain-claude"]}, store.PermissionAsk); err == nil {
		t.Error("resumed without knowing whether it is open")
	}
}
