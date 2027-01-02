package supervisor

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
)

const (
	leftTalk  = "11111111-2222-4333-8444-555555555555"
	leftChild = "22222222-2222-4222-8222-222222222222"
)

// leftCase is one conversation with real processes below this one, which stands for the pane.
type leftCase struct {
	t    *testing.T
	file chat.File
}

func newLeftCase(t *testing.T, format harness.TranscriptFormat) *leftCase {
	dir := t.TempDir()
	path := filepath.Join(dir, leftTalk+".jsonl")
	if format == harness.TranscriptFormatCodex {
		path = filepath.Join(dir, "sessions", "2026", "05", "01", "rollout-2026-05-01T10-00-00-"+leftTalk+".jsonl")
	}
	c := &leftCase{t, chat.File{ID: leftTalk, Path: path, Format: format}}
	c.line(path, map[string]any{"type": "session_meta", "payload": map[string]any{"id": leftTalk, "source": "cli"}})
	return c
}

func (c *leftCase) line(path string, entry map[string]any) {
	c.t.Helper()
	if _, ok := entry["timestamp"]; !ok {
		entry["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
	}
	raw, err := json.Marshal(entry)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o700)
	}
	f, openErr := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err := errors.Join(err, openErr); err != nil {
		c.t.Fatal(err)
	}
	_, err = f.Write(append(raw, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		c.t.Fatal(err)
	}
}

func (c *leftCase) runs(output string, env ...string) (stop func()) {
	c.t.Helper()
	cmd := exec.Command("sleep", "60")
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	if output != "" {
		path := filepath.Join(filepath.Dir(c.file.Path), leftTalk, "tasks", output+".output")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			c.t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			c.t.Fatal(err)
		}
		c.t.Cleanup(func() { _ = f.Close() })
		cmd.Stdout = f
	}
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	stop = func() { _, _ = cmd.Process.Kill(), cmd.Wait() }
	c.t.Cleanup(stop)
	// The kernel shows the environment a moment after the start.
	for range 500 {
		if told, err := procfs.Variables(cmd.Process.Pid, "PATH"); err == nil && len(told) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	return stop
}

// claudeCall writes a call of Bash, and with a task that it went to the background.
func (c *leftCase) claudeCall(path, task string, sidechain, moved bool) {
	c.line(path, map[string]any{"type": "assistant", "isSidechain": sidechain, "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "id": "call-" + task, "name": "Bash", "input": map[string]any{"command": "sleep 60"}}}}})
	if moved {
		c.line(path, map[string]any{"type": "user", "isSidechain": sidechain, "toolUseResult": map[string]any{"backgroundTaskId": task}, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "call-" + task, "content": "It runs"}}}})
	}
}

func (c *leftCase) codexCall(path, call string, answered bool) []string {
	c.line(path, map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call", "call_id": call, "name": "exec", "input": `await tools.exec_command({cmd: "sleep 60"})`}})
	if answered {
		c.line(path, map[string]any{"type": "response_item", "payload": map[string]any{"type": "custom_tool_call_output", "call_id": call}})
	}
	return []string{"CODEX_THREAD_ID=" + leftTalk, "CODEX_TOOL_CALL_ID=" + call}
}

// A session has work left running when a command of its agent or of a subagent lives, however short
// it has run, or a subagent works.
func TestWhatIsLeftRunning(t *testing.T) {
	claudeAgent := func(c *leftCase) string {
		return filepath.Join(filepath.Dir(c.file.Path), leftTalk, "subagents", "agent-a1.jsonl")
	}
	claude, codex := harness.TranscriptFormatClaude, harness.TranscriptFormatCodex
	command, subagent := Left{Command: true}, Left{Subagent: true}
	for name, tc := range map[string]struct {
		format  harness.TranscriptFormat
		prepare func(c *leftCase)
		want    Left
	}{
		"claude: nothing":                {claude, func(*leftCase) {}, Left{}},
		"claude: a helper or MCP server": {claude, func(c *leftCase) { c.runs("") }, Left{}},
		"claude: a command it waits for": {claude, func(c *leftCase) {
			c.claudeCall(c.file.Path, "b1", false, false)
			c.runs("b1")
		}, Left{}},
		"claude: a background command": {claude, func(c *leftCase) {
			c.claudeCall(c.file.Path, "b1", false, true)
			c.runs("b1")
		}, command},
		"claude: an ended command": {claude, func(c *leftCase) {
			c.claudeCall(c.file.Path, "b1", false, true)
			c.runs("b1")()
		}, Left{}},
		"claude: a command of a subagent": {claude, func(c *leftCase) {
			c.claudeCall(claudeAgent(c), "b1", true, true)
			// It has finished, and left its command.
			meta := strings.TrimSuffix(claudeAgent(c), ".jsonl") + ".meta.json"
			if err := os.WriteFile(meta, []byte(`{"finished":true}`), 0o600); err != nil {
				c.t.Fatal(err)
			}
			c.runs("b1")
		}, command},
		"claude: a running subagent": {claude, func(c *leftCase) {
			c.line(c.file.Path, map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
				map[string]any{"type": "tool_use", "id": "toolu_a", "name": "Agent", "input": map[string]any{"description": "Looks"}}}}})
			c.line(claudeAgent(c), map[string]any{"type": "user", "isSidechain": true, "message": map[string]any{"role": "user", "content": "Look"}})
		}, subagent},
		"codex: a helper or MCP server": {codex, func(c *leftCase) { c.runs("") }, Left{}},
		"codex: a command it waits for": {codex, func(c *leftCase) {
			c.runs("", c.codexCall(c.file.Path, "exec-1", false)...)
		}, Left{}},
		"codex: a command left running": {codex, func(c *leftCase) {
			c.runs("", c.codexCall(c.file.Path, "exec-1", true)...)
		}, command},
		"codex: an ended command": {codex, func(c *leftCase) {
			c.runs("", c.codexCall(c.file.Path, "exec-1", true)...)()
		}, Left{}},
		"codex: a running subagent": {codex, func(c *leftCase) {
			c.line(c.file.Path, map[string]any{"type": "event_msg", "payload": map[string]any{"type": "item_completed", "item": map[string]any{
				"type": "SubAgentActivity", "id": "call-docs", "kind": "started", "agent_thread_id": leftChild, "agent_path": "/root/docs"}}})
			child := filepath.Join(filepath.Dir(c.file.Path), "rollout-2026-05-01T10-00-00-"+leftChild+".jsonl")
			c.line(child, map[string]any{"type": "session_meta", "payload": map[string]any{"id": leftChild, "session_id": leftTalk, "parent_thread_id": leftTalk,
				"source": map[string]any{"subagent": map[string]any{"thread_spawn": map[string]any{"depth": 1}}}}})
			c.line(child, map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_started"}})
		}, subagent},
	} {
		t.Run(name, func(t *testing.T) {
			c, s := newLeftCase(t, tc.format), &Supervisor{}
			alive := time.Now().Add(-time.Minute)
			tc.prepare(c)
			got, err := s.leftIn(c.file, alive, os.Getpid(), true)
			if err != nil || got != tc.want {
				t.Fatalf("%+v, %v; want %+v", got, err, tc.want)
			}
			// What Chat lists is left running.
			list, err := s.running.List(c.file, os.Getpid(), false)
			if err != nil || len(list) > 0 && !got.Command && !got.Subagent {
				t.Errorf("Chat lists %+v, %v", list, err)
			}
		})
	}
}

// The rest of the way: from a session's row to its terminal and its conversation.
func TestLeftRunningOfASession(t *testing.T) {
	k := newTalk(t)
	look := func(what string, want Left) {
		t.Helper()
		got, err := k.LeftRunning(ctx, k.row, true)
		got.Since = time.Time{}
		if err != nil || got != want {
			t.Errorf("%s: %+v, %v; want %+v", what, got, err, want)
		}
	}
	look("nothing", Left{})
	k.write(t, `{"type":"assistant","timestamp":"`+time.Now().Add(time.Minute).UTC().Format(time.RFC3339)+`","message":{"content":[{"type":"tool_use","id":"call1","name":"Agent","input":{"description":"Read"}}]}}`+"\n")
	look("a subagent", Left{Subagent: true})
	look("asked again", Left{Subagent: true})
	k.ends(t)
	look("only a shell is left", Left{})
	k.fresh(t)
	k.killed(k.row.ID)
	look("the session has ended", Left{})
}
