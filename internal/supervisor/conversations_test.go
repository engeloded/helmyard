package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestConversationOfASession(t *testing.T) {
	k := newTalk(t)
	first, second := k.row.ConversationID, "66666666-7777-4888-8999-000000000000"
	check := func(what, want string) {
		t.Helper()
		file, err := k.Conversation(ctx, k.row.ID)
		var none chat.NoConversation
		if want == "" && !errors.As(err, &none) || want != "" && (err != nil || file.ID != want || filepath.Base(file.Path) != want+".jsonl" || file.Format != harness.TranscriptFormatClaude) {
			t.Fatalf("%s: %+v, %v; want %q", what, file, err, want)
		}
	}
	check("the first", first)
	k.in(t, "", "", time.Time{})
	check("the agent does not say where it is", "")
	k.in(t, second, "", time.Time{})
	check("after /clear, before the first message", "")
	next := filepath.Join(filepath.Dir(k.path), second+".jsonl")
	if err := os.WriteFile(next, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("after /clear", second)
	k.ends(t)
	check("only a shell is left", first)
	if err := os.Remove(k.exitFile(k.run(k.row.ID).ID)); err != nil { // it runs after all
		t.Fatal(err)
	}
	k.killed(k.row.ID)
	check("an ended session, whose last conversation the ledger learned", second)
	if err := os.Remove(next); err != nil {
		t.Fatal(err)
	}
	check("a conversation that was removed", "")
	if _, err := k.Conversation(ctx, "nobody"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("no such session: %v", err)
	}
}

func TestConversationOfACodex(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-codex"))
	id := r.started(1).Conversation
	file, err := r.Conversation(ctx, row.ID)
	if err != nil || file.ID != id || file.Format != harness.TranscriptFormatCodex {
		t.Fatalf("%+v %v, want %s", file, err, id)
	}
}

// A Codex names its conversation at the first message, which can come long after its start.
func TestAConversationThatBeginsLaterIsLearned(t *testing.T) {
	r := newRig(t)
	begins := filepath.Join(r.dir, "begins")
	req := r.request("plain-codex")
	req.Agent.Env = map[string]string{untilEnv: begins}
	row := r.launched(req)
	learn := func(want string) {
		t.Helper()
		if err := r.LearnConversations(ctx); err != nil {
			t.Fatal(err)
		}
		if got := r.row(row.ID).ConversationID; got != want {
			t.Fatalf("the conversation is %q, want %q", got, want)
		}
	}
	learn("")
	if err := os.WriteFile(begins, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	learn(r.started(1).Conversation)
}

// A subagent lives in the program that started it. What was running before the last start of the
// program, or when it ended, does not run any more.
func TestSubagentsEndWithTheirProgram(t *testing.T) {
	k := newTalk(t)
	check := func(what string, called time.Time, want chat.SubagentState) {
		t.Helper()
		k.write(t, `{"type":"assistant","timestamp":"`+called.UTC().Format(time.RFC3339)+`","message":{"content":[{"type":"tool_use","id":"call1","name":"Agent","input":{"description":"Read"}}]}}`+"\n")
		k.subagents = chat.Subagents{} // it remembers what it read
		list, err := k.Subagents(ctx, k.row.ID, chat.File{ID: k.row.ConversationID, Path: k.path, Format: harness.TranscriptFormatClaude})
		if err != nil || len(list) != 1 || list[0].State != want {
			t.Errorf("%s: %+v, %v; want %s", what, list, err, want)
		}
	}
	later, before := time.Now().Add(time.Minute), time.Now().Add(-time.Hour)
	check("started by this program", later, chat.SubagentRunning)
	check("the session was resumed since", before, chat.SubagentLeft)
	k.ends(t)
	check("only a shell is left", later, chat.SubagentLeft)
	k.fresh(t)
	k.killed(k.row.ID)
	check("the session has ended", later, chat.SubagentLeft)
}

// What a command goes on writing after its session ended is not looked for.
func TestRunningEndsWithTheSession(t *testing.T) {
	k := newTalk(t)
	k.killed(k.row.ID)
	list, err := k.Running(ctx, k.row.ID, chat.File{ID: k.row.ConversationID, Path: k.path, Format: harness.TranscriptFormatClaude}, true)
	if err != nil || list != nil {
		t.Errorf("%+v, %v", list, err)
	}
}

func TestLastWritten(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	open := func(id string, ago time.Duration) conversation {
		path := filepath.Join(dir, id)
		if err := errors.Join(os.WriteFile(path, nil, 0o600), os.Chtimes(path, now, now.Add(-ago))); err != nil {
			t.Fatal(err)
		}
		return conversation{id: id, path: path}
	}
	before, after := open("before", time.Hour), open("after", time.Minute)
	for _, talks := range [][]conversation{{after}, {before, after}, {after, before}} {
		if got, err := lastWritten(talks); err != nil || got.id != "after" {
			t.Errorf("last of %v = %v, %v", talks, got, err)
		}
	}
	if _, err := lastWritten([]conversation{after, {id: "gone", path: filepath.Join(dir, "gone")}}); err == nil {
		t.Error("a conversation that cannot be read is no answer")
	}
}
