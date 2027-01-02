package chat

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
)

const talkID = "11111111-2222-3333-4444-555555555555"

// runs starts a command below this process, which stands for the one of the terminal.
func runs(t *testing.T, output *os.File, env []string, args ...string) (stop func()) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "SECRET=hunter2"}, env...)
	if output != nil {
		cmd.Stdout, cmd.Stderr = output, output
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop = func() { _, _ = cmd.Process.Kill(), cmd.Wait() }
	t.Cleanup(stop)
	// The kernel shows the environment a moment after the start.
	for range 500 {
		if told, err := procfs.Variables(cmd.Process.Pid, "SECRET"); err == nil && len(told) > 0 {
			return stop
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the process shows no environment")
	return stop
}

func jsonLine(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw) + "\n"
}

func appendTo(t *testing.T, path string, lines ...string) {
	t.Helper()
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	f, openErr := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err := errors.Join(err, openErr); err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(strings.Join(lines, ""))
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
}

// longAfter is a list that is asked for when all that runs here has run long enough.
func longAfter() *Running {
	return &Running{now: func() time.Time { return time.Now().Add(longRunning + time.Second) }}
}

func listed(t *testing.T, r *Running, file File) []RunningCommand {
	t.Helper()
	list, err := r.List(file, os.Getpid(), true)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func claudeRuns(t *testing.T, call, task, command string, sidechain bool) (started, moved string) {
	return jsonLine(t, map[string]any{"type": "assistant", "timestamp": time.Now().Format(time.RFC3339Nano), "isSidechain": sidechain, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "id": call, "name": "Bash", "input": map[string]any{"command": command}}}}}),
		jsonLine(t, map[string]any{"type": "user", "timestamp": time.Now().Format(time.RFC3339Nano), "isSidechain": sidechain, "toolUseResult": map[string]any{"stdout": "", "backgroundTaskId": task}, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": call, "content": "It runs"}}}})
}

func TestClaudeRunningCommands(t *testing.T) {
	dir := t.TempDir()
	root := File{ID: talkID, Path: filepath.Join(dir, talkID+".jsonl"), Format: harness.TranscriptFormatClaude}
	output := func(task string) *os.File {
		path := filepath.Join(dir, talkID, "tasks", task+".output")
		appendTo(t, path)
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	call, moved := claudeRuns(t, "c1", "b1", "npm run dev\n# all of it", false)
	appendTo(t, root.Path, call)
	first := output("b1")
	stop := runs(t, first, nil, "sleep", "60")
	r := longAfter()
	if got := listed(t, r, root); len(got) != 0 {
		t.Errorf("while Claude waits for it: %+v", got)
	}
	appendTo(t, root.Path, moved)
	if got := listed(t, &Running{}, root); len(got) != 0 {
		t.Errorf("before it runs long: %+v", got)
	}
	got := listed(t, r, root)
	if len(got) != 1 || got[0].ID != "b1" || got[0].Command != "npm run dev\n# all of it" || got[0].NameOnly || got[0].BySubagent || got[0].Output != "" || time.Since(got[0].StartedAt).Abs() > 5*time.Second {
		t.Fatalf("in the background: %+v", got)
	}

	if _, err := first.WriteString("begin\n" + strings.Repeat("x", 9000) + "\n\x1b[32mready\x1b[0m\xff\n"); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, r, root); got[0].Output != "\x1b[32mready\x1b[0m\uFFFD" {
		t.Errorf("end of the output: %.80q", got[0].Output)
	}
	if list, err := r.List(root, os.Getpid(), false); err != nil || list[0].Output != "" {
		t.Errorf("not asked for the output: %+v, %v", list, err)
	}
	if _, err := first.WriteString(strings.Repeat("y", 9000)); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, r, root); len(got[0].Output) != maxOutput {
		t.Errorf("a huge line has %d bytes", len(got[0].Output))
	}
	if _, err := first.WriteString("\x00\x01"); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, r, root); got[0].Output != "" || !got[0].NotText {
		t.Errorf("not a text: %+v", got[0])
	}

	// A link in the place of the file leads nowhere: the process still has its own.
	path := filepath.Join(dir, talkID, "tasks", "b1.output")
	secret := filepath.Join(dir, "secret")
	if err := errors.Join(os.WriteFile(secret, []byte("hunter2"), 0o600), os.Remove(path), os.Symlink(secret, path)); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, r, root); len(got) != 1 || strings.Contains(got[0].Output, "hunter2") {
		t.Errorf("a link in its place: %+v", got)
	}

	// The user goes back to before the command: the conversation goes on from a line above it.
	back := File{ID: talkID, Path: filepath.Join(dir, "back", talkID+".jsonl"), Format: root.Format}
	at := func(uuid, parent, text string) string {
		return jsonLine(t, map[string]any{"type": "user", "uuid": uuid, "parentUuid": parent, "timestamp": time.Now().Format(time.RFC3339Nano), "message": map[string]any{"role": "user", "content": text}})
	}
	line := func(raw, uuid, parent string) string {
		return strings.Replace(raw, "{", `{"uuid":"`+uuid+`","parentUuid":"`+parent+`",`, 1)
	}
	appendTo(t, back.Path, at("u1", "", "hello"), at("u2", "u1", "run it"), line(call, "u3", "u2"), line(moved, "u4", "u3"), at("u5", "u1", "something else"))
	if got := listed(t, r, back); len(got) != 1 || got[0].Command != "npm run dev\n# all of it" {
		t.Errorf("after its message was taken back: %+v", got)
	}

	call, moved = claudeRuns(t, "c2", "b2", "make watch", true)
	appendTo(t, filepath.Join(dir, talkID, "subagents", "agent-a1.jsonl"), call)
	time.Sleep(20 * time.Millisecond) // the file is older than the process
	runs(t, output("b2"), nil, "sleep", "60")
	if got := listed(t, r, root); len(got) != 1 {
		t.Errorf("while the subagent waits for it: %+v", got)
	}
	appendTo(t, filepath.Join(dir, talkID, "subagents", "agent-a1.jsonl"), moved)
	if got := listed(t, r, root); len(got) != 2 || got[1].Command != "make watch" || !got[1].BySubagent {
		t.Errorf("of a subagent: %+v", got)
	}
	// Nothing was remembered, as after a restart of the daemon.
	if got := listed(t, longAfter(), root); len(got) != 2 {
		t.Errorf("read anew: %+v", got)
	}
	stop()
	if got := listed(t, r, root); len(got) != 1 || got[0].ID != "b2" {
		t.Errorf("after the first has ended: %+v", got)
	}
}

func TestCodexRunningCommands(t *testing.T) {
	const child, other = "01a2b361-0000-7000-8000-000000000001", "01a2b361-0000-7000-8000-000000000002"
	day := filepath.Join(t.TempDir(), "sessions", "2026", "01", "02")
	name := func(id string) string { return filepath.Join(day, "rollout-2026-01-02T03-04-05-"+id+".jsonl") }
	root := File{ID: talkID, Path: name(talkID), Format: harness.TranscriptFormatCodex}
	item := func(payload map[string]any) string {
		return jsonLine(t, map[string]any{"type": "response_item", "timestamp": time.Now().Format(time.RFC3339Nano), "payload": payload})
	}
	call := func(id, script string) string {
		return item(map[string]any{"type": "custom_tool_call", "call_id": id, "name": "exec", "input": script})
	}
	answered := func(id string) string {
		return item(map[string]any{"type": "custom_tool_call_output", "call_id": id})
	}
	of := func(thread, id string) []string {
		return []string{codexThread + "=" + thread, codexCall + "=" + id}
	}
	appendTo(t, root.Path, jsonLine(t, map[string]any{"type": "session_meta", "payload": map[string]any{"id": talkID}}),
		call("c0", `run("sleep 12")`), call("c1", `await tools.exec_command({cmd:"sleep 60; echo \"done\""}); run("sleep 61;", token)`))
	stop := runs(t, nil, of(talkID, "exec-1"), "bash", "-c", `sleep 60; echo "done"`)
	appendTo(t, name(other), jsonLine(t, map[string]any{"type": "session_meta", "payload": map[string]any{"id": other}}))
	runs(t, nil, of(other, "exec-9"), "sleep", "60")
	runs(t, nil, nil, "sleep", "60") // a helper of Codex
	r := longAfter()
	if got := listed(t, r, root); len(got) != 0 {
		t.Errorf("while Codex waits for it: %+v", got)
	}
	appendTo(t, root.Path, answered("c0"))
	if got := listed(t, r, root); len(got) != 0 {
		t.Errorf("when only the call beside it has returned: %+v", got)
	}
	appendTo(t, root.Path, answered("c1"))
	got := listed(t, r, root)
	if len(got) != 1 || got[0].ID != "exec-1" || got[0].Command != `sleep 60; echo "done"` || got[0].NameOnly || got[0].OutputWith != "Codex" || got[0].Output != "" {
		t.Fatalf("in the background: %+v", got)
	}

	runs(t, nil, of(talkID, "exec-2"), "bash", "-c", "sleep 61; echo hunter2")
	appendTo(t, root.Path, call("c2", "run(put + together)"))
	if got := listed(t, r, root); len(got) != 1 {
		t.Errorf("a command that no call has, while Codex waits for one: %+v", got)
	}
	appendTo(t, root.Path, answered("c2"))
	// The shell needs a moment to start its command.
	for range 50 {
		if got = listed(t, r, root); len(got) == 2 && got[1].Command != "bash" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(got) != 2 || !got[1].NameOnly || strings.ContainsAny(got[1].Command, " ;") || got[1].Command == "bash" {
		t.Errorf("a command that the conversation does not have: %+v", got)
	}

	appendTo(t, name(child), jsonLine(t, map[string]any{"type": "session_meta", "payload": map[string]any{"id": child, "session_id": talkID, "parent_thread_id": talkID,
		"source": map[string]any{"subagent": map[string]any{"thread_spawn": map[string]any{"depth": 1}}}}}),
		item(map[string]any{"type": "function_call", "call_id": "c3", "name": "exec_command", "arguments": `{"cmd":"sleep 62"}`}),
		item(map[string]any{"type": "function_call_output", "call_id": "c3"}))
	runs(t, nil, of(child, "exec-3"), "sleep", "62")
	got = listed(t, r, root)
	if len(got) != 3 || !got[2].BySubagent || got[0].BySubagent {
		t.Errorf("of a subagent: %+v", got)
	}
	stop()
	if got := listed(t, r, root); slices.ContainsFunc(got, func(c RunningCommand) bool { return c.ID == "exec-1" }) {
		t.Errorf("after it has ended: %+v", got)
	}
}

// After /clear the same Claude writes another conversation, and its commands go on. The folder of
// the outputs stays that of the first.
func TestClaudeCommandsOfAConversationBefore(t *testing.T) {
	const next = "22222222-2222-3333-4444-555555555555"
	dir := t.TempDir()
	file := func(id string) File {
		return File{ID: id, Path: filepath.Join(dir, id+".jsonl"), Format: harness.TranscriptFormatClaude}
	}
	begin := func(task, talk string) {
		path := filepath.Join(dir, talkID, "tasks", task+".output")
		appendTo(t, path, "from "+task)
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		runs(t, f, []string{claudeSession + "=" + talk}, "sleep", "60")
	}
	call, moved := claudeRuns(t, "c1", "b1", "npm run dev", false)
	appendTo(t, file(talkID).Path, call, moved)
	appendTo(t, file(next).Path, "{}\n")
	begin("b1", talkID)
	r := longAfter()
	if got := listed(t, r, file(next)); len(got) != 1 || got[0].Command != "npm run dev" || got[0].Output != "from b1" {
		t.Errorf("of the conversation before: %+v", got)
	}

	call, moved = claudeRuns(t, "c2", "b2", "make", false)
	appendTo(t, file(next).Path, call)
	begin("b2", next)
	begin("b3", "../../secret")
	if got := listed(t, r, file(next)); len(got) != 1 {
		t.Errorf("not told apart from the one that Claude waits for: %+v", got)
	}
	appendTo(t, file(next).Path, moved)
	got := listed(t, r, file(next))
	if len(got) != 3 || got[1].Command != "make" || got[2].Command != "sleep" || !got[2].NameOnly || got[2].Output != "from b3" {
		t.Errorf("one that no conversation has: %+v", got)
	}
}

// Helpers, MCP servers and Claude's monitors run below the agent too.
func TestHelpersAreNoCommands(t *testing.T) {
	dir := t.TempDir()
	socket, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	runs(t, nil, nil, "sleep", "60")
	runs(t, socket, []string{claudeSession + "=" + talkID}, "sleep", "60")
	for _, format := range []harness.TranscriptFormat{harness.TranscriptFormatClaude, harness.TranscriptFormatCodex} {
		root := File{ID: talkID, Path: filepath.Join(dir, string(format), talkID+".jsonl"), Format: format}
		appendTo(t, root.Path, "{}\n")
		if got := listed(t, longAfter(), root); len(got) != 0 {
			t.Errorf("%s: %+v", format, got)
		}
	}
}

// A long conversation of one session is read while the others are answered.
func TestRunningReadsSideBySide(t *testing.T) {
	dir := t.TempDir()
	file := func(id string) File {
		f := File{ID: id, Path: filepath.Join(dir, id+".jsonl"), Format: harness.TranscriptFormatClaude}
		appendTo(t, f.Path, "{}\n")
		return f
	}
	slow, other := file("slow"), file("other")
	var r Running
	same := func(l commandLog, _ []byte) commandLog { return l }
	err := r.log(slow, func(l commandLog, _ []byte) commandLog {
		done := make(chan error, 1)
		go func() { done <- r.log(other, same, func(commandLog) {}) }()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("the other one has to wait")
		}
		return l
	}, func(commandLog) {})
	if err != nil {
		t.Fatal(err)
	}
}

// The time of day of a start is worked out anew at each look, and can differ a little.
func TestCommandsKeepTheirPlaces(t *testing.T) {
	at := time.Now()
	got := []commandProcess{{pid: 9, ticks: 5, started: at}, {pid: 3, ticks: 6, started: at}, {pid: 8, ticks: 5, started: at.Add(10 * time.Millisecond)}}
	slices.SortFunc(got, inOrder)
	if got[0].pid != 8 || got[1].pid != 9 || got[2].pid != 3 {
		t.Errorf("order: %+v", got)
	}
}

func TestScriptTexts(t *testing.T) {
	const script = "// don't\nrun(\"a \\\"b\\\"\\n\\u0041\", 'c\\'d', `e\n${f(\"}\", `${h}`)} i`, `g $1\nh`) /* \"no\" */; x = 5 / 2; \"open"
	if got, want := slices.Collect(scriptTexts(script)), []string{"a \"b\"\nA", "c'd", "g $1\nh"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
