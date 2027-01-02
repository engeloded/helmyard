//go:build realagents && linux

// These tests run the real claude and codex programs and so cost model turns: two for each
// of the four cases of TestRealAgents, one for each agent in TestRealAgentsFolders, one in
// TestRealAgentsNumberedChoice, four in TestRealAgentsLongMessageInALowWindow and two in
// TestRealAgentsEditALongMessageInALowWindow. They never run by default. Run them with a clean
// environment, so that no agent reports to anything that variables of the calling shell point at:
//
//	go test -c -tags realagents -o /tmp/hy-real.test ./internal/supervisor
//	env -i HOME="$HOME" PATH="$PATH" TERM=xterm-256color /tmp/hy-real.test -test.v -test.run TestRealAgents
//
// SESSIONBAY_REAL_CODEX_MODEL sets the Codex model; without it Codex uses its default. The
// agents keep their conversations in the user's home, as they always do.
package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

const (
	firstPrompt  = "reply with the single word ok"
	recallPrompt = "which single word did you reply with before? reply with only that word"
	replyWait    = 2 * time.Minute
)

// wrapperScript stays as the parent of the agent, as a router or a launcher script does.
const wrapperScript = "#!/bin/sh\n\"$@\"\nstatus=$?\nexit $status\n"

func cleanEnvironment(t *testing.T) {
	t.Helper()
	// Only these may be set: anything else could point an agent at a system that is in use.
	allowed := []string{"HOME", "PATH", "TERM", "LANG", "USER", "SHELL", "SESSIONBAY_REAL_CODEX_MODEL"}
	for _, kv := range os.Environ() {
		if key, _, _ := strings.Cut(kv, "="); !slices.Contains(allowed, key) {
			t.Fatalf("%s is set: run this with a clean environment, as the file's comment says", key)
		}
	}
}

func TestRealAgents(t *testing.T) {
	cleanEnvironment(t)
	for _, kind := range []store.Harness{store.HarnessClaude, store.HarnessCodex} {
		for _, wrapped := range []bool{false, true} {
			name := string(kind) + map[bool]string{false: "/direct", true: "/wrapper"}[wrapped]
			t.Run(name, func(t *testing.T) { realScenario(t, kind, wrapped) })
		}
	}
}

// realRig is a rig whose agent is a real program.
type realRig struct {
	*rig
	work string
	spec AgentSpec
}

func newRealRig(t *testing.T, kind store.Harness, wrapped bool) (*realRig, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "hyreal")
	if err != nil {
		t.Fatal(err)
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	// Sessions are asked for in "work", a link, and the folder's name has characters that
	// Claude replaces in its own.
	r := &realRig{rig: &rig{t: t, dir: dir, agents: map[string]AgentSpec{}}, work: filepath.Join(dir, "wörk_dir")}
	t.Cleanup(r.cleanReal)
	if err := os.Mkdir(r.work, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(r.work, filepath.Join(dir, "work")); err != nil {
		t.Fatal(err)
	}
	// The options keep the user's own hooks and background work out of the test, for this
	// run only.
	command, model := []string{"claude", "--setting-sources", "project,local", "--strict-mcp-config"}, "haiku"
	if kind == store.HarnessCodex {
		command = []string{"codex", "--disable", "hooks", "--disable", "memories",
			"-c", "check_for_update_on_startup=false", "-c", `model_reasoning_effort="low"`,
			"-c", fmt.Sprintf(`projects={%q={trust_level="trusted"}}`, r.work)}
		model = os.Getenv("SESSIONBAY_REAL_CODEX_MODEL")
	}
	if wrapped {
		script := filepath.Join(dir, "wrapper")
		if err := os.WriteFile(script, []byte(wrapperScript), 0o700); err != nil {
			t.Fatal(err)
		}
		command = append([]string{script}, command...)
	}
	r.spec = AgentSpec{Name: "real", Harness: kind, Command: command}
	r.agents["real"] = r.spec // for request
	server, err := tmux.New(tmux.Options{Dir: filepath.Join(dir, "run"), NoSystemd: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.store, err = store.Open(filepath.Join(dir, "data", "ledger.db")); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	r.Supervisor, err = New(Config{
		Store: r.store, Tmux: server, DataDir: filepath.Join(dir, "data"), Home: home,
		SessionPath: os.Getenv("PATH"), Env: map[string]string{rigEnv: dir},
		Resolve: func(context.Context, string) (AgentSpec, error) { return r.spec, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, model
}

func (r *realRig) cleanReal() {
	if r.Supervisor != nil {
		rows, err := r.store.ListSessions(store.Filter{States: []store.State{store.StateRunning, store.StatePending, store.StateStopping}}, 0, 0)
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
	if err := procfs.End(ctx, 3*time.Second, r.strays); err != nil {
		r.t.Error(err)
	}
	_ = os.RemoveAll(r.dir)
}

// strays are the processes that belong to the rig: those with its mark and, since an agent
// can start helpers without its environment, those that work in its folder.
func (r *realRig) strays() ([]procfs.Process, error) {
	out, err := procfs.WithEnv(rigEnv, r.dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		if cwd, err := os.Readlink("/proc/" + entry.Name() + "/cwd"); err != nil || cwd != r.work {
			continue
		}
		stat, err := procfs.ReadStat(pid)
		if err == nil && !stat.Ended && !slices.Contains(out, stat.Process) {
			out = append(out, stat.Process)
		}
	}
	return out, nil
}

func describe(all []procfs.Process) string {
	var names []string
	for _, p := range all {
		name, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", p.PID))
		names = append(names, fmt.Sprintf("%d:%s", p.PID, bytes.TrimSpace(name)))
	}
	return strings.Join(names, " ")
}

func (r *realRig) screen(row store.Session) string {
	out, _ := exec.Command("tmux", "-u", "-S", r.cfg.Tmux.Socket(), "capture-pane", "-p", "-J", "-S", "-200", "-t", "="+row.TmuxSession+":").Output()
	return strings.TrimSpace(string(out))
}

// await polls, answers a question about trust in the folder, and shows the screen when it
// gives up.
func (r *realRig) await(row store.Session, what string, ok func() bool) {
	r.t.Helper()
	answered := false
	for deadline := time.Now().Add(replyWait); !ok(); time.Sleep(500 * time.Millisecond) {
		shown := r.screen(row)
		if !answered && (strings.Contains(shown, "trust this folder") || strings.Contains(shown, "Do you trust")) {
			r.t.Log("answering the folder trust question")
			r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "Enter")
			answered = true
		}
		if time.Now().After(deadline) || strings.Contains(shown, "[sessionbay] The agent ended") {
			r.t.Fatalf("gave up: %s\nscreen:\n%s", what, shown)
		}
	}
}

// reply is the last answer in the conversation, "" while a turn runs.
func (r *realRig) reply(row store.Session) (text string, size int64) {
	r.t.Helper()
	path, err := harness.Transcript(row.Harness, r.configDir(row), row.ConversationID)
	if err != nil {
		r.t.Fatal(err)
	}
	if path == "" {
		return "", 0
	}
	if _, ended, err := harness.TurnEnd(path); err != nil || !ended {
		return "", 0
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	for line := range bytes.Lines(raw) {
		var l struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			Payload struct {
				Type             string `json:"type"`
				LastAgentMessage string `json:"last_agent_message"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &l) != nil {
			continue
		}
		var parts []struct {
			Type, Text string
		}
		if l.Type == "assistant" && json.Unmarshal(l.Message.Content, &parts) == nil {
			for _, part := range parts {
				if part.Type == "text" {
					text = part.Text
				}
			}
		}
		if l.Payload.Type == "task_complete" {
			text = l.Payload.LastAgentMessage
		}
	}
	return text, int64(len(raw))
}

func saysOK(text string) bool {
	return strings.Trim(strings.ToLower(strings.TrimSpace(text)), ".!\"'`*") == "ok"
}

// ready waits for the agent to show its empty input box.
func (r *realRig) ready(row store.Session) {
	r.t.Helper()
	r.await(row, "the input box", func() bool {
		_, terminal, err := r.terminalOf(ctx, row.ID)
		if err != nil {
			return false
		}
		pane, ok := terminal.AgentPane()
		if !ok {
			return false
		}
		view, err := r.cfg.Tmux.View(ctx, pane)
		return err == nil && harness.ComposerEmpty == harness.ReadComposer(view)
	})
}

// running returns the processes below the agent's pane, and checks that a wrapper is there
// with the agent as its child.
func (r *realRig) running(row store.Session, wrapped bool) []procfs.Process {
	r.t.Helper()
	_, terminal, err := r.terminalOf(ctx, row.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	pane, ok := terminal.AgentPane()
	if !ok {
		r.t.Fatal("no agent pane")
	}
	tree, err := procfs.Tree(pane.PID)
	if err != nil {
		r.t.Fatal(err)
	}
	found := false
	for _, p := range tree {
		line, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", p.PID))
		args := strings.Split(string(line), "\x00")
		found = found || len(args) > 1 && args[0] == "/bin/sh" && args[1] == r.spec.Command[0]
	}
	if found != wrapped {
		r.t.Fatalf("wrapper in the tree: %v, want %v: %s", found, wrapped, describe(tree))
	}
	r.t.Logf("below the pane: %s", describe(tree))
	return tree
}

// gone checks that nothing of the session runs any more.
func (r *realRig) gone(before []procfs.Process) {
	r.t.Helper()
	var left []procfs.Process
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		alive, err := procfs.StillAlive(before)
		if err != nil {
			r.t.Fatal(err)
		}
		strays, err := r.strays()
		if err != nil {
			r.t.Fatal(err)
		}
		if left = append(alive, strays...); len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("processes left behind: %s", describe(left))
		}
	}
}

// sameConversation checks that the resumed agent is in the conversation it had, and that
// the guard against opening it twice sees that.
func (r *realRig) sameConversation(row store.Session, id string) {
	r.t.Helper()
	r.ready(row)
	r.reconcile()
	if now := r.row(row.ID); now.ConversationID != id || now.State != store.StateRunning {
		r.t.Fatalf("state %s, conversation %q, want %q", now.State, now.ConversationID, id)
	}
	// Codex shows its input box while the conversation is still being loaded.
	r.await(row, "the earlier messages", func() bool { return strings.Contains(r.screen(row), firstPrompt) })
	pid, err := harness.OpenIn(row.Harness, r.configDir(row), id)
	if err != nil || pid == 0 {
		r.t.Fatalf("the open conversation is not detected: pid %d, %v", pid, err)
	}
	again, err := r.Resume(ctx, row.ID, "")
	if err != nil || !again.AlreadyRunning {
		r.t.Fatalf("a second resume: %+v, %v", again, err)
	}
}

func realScenario(t *testing.T, kind store.Harness, wrapped bool) {
	r, model := newRealRig(t, kind, wrapped)
	req := r.request("real")
	req.Model, req.Prompt = model, firstPrompt
	row := r.launched(req)

	r.await(row, "the conversation's id and the reply", func() bool {
		r.reconcile()
		row = r.row(row.ID)
		if row.ConversationID == "" {
			return false
		}
		text, _ := r.reply(row)
		return saysOK(text)
	})
	id := row.ConversationID
	t.Logf("launched: conversation %s answered", id)

	before := r.running(row, wrapped)
	r.killed(row.ID)
	r.gone(before)
	row = r.resumed(row.ID)
	r.sameConversation(row, id)
	t.Log("PASS stop and resume")

	before = r.running(row, wrapped)
	r.tmux("kill-server")
	r.reconcile()
	if now := r.row(row.ID); now.State != store.StateDead {
		t.Fatalf("state after the tmux server was killed: %s", now.State)
	}
	r.gone(before)
	_, size := r.reply(row)
	result, err := r.Resume(ctx, row.ID, recallPrompt)
	if err != nil || result.AlreadyRunning || result.Session.State != store.StateRunning {
		t.Fatalf("%+v %v", result, err)
	}
	row = result.Session
	r.await(row, "the reply after the tmux server was killed", func() bool {
		text, now := r.reply(row)
		return now > size && saysOK(text)
	})
	r.sameConversation(row, id)
	before = r.running(row, wrapped)
	r.killed(row.ID)
	r.gone(before)
	t.Log("PASS tmux server killed, reconciled and resumed once")
}

// awaitOK waits until the ledger has the conversation and its first turn was answered.
func (r *realRig) awaitOK(row store.Session) store.Session {
	r.t.Helper()
	r.await(row, "the conversation's id and the reply", func() bool {
		r.reconcile()
		row = r.row(row.ID)
		text, _ := r.reply(row)
		return row.ConversationID != "" && saysOK(text)
	})
	if row.Cwd != r.work {
		r.t.Fatalf("the ledger has the folder %q, want %q", row.Cwd, r.work)
	}
	return row
}

func (r *realRig) transcript(row store.Session) string {
	r.t.Helper()
	path, err := harness.Transcript(row.Harness, r.configDir(row), row.ConversationID)
	if err != nil {
		r.t.Fatal(err)
	}
	return path
}

// One turn each: a Claude that was stopped before its first message is started again under
// its id, and both agents' files are found for a folder behind a link with an odd name.
func TestRealAgentsFolders(t *testing.T) {
	cleanEnvironment(t)
	t.Run("claude", func(t *testing.T) {
		r, model := newRealRig(t, store.HarnessClaude, false)
		req := r.request("real")
		req.Model = model
		row := r.launched(req)
		r.ready(row)
		t.Logf("before the first message the transcript is %q", r.transcript(row))
		id := row.ConversationID
		r.killed(row.ID)
		result, err := r.Resume(ctx, row.ID, firstPrompt)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("continued with %q", r.run(row.ID).Argv[1:])
		row = r.awaitOK(result.Session)
		t.Logf("Claude calls the folder %q", filepath.Base(filepath.Dir(r.transcript(row))))
		r.killed(row.ID)
		r.sameConversation(r.resumed(row.ID), id)
	})
	t.Run("codex", func(t *testing.T) {
		r, model := newRealRig(t, store.HarnessCodex, false)
		req := r.request("real")
		req.Model, req.Prompt = model, firstPrompt
		row := r.awaitOK(r.launched(req))
		id := row.ConversationID
		r.killed(row.ID)
		row = r.resumed(row.ID)
		r.sameConversation(row, id)
		// Whether the earlier transcript is closed decides if the move can be followed.
		r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "-l", "/new")
		time.Sleep(time.Second)
		r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "Enter")
		r.await(row, "the earlier transcript to be closed", func() bool {
			pid, err := harness.OpenIn(row.Harness, r.configDir(row), id)
			return err == nil && pid == 0
		})
	})
}

// One turn: a permission request of Claude has a line that takes text, where a digit is text too. A
// tap on another line is still an answer.
func TestRealAgentsNumberedChoice(t *testing.T) {
	cleanEnvironment(t)
	r, model := newRealRig(t, store.HarnessClaude, false)
	r.spec.Command = append(slices.Clone(r.spec.Command), "--permission-mode", "default")
	r.agents["real"] = r.spec
	req := r.request("real")
	req.Model, req.Prompt = model, "Run exactly this one Bash command and nothing else: gh pr view 1 --json state"
	row := r.launched(req)
	var got AgentScreen
	asks := func(line string) {
		t.Helper()
		r.await(row, line, func() bool {
			r.reconcile()
			var err error
			if got, err = r.AgentScreen(ctx, row.ID); err != nil {
				t.Fatal(err)
			}
			return strings.Contains(got.Text, line)
		})
	}
	press := func(key string) {
		t.Helper()
		if why, err := r.PressDialogKey(ctx, row.ID, key, Seen{Text: got.Text, Reading: got.Reading}); why != "" || err != nil {
			t.Fatalf("%s: %q, %v\n%s", key, why, err, r.screen(row))
		}
	}
	asks("❯ 1. Yes")
	press("Down")
	asks("❯ 2. Yes, and don’t ask again for: gh pr")
	press("1")
	if shown := r.screen(row); strings.Contains(shown, "Do you want to proceed?") {
		t.Fatalf("it still asks:\n%s", shown)
	}
	raw, err := os.ReadFile(r.transcript(r.row(row.ID)))
	if err != nil || strings.Contains(string(raw), "doesn't want to proceed") {
		t.Fatalf("it was not approved: %v", err)
	}
}

// Two turns for each way in which Claude draws: messages that are higher than its message box, while a small
// terminal has the session open and right after that was closed, which leaves the window small.
func TestRealAgentsLongMessageInALowWindow(t *testing.T) {
	cleanEnvironment(t)
	for name, full := range map[string]string{"full screen": "1", "inline": "0"} {
		t.Run(name, func(t *testing.T) { longMessages(t, full) })
	}
}

func longMessages(t *testing.T, full string) {
	r, model := newRealRig(t, store.HarnessClaude, false)
	r.spec.Env = map[string]string{"CLAUDE_CODE_NO_FLICKER": full}
	r.agents["real"] = r.spec
	r.cfg.Questions = func(string, time.Time) (bool, error) { return false, nil }
	req := r.request("real")
	req.Model, req.Prompt = model, ""
	row := r.launched(req)
	r.ready(row)
	const cols, rows = 45, 20
	terminal, err := r.cfg.Tmux.Attach(row.TmuxSession, cols, rows, false)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	go func() { _, _ = io.Copy(io.Discard, terminal) }()
	ask := func(format string) string {
		out, err := exec.Command("tmux", "-S", r.cfg.Tmux.Socket(), "display-message", "-p", "-t", "="+row.TmuxSession+":", format).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	size := func() string { return ask("#{window_width}x#{window_height}") }
	if got := ask("#{alternate_on}"); got != full {
		t.Fatalf("Claude draws a full screen: %s, want %s", got, full)
	}
	low := fmt.Sprintf("%dx%d", cols, rows-1) // tmux has a line of its own
	r.await(row, "the size of the terminal", func() bool { return size() == low })
	text := firstPrompt + " and take no notice of these made up words: " + words(620)
	send := func(what string) {
		t.Helper()
		sent, err := r.SendFromChat(ctx, row.ID, uuid.NewString(), UserMessage{Text: text})
		if err != nil || sent.Outcome != store.MessageDelivered {
			t.Fatalf("%s: %q %q, %v\n%s", what, sent.Outcome, sent.Reason, err, r.screen(row))
		}
	}
	send("with a terminal")
	r.await(row, "the size of the terminal again", func() bool { return size() == low })
	r.awaitOK(row)
	r.ready(row)
	if err := terminal.Close(); err != nil {
		t.Fatal(err)
	}
	if got := size(); got != low {
		t.Fatalf("the window has %s without its terminal", got)
	}
	send("after the terminal was closed")
	r.awaitOK(row)
}

// Two turns: a long message and the one that takes its place, while a small terminal has the session open.
func TestRealAgentsEditALongMessageInALowWindow(t *testing.T) {
	cleanEnvironment(t)
	r, model := newRealRig(t, store.HarnessClaude, false)
	r.cfg.Questions = func(string, time.Time) (bool, error) { return false, nil }
	req := r.request("real")
	req.Model, req.Prompt = model, ""
	row := r.launched(req)
	r.ready(row)
	terminal, err := r.cfg.Tmux.Attach(row.TmuxSession, 45, 20, false)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	go func() { _, _ = io.Copy(io.Discard, terminal) }()
	long := firstPrompt + " and take no notice of these made up words: " + words(620)
	if sent, err := r.SendFromChat(ctx, row.ID, uuid.NewString(), UserMessage{Text: long}); err != nil || sent.Outcome != store.MessageDelivered {
		t.Fatalf("%q %q, %v\n%s", sent.Outcome, sent.Reason, err, r.screen(row))
	}
	row = r.awaitOK(row)
	r.ready(row)
	page, err := chat.Latest(chat.File{ID: row.ConversationID, Path: r.transcript(row), Format: harness.TranscriptFormatClaude})
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(page.Entries, func(e chat.Entry) bool { return e.Kind == chat.KindUser && e.Text == long })
	if at < 0 {
		t.Fatal("the message is not in the conversation")
	}
	got, err := r.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{page.Conversation, page.Entries[at].ID}, UserMessage{Text: firstPrompt})
	if err != nil || !got.WentBack || got.Outcome != store.MessageDelivered {
		t.Fatalf("%+v, %v\n%s", got, err, r.screen(row))
	}
	r.awaitOK(row)
}
