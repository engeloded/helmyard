package harness

import (
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/engeloded/sessionbay/internal/procfs"
)

func TestClaudeNow(t *testing.T) {
	dir := t.TempDir()
	put := func(pid int, body string) {
		t.Helper()
		stat, err := procfs.ReadStat(pid)
		if err != nil {
			t.Fatal(err)
		}
		putFile(t, claudeFile(dir, pid), fmt.Sprintf(`{"procStart":%q,%s}`, ClaudeStart(stat.Process), body))
	}
	child := func() *exec.Cmd {
		t.Helper()
		cmd := exec.Command("sleep", "60")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd
	}
	one, two, ended := child(), child(), child()
	put(os.Getpid(), `"sessionId":"a","status":"shell","statusUpdatedAt":5`)
	put(one.Process.Pid, `"sessionId":"b","status":"busy","statusUpdatedAt":9`)
	put(two.Process.Pid, `"sessionId":"b","status":"idle","statusUpdatedAt":7`)
	put(ended.Process.Pid, `"sessionId":"c","status":"later","statusUpdatedAt":1`)

	got := ClaudeNow(dir)
	if len(got) != 3 || got["a"].Status != "shell" || got["b"].Status != "busy" || got["c"].Status != "later" {
		t.Fatalf("now: %+v", got)
	}
	_ = ended.Process.Kill()
	_ = ended.Wait()
	if got = ClaudeNow(dir); len(got) != 2 {
		t.Fatalf("the file of an ended process stays behind: %+v", got)
	}
}

func TestClaudeStopped(t *testing.T) {
	if !ClaudeStopped([]byte(`{"type":"user","message":{"role":"user","content":"[Request interrupted by user]"}}`)) {
		t.Error("an interrupted turn")
	}
	if ClaudeStopped([]byte(`{"type":"user","message":{"role":"user","content":"what is [Request interrupted by user]?"}}`)) {
		t.Error("words about it")
	}
}
