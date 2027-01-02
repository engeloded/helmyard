package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

var dayOne = time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

// agentTalk writes a conversation and those of its subagents.
type agentTalk struct {
	t    *testing.T
	root File
	at   time.Time
	list Subagents
}

func (a *agentTalk) write(path string, lines ...map[string]any) {
	a.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		a.t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		a.t.Fatal(err)
	}
	defer f.Close()
	for _, line := range lines {
		a.at = a.at.Add(time.Second)
		line["timestamp"] = a.at.Format(time.RFC3339Nano)
		if err := json.NewEncoder(f).Encode(line); err != nil {
			a.t.Fatal(err)
		}
	}
	if err := os.Chtimes(path, a.at, a.at); err != nil {
		a.t.Fatal(err)
	}
}

// shows compares the list, as "title state id" with two spaces before one of a subagent.
func (a *agentTalk) shows(what string, want ...string) {
	a.t.Helper()
	a.showsSince(what, dayOne, want...)
}

func (a *agentTalk) showsSince(what string, alive time.Time, want ...string) {
	a.t.Helper()
	list, err := a.list.List(a.root, alive)
	if err != nil {
		a.t.Fatal(err)
	}
	var got []string
	for _, s := range list {
		got = append(got, strings.TrimRight(fmt.Sprintf("%s%s %s %s", strings.Repeat("  ", s.Depth), s.Title, s.State, s.ID), " "))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		a.t.Errorf("%s:\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

type claudeTalk struct{ agentTalk }

func newClaudeTalk(t *testing.T) *claudeTalk {
	return &claudeTalk{agentTalk{t: t, at: dayOne, root: File{ID: "c1", Path: filepath.Join(t.TempDir(), "c1.jsonl"), Format: runtime.TranscriptFormatClaude}}}
}

func (c *claudeTalk) of(id string) string {
	if id == "" {
		return c.root.Path
	}
	return filepath.Join(claudeAgents(c.root), "agent-"+id+".jsonl")
}

func claudeSays(kind string, content any, more map[string]any) map[string]any {
	line := map[string]any{"type": kind, "message": map[string]any{"content": content}}
	for k, v := range more {
		line[k] = v
	}
	return line
}

// starts has the agent `by`, "" for the main one, call another.
func (c *claudeTalk) starts(by, call, title string) {
	c.write(c.of(by), claudeSays("assistant", []any{map[string]any{"type": "tool_use", "id": call, "name": "Agent", "input": map[string]any{"description": title}}}, map[string]any{"isSidechain": by != ""}))
}

func (c *claudeTalk) returns(by, call string, outcome map[string]any) {
	c.write(c.of(by), claudeSays("user", []any{map[string]any{"type": "tool_result", "tool_use_id": call, "content": "ok"}}, map[string]any{"isSidechain": by != "", "toolUseResult": outcome}))
}

func (c *claudeTalk) user(text string) { c.write(c.root.Path, claudeSays("user", text, nil)) }

func (c *claudeTalk) news(id, call, status string) {
	c.user("<task-notification><task-id>" + id + "</task-id><tool-use-id>" + call + "</tool-use-id><status>" + status + "</status></task-notification>")
}

func (c *claudeTalk) meta(id string, meta map[string]any) {
	c.t.Helper()
	raw, err := json.Marshal(meta)
	if err != nil {
		c.t.Fatal(err)
	}
	path := strings.TrimSuffix(c.of(id), ".jsonl") + ".meta.json"
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, raw, 0o600)); err != nil {
		c.t.Fatal(err)
	}
}

func (c *claudeTalk) works(id string) {
	c.write(c.of(id), claudeSays("user", "Look it up", map[string]any{"isSidechain": true}))
}

func TestSubagentsOfClaude(t *testing.T) {
	c := newClaudeTalk(t)
	c.user("Look at it")
	c.shows("none yet")

	c.starts("", "call1", "Read the docs")
	c.shows("just called", "Read the docs running")
	c.works("a1")
	c.meta("a1", map[string]any{"toolUseId": "call1"})
	c.shows("the main agent waits for it", "Read the docs running a1")

	c.starts("", "call2", "Run the tests")
	c.returns("", "call2", map[string]any{"agentId": "a2", "status": "async_launched"})
	c.works("a2")
	c.meta("a2", map[string]any{"toolUseId": "call2"})
	c.starts("a2", "call3", "Find the test")
	c.works("a3")
	c.meta("a3", map[string]any{"toolUseId": "call3", "parentAgentId": "a2", "spawnDepth": 2})
	c.shows("one in the background, with one of its own", "Read the docs running a1", "Run the tests running a2", "  Find the test running a3")

	c.returns("", "call1", map[string]any{"agentId": "a1", "status": "completed"})
	c.meta("a3", map[string]any{"toolUseId": "call3", "parentAgentId": "a2", "finished": true})
	c.shows("two are done", "Read the docs done a1", "Run the tests running a2", "  Find the test done a3")

	// The conversation of a subagent does not name the ones that it started.
	c.returns("a2", "call3", nil)
	c.shows("also by its starter's word", "Read the docs done a1", "Run the tests running a2", "  Find the test done a3")

	c.user("And now?")
	c.shows("after the next message", "Run the tests running a2")
	c.news("a2", "call2", "killed")
	c.shows("stopped", "Run the tests failed a2")

	c.user("Go on")
	c.shows("all is past")
	c.meta("a1", map[string]any{"toolUseId": "call1", "revivedAt": c.at.Format(time.RFC3339Nano)})
	c.shows("called again", "Read the docs running a1")
	c.showsSince("the session was started again since", c.at.Add(time.Hour), "Read the docs left a1")
	c.write(c.of("a1"), claudeSays("assistant", []any{map[string]any{"type": "text", "text": "More"}}, map[string]any{"isSidechain": true}))
	c.showsSince("the session has ended", time.Time{}, "Read the docs left a1")

	c.meta("a1", map[string]any{"toolUseId": "call1", "finished": true})
	c.meta("a2", map[string]any{"toolUseId": "call2", "revivedAt": c.at.Format(time.RFC3339Nano)})
	c.shows("the stopped one called again", "Run the tests running a2")
}

// One is listed while it or one below it works, and until the user's next message after that.
func TestWhenASubagentLeavesTheList(t *testing.T) {
	c := newClaudeTalk(t)
	c.user("Look at it")
	c.starts("", "call1", "Outer")
	c.works("a1")
	c.meta("a1", map[string]any{"toolUseId": "call1"})
	c.starts("a1", "call2", "Inner")
	c.works("a2")
	c.meta("a2", map[string]any{"toolUseId": "call2", "parentAgentId": "a1"})
	c.returns("", "call1", map[string]any{"agentId": "a1", "status": "completed"})
	c.user("And now?")
	c.shows("one below it works", "Outer done a1", "  Inner running a2")
	c.user("And now?")
	c.shows("still", "Outer done a1", "  Inner running a2")

	resumed := c.at.Add(time.Second)
	c.at = resumed.Add(time.Second)
	c.showsSince("the session was started again", resumed, "Outer done a1", "  Inner left a2")
	c.user("Go on")
	c.showsSince("and the user wrote", resumed)
	c.showsSince("and it ended again", time.Time{})
}

// The notes beside the subagents say who started whom. A subagent that goes on from a copy of
// another conversation has the calls of that one in its file, its own start among them.
func TestSubagentsBelowTheirOwnStarter(t *testing.T) {
	c := newClaudeTalk(t)
	c.user("Look at it")
	for _, a := range []struct{ by, id string }{{"", "a1"}, {"a1", "a2"}, {"", "a3"}} {
		c.starts(a.by, "call-"+a.id, a.id)
		c.works(a.id)
		c.meta(a.id, map[string]any{"toolUseId": "call-" + a.id, "parentAgentId": a.by})
	}
	c.starts("a3", "call-a3", "a3")
	c.starts("a3", "call-a2", "a2")
	c.shows("none stands below another one's starter", "a1 running a1", "  a2 running a2", "a3 running a3")
	if _, isRead := c.list.logs.seen[c.of("a3")]; isRead {
		t.Error("the file of one that started none was read")
	}
}

// The notes are written anew now and then, and can be missing for a while.
func TestSubagentsWithoutTheirNotes(t *testing.T) {
	c := newClaudeTalk(t)
	c.at = time.Now().Add(-time.Minute).UTC()
	c.user("Look at it")
	c.starts("", "call1", "Outer")
	c.works("a1")
	c.meta("a1", map[string]any{"toolUseId": "call1"})
	c.starts("a1", "call2", "Inner")
	c.works("a2")
	note := strings.TrimSuffix(c.of("a2"), ".jsonl") + ".meta.json"
	half := func(what string, want ...string) {
		t.Helper()
		if err := os.WriteFile(note, []byte(`{"toolUse`), 0o600); err != nil {
			t.Fatal(err)
		}
		c.shows(what+", half written", want...)
		if err := os.Remove(note); err != nil {
			t.Fatal(err)
		}
		c.shows(what+", missing", want...)
	}
	half("nobody knows whose it is", "Outer running a1", " running a2")
	c.meta("a2", map[string]any{"toolUseId": "call2", "parentAgentId": "a1"})
	c.shows("known", "Outer running a1", "  Inner running a2")
	half("known before", "Outer running a1", "  Inner running a2")

	c.starts("", "call3", "Next")
	c.works("a3")
	c.shows("the main agent's own call is likely its", "Outer running a1", "  Inner running a2", "Next running")
	old := time.Now().Add(-time.Hour)
	c.meta("a3", map[string]any{"toolUseId": "call3"})
	c.works("a4")
	if err := os.Chtimes(c.of("a4"), old, old); err != nil {
		t.Fatal(err)
	}
	c.shows("one that has written nothing for long", "Outer running a1", "  Inner running a2", "Next running a3")
}

// One that was called again and has finished ended the second time.
func TestSubagentCalledAgainEndsAnew(t *testing.T) {
	c := newClaudeTalk(t)
	c.user("Look at it")
	c.starts("", "call1", "Docs")
	c.works("a1")
	c.returns("", "call1", map[string]any{"agentId": "a1", "status": "completed"})
	c.user("Again")
	revived := c.at.Add(time.Second)
	c.at = revived
	c.works("a1")
	c.meta("a1", map[string]any{"toolUseId": "call1", "finished": true, "revivedAt": revived.Format(time.RFC3339Nano)})
	list, err := c.list.List(c.root, dayOne)
	if err != nil || len(list) != 1 || list[0].State != SubagentDone || !list[0].StartedAt.Equal(revived) || !list[0].EndedAt.Equal(c.at) {
		t.Errorf("%+v, %v", list, err)
	}
}

// Only a regular file of this very conversation is a subagent's.
func TestSubagentFileOfClaude(t *testing.T) {
	c, other := newClaudeTalk(t), newClaudeTalk(t)
	c.works("a1")
	other.works("b1")
	if err := os.Symlink(other.of("b1"), c.of("link")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "b1", "link", "../a1", "a1/../a1", "a1.jsonl", strings.Repeat("a", 100)} {
		if _, err := SubagentFile(c.root, id); !errors.Is(err, ErrNoEntry) {
			t.Errorf("%q: %v", id, err)
		}
	}
	file, err := SubagentFile(c.root, "a1")
	if err != nil {
		t.Fatal(err)
	}
	page, err := Latest(file)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Text != "Look it up" {
		t.Errorf("read %+v, %v", page, err)
	}
	if entry, err := ReadEntry(file, page.Conversation, page.Entries[0].ID); err != nil || entry.Text != "Look it up" {
		t.Errorf("an entry of it: %+v, %v", entry, err)
	}
}

const (
	codexRoot  = "11111111-1111-4111-8111-111111111111"
	codexOne   = "22222222-2222-4222-8222-222222222222"
	codexTwo   = "33333333-3333-4333-8333-333333333333"
	codexJudge = "44444444-4444-4444-8444-444444444444"
)

type codexTalk struct{ agentTalk }

func (c *codexTalk) of(id string) string {
	return filepath.Join(filepath.Dir(c.root.Path), "rollout-2026-05-01T10-00-00-"+id+".jsonl")
}

func newCodexTalk(t *testing.T) *codexTalk {
	c := &codexTalk{agentTalk{t: t, at: dayOne, root: File{ID: codexRoot, Format: runtime.TranscriptFormatCodex}}}
	c.root.Path = filepath.Join(t.TempDir(), "2026", "05", "01", "rollout-2026-05-01T10-00-00-"+codexRoot+".jsonl")
	c.write(c.root.Path, map[string]any{"type": "session_meta", "payload": map[string]any{"id": codexRoot, "source": "cli"}})
	return c
}

func (c *codexTalk) event(of string, payload map[string]any) {
	c.write(c.of(of), map[string]any{"type": "event_msg", "ordinal": 100, "payload": payload})
}

func (c *codexTalk) item(of string, item map[string]any) {
	c.event(of, map[string]any{"type": "item_completed", "item": item})
}

func (c *codexTalk) user(text string) {
	c.item(codexRoot, map[string]any{"type": "UserMessage", "content": []any{map[string]any{"type": "text", "text": text}}})
}

// starts writes what the starter says, and the new rollout with a copy of the starter's lines.
func (c *codexTalk) starts(by, id, name string, source any) {
	c.item(by, map[string]any{"type": "SubAgentActivity", "id": "call-" + name, "kind": "started", "agent_thread_id": id, "agent_path": "/root/" + name})
	c.write(c.of(id),
		map[string]any{"type": "session_meta", "ordinal": 0, "payload": map[string]any{"id": id, "session_id": codexRoot, "parent_thread_id": by, "source": source, "subagent_history_start_ordinal": 3}},
		map[string]any{"type": "event_msg", "ordinal": 2, "payload": map[string]any{"type": "turn_aborted"}},
		map[string]any{"type": "event_msg", "ordinal": 3, "payload": map[string]any{"type": "task_started"}})
}

func spawned() any {
	return map[string]any{"subagent": map[string]any{"thread_spawn": map[string]any{"depth": 1}}}
}

func TestSubagentsOfCodex(t *testing.T) {
	c := newCodexTalk(t)
	c.user("Look at it")
	c.shows("none yet")
	c.starts(codexRoot, codexOne, "docs", spawned())
	c.starts(codexOne, codexTwo, "tests", spawned())
	c.shows("one with one of its own", "docs running "+codexOne, "  tests running "+codexTwo)

	c.event(codexTwo, map[string]any{"type": "task_complete"})
	c.shows("its own file says that it is done", "docs running "+codexOne, "  tests done "+codexTwo)
	c.event(codexOne, map[string]any{"type": "task_complete"})
	c.item(codexRoot, map[string]any{"type": "SubAgentActivity", "kind": "completed", "agent_thread_id": codexOne, "agent_path": "/root/docs"})
	c.shows("both are", "docs done "+codexOne, "  tests done "+codexTwo)
	c.user("Go on")
	c.shows("all is past")
	c.event(codexOne, map[string]any{"type": "task_started"})
	c.shows("it got another message", "docs running "+codexOne)
	c.showsSince("the session has ended", time.Time{}, "docs left "+codexOne)

	resumed := c.at.Add(time.Second)
	c.at = resumed
	c.showsSince("the session was started again", resumed, "docs left "+codexOne)
	c.user("Go on")
	c.showsSince("and the user wrote", resumed)
	c.event(codexOne, map[string]any{"type": "task_started"})
	c.showsSince("it was woken since", resumed, "docs running "+codexOne)
	c.event(codexOne, map[string]any{"type": "turn_aborted"})
	c.showsSince("it was stopped", resumed, "docs failed "+codexOne)
	c.user("Go on")
	c.showsSince("only its own file said so", resumed)
}

// When the user goes back, Codex goes on in another rollout under another id, twice here. The
// subagents from before the place still belong to the conversation, those from after it do not.
func TestSubagentsOfCodexAfterGoingBack(t *testing.T) {
	c := newCodexTalk(t)
	c.user("Look at it")
	c.starts(codexRoot, codexOne, "docs", spawned())
	first, after := c.root, []string{"55555555-5555-4555-8555-555555555555", "66666666-6666-4666-8666-666666666666"}
	for _, id := range after {
		before, err := os.Stat(c.root.Path)
		if err != nil {
			t.Fatal(err)
		}
		if c.root == first {
			c.starts(codexRoot, codexTwo, "tests", spawned())
		}
		base := map[string]any{"thread_id": c.root.ID, "end_byte_offset": before.Size()}
		c.root.ID, c.root.Path = id, c.of(id)
		c.write(c.root.Path, map[string]any{"type": "session_meta", "payload": map[string]any{"id": id, "source": "cli", "history_base": base}})
	}
	c.shows("it works still", "docs running "+codexOne)
	c.event(codexOne, map[string]any{"type": "task_complete"})
	c.shows("only its own file says that it is done", "docs done "+codexOne)
	if _, err := SubagentFile(c.root, codexOne); err != nil {
		t.Errorf("it does not open: %v", err)
	}
	if _, err := SubagentFile(File{ID: codexTwo, Path: c.of(codexTwo), Format: c.root.Format}, codexOne); !errors.Is(err, ErrNoEntry) {
		t.Errorf("that of another conversation: %v", err)
	}
}

func TestSubagentFileOfCodex(t *testing.T) {
	c := newCodexTalk(t)
	c.starts(codexRoot, codexOne, "docs", spawned())
	c.starts(codexRoot, codexJudge, "judge", map[string]any{"subagent": map[string]any{"other": "guardian"}})
	c.item(codexOne, map[string]any{"type": "AgentMessage", "content": []any{map[string]any{"type": "Text", "text": "Read"}}})
	for what, tc := range map[string]struct {
		root File
		id   string
	}{
		"the main one":                 {c.root, codexRoot},
		"one that judges commands":     {c.root, codexJudge},
		"no id":                        {c.root, "../" + codexOne},
		"nobody":                       {c.root, codexTwo},
		"that of another conversation": {File{ID: codexTwo, Path: c.root.Path, Format: c.root.Format}, codexOne},
	} {
		if _, err := SubagentFile(tc.root, tc.id); !errors.Is(err, ErrNoEntry) {
			t.Errorf("%s: %v", what, err)
		}
	}
	file, err := SubagentFile(c.root, codexOne)
	if err != nil {
		t.Fatal(err)
	}
	page, err := Latest(file)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Text != "Read" || page.Turn != TurnRunning {
		t.Errorf("without the copied lines it has %+v, %v", page, err)
	}
}
