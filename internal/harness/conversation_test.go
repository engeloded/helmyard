package harness

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	chatA = "11111111-2222-4333-8444-555555555555"
	chatB = "66666666-7777-4888-8999-000000000000"
)

func putFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func startProcess(t *testing.T, args ...string) int {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid
}

func claudeFile(dir string, pid int) string {
	return filepath.Join(dir, "sessions", strconv.Itoa(pid)+".json")
}

func inConversation(t *testing.T, dir string, pid int, id string) {
	t.Helper()
	stat, err := procfs.ReadStat(pid)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, claudeFile(dir, pid), fmt.Sprintf(`{"sessionId":%q,"procStart":%q}`, id, ClaudeStart(stat.Process)))
}

func TestClaudeConversation(t *testing.T) {
	dir, pane := t.TempDir(), os.Getpid()
	check := func(what, want string) {
		t.Helper()
		if got, err := ClaudeConversation(dir, pane); got != want || err != nil {
			t.Fatalf("%s: %q, %v; want %q", what, got, err, want)
		}
	}
	agent := startProcess(t, "sleep", "60")
	check("no file", "")
	putFile(t, claudeFile(dir, agent), `{"sessionId":"old","procStart":"1"}`)
	check("the file of an earlier process", "")
	inConversation(t, dir, agent, chatA)
	check("below the pane", chatA)
	inConversation(t, dir, agent, chatB)
	check("after /clear or /resume", chatB)
	inConversation(t, dir, pane, chatA)
	check("a Claude that started another", chatA)
	putFile(t, claudeFile(dir, pane), `{`)
	if _, err := ClaudeConversation(dir, pane); err == nil {
		t.Fatal("a broken file is no answer")
	}
}

func TestClaudeOpenIn(t *testing.T) {
	dir, pid := t.TempDir(), os.Getpid()
	putFile(t, claudeFile(dir, 999999999), `{"sess`) // cut off, and long gone
	// So was the writer of this one, but another process has its pid now.
	reused := claudeFile(dir, startProcess(t, "sleep", "60"))
	putFile(t, reused, `{"sess`)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(reused, old, old); err != nil {
		t.Fatal(err)
	}
	inConversation(t, dir, pid, chatA)
	if got, err := OpenIn(store.HarnessClaude, dir, chatA); err != nil || got != pid {
		t.Fatalf("got %d, %v", got, err)
	}
	if got, err := OpenIn(store.HarnessClaude, dir, chatB); err != nil || got != 0 {
		t.Fatalf("got %d, %v", got, err)
	}
	putFile(t, reused, `{"sess`) // written by the process that runs: it may be in any conversation
	// The clock of files is coarser than that of processes, and could put it before the start.
	soon := time.Now().Add(time.Second)
	if err := os.Chtimes(reused, soon, soon); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenIn(store.HarnessClaude, dir, chatB); err == nil {
		t.Fatal("a running Claude that cannot be read is no proof")
	}
}

func codexFile(dir, id string) string {
	return filepath.Join(dir, "sessions", "2026", "05", "01", "rollout-1-"+id+".jsonl")
}

func codexMeta(id, cwd string) string {
	return fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"originator":"codex-tui","source":"cli","thread_source":"user"}}`+"\n", id, cwd)
}

func hold(t *testing.T, path string, flag int) {
	t.Helper()
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
}

func TestCodexConversationIsTheOneItWrites(t *testing.T) {
	dir := t.TempDir()
	check := func(what, cwd, want string) {
		t.Helper()
		if got, err := CodexConversation(dir, os.Getpid(), cwd, ""); err != nil || got != want {
			t.Fatalf("%s: %q, %v; want %q", what, got, err, want)
		}
	}
	// Codex reads older conversations of the same folder before it has written its own.
	putFile(t, codexFile(dir, chatA), codexMeta(chatA, "/w"))
	check("not open", "/w", "")
	hold(t, codexFile(dir, chatA), os.O_RDONLY)
	check("only read", "/w", "")
	putFile(t, codexFile(dir, chatB), codexMeta(chatB, "/w"))
	hold(t, codexFile(dir, chatB), os.O_RDWR|os.O_APPEND)
	check("written", "/w", chatB)
	if got, err := CodexConversation(dir, os.Getpid(), "/w", chatA); err != nil || got != chatB {
		t.Fatalf("after /new: %q, %v", got, err)
	}
	check("another folder", "/other", "")
	if got, err := OpenIn(store.HarnessCodex, dir, chatB); err != nil || got != os.Getpid() {
		t.Fatalf("open in %d, %v", got, err)
	}
	if got, err := OpenIn(store.HarnessCodex, dir, chatA); err != nil || got != 0 {
		t.Fatalf("a reader counts as open: %d, %v", got, err)
	}
	if got, err := CodexConversation(dir, os.Getpid(), "/renamed", chatB); err != nil || got != chatB {
		t.Fatalf("its own, in a renamed folder: %q, %v", got, err)
	}
	if got, err := CodexConversation(dir, os.Getpid(), "/renamed", chatA); err != nil || got != "" {
		t.Fatalf("another one of another folder: %q, %v", got, err)
	}
	hold(t, codexFile(dir, chatA), os.O_WRONLY|os.O_APPEND)
	if got, err := CodexConversation(dir, os.Getpid(), "/w", ""); err == nil {
		t.Fatalf("picked %q of two", got)
	}
	for _, current := range []string{chatA, chatB} {
		if got, err := CodexConversation(dir, os.Getpid(), "/w", current); err != nil || got != current {
			t.Fatalf("left %q for %q, %v", current, got, err)
		}
	}
}

func TestCodexFolderBehindALink(t *testing.T) {
	real, link := t.TempDir(), filepath.Join(t.TempDir(), "codex")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	putFile(t, codexFile(real, chatA), codexMeta(chatA, "/w"))
	hold(t, codexFile(link, chatA), os.O_WRONLY|os.O_APPEND)
	if got, err := CodexConversation(link, os.Getpid(), "/w", ""); err != nil || got != chatA {
		t.Fatalf("%q, %v", got, err)
	}
	if got, err := OpenIn(store.HarnessCodex, link, chatA); err != nil || got != os.Getpid() {
		t.Fatalf("open in %d, %v", got, err)
	}
}

func TestCodexIDFromMeta(t *testing.T) {
	good, path := codexMeta(chatA, "/w"), codexFile("/h", chatA)
	for name, tc := range map[string]struct {
		line, path, want string
		fails            bool
	}{
		"its own":           {line: good, path: path, want: chatA},
		"a helper agent":    {line: `{"type":"session_meta","payload":{"id":"` + chatA + `","cwd":"/w","originator":"codex-tui","source":{"subagent":"x"},"thread_source":"subagent"}}`, path: path},
		"another file name": {line: good, path: codexFile("/h", chatB), fails: true},
		"not JSON":          {line: "x", path: path, fails: true},
	} {
		got, err := codexIDFromMeta([]byte(tc.line), tc.path, "/w", "")
		if got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestTranscript(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "[odd]")
	// Claude's name for a folder such as /a_b/ä c: only that Claude made it counts.
	claude := filepath.Join(dir, "projects", "-a-b---c", chatA+".jsonl")
	putFile(t, claude, "")
	putFile(t, filepath.Join(dir, "projects", "-other", "x.jsonl"), "")
	putFile(t, filepath.Join(dir, "projects", "a file"), "")
	plain := t.TempDir()
	putFile(t, codexFile(plain, chatB), "")
	for _, tc := range []struct {
		harness       store.Harness
		dir, id, want string
	}{
		{store.HarnessClaude, dir, chatA, claude}, {store.HarnessClaude, dir, chatB, ""}, {store.HarnessClaude, dir, "", ""},
		{store.HarnessClaude, plain, chatA, ""},
		{store.HarnessCodex, plain, chatB, codexFile(plain, chatB)}, {store.HarnessCodex, plain, chatA, ""},
	} {
		if got, err := Transcript(tc.harness, tc.dir, tc.id); err != nil || got != tc.want {
			t.Errorf("%s %q: %q, %v", tc.harness, tc.id, got, err)
		}
	}
	// A conversation can be written on in another folder. The newest file has all of it.
	moved := filepath.Join(dir, "projects", "-moved", chatA+".jsonl")
	putFile(t, moved, "")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(claude, old, old); err != nil {
		t.Fatal(err)
	}
	if got, err := Transcript(store.HarnessClaude, dir, chatA); err != nil || got != moved {
		t.Fatalf("%q, %v", got, err)
	}
}

// A lookup answers from one scan of the processes, however many conversations it is asked.
func TestLookupScansOnce(t *testing.T) {
	dir := t.TempDir()
	putFile(t, codexFile(dir, chatA), codexMeta(chatA, "/w"))
	putFile(t, codexFile(dir, chatB), codexMeta(chatB, "/w"))
	hold(t, codexFile(dir, chatA), os.O_WRONLY|os.O_APPEND)
	lookup := NewLookup()
	if got, err := lookup(store.HarnessCodex, dir, chatA); err != nil || got != os.Getpid() {
		t.Fatalf("open in %d, %v", got, err)
	}
	hold(t, codexFile(dir, chatB), os.O_WRONLY|os.O_APPEND)
	if got, err := lookup(store.HarnessCodex, dir, chatB); err != nil || got != 0 {
		t.Fatalf("scanned again: %d, %v", got, err)
	}
	if got, err := NewLookup()(store.HarnessCodex, dir, chatB); err != nil || got != os.Getpid() {
		t.Fatalf("a new lookup: %d, %v", got, err)
	}
}

// After the user went back to an earlier message Codex holds only a new file, named after the
// conversation and itself. What Codex 0.180.0 left on disk had this shape.
func TestCodexConversationAfterGoingBack(t *testing.T) {
	const part = "01a2b274-9981-77d2-86f7-6a42c36d6422"
	dir := t.TempDir()
	day := filepath.Join(dir, "sessions", "2026", "12", "26")
	first := filepath.Join(day, "rollout-2026-12-26T15-02-58-"+chatA+".jsonl")
	later := filepath.Join(day, "rollout-2026-12-26T15-05-15-"+chatA+"_"+part+".jsonl")
	putFile(t, first, codexMeta(chatA, "/w"))
	putFile(t, later, codexMeta(chatA, "/w"))
	hold(t, later, os.O_RDWR|os.O_APPEND)
	if got, err := CodexConversation(dir, os.Getpid(), "/w", ""); err != nil || got != chatA {
		t.Errorf("open: %q, %v", got, err)
	}
	if got, err := Transcript(store.HarnessCodex, dir, chatA); err != nil || filepath.Base(got) != filepath.Base(later) {
		t.Errorf("transcript: %q, %v", got, err)
	}
	for id, want := range map[string]int{chatA: os.Getpid(), part: 0} {
		if got, err := OpenIn(store.HarnessCodex, dir, id); err != nil || got != want {
			t.Errorf("open in %d, %v; want %d for %s", got, err, want, id)
		}
	}
	if _, over, err := TurnOver(later); err != nil || !over {
		t.Errorf("no turn runs right after it: %v, %v", over, err)
	}
	if _, over, err := TurnOver(first); err != nil || over {
		t.Errorf("a new conversation is over before its first turn: %v, %v", over, err)
	}
}
