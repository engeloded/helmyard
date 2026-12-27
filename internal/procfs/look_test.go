package procfs

import (
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestLookAtAProcess(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	cmd.Env = []string{"SECRET=x", "WANTED=a=b", "EMPTY="}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = cmd.Process.Kill(), cmd.Wait() })
	pid := cmd.Process.Pid
	// The kernel shows the environment a moment after the start.
	var got map[string]string
	var err error
	for range 500 {
		if got, err = Variables(pid, "WANTED", "MISSING"); len(got) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err != nil || len(got) != 1 || got["WANTED"] != "a=b" {
		t.Errorf("variables: %d of them, %v", len(got), err)
	}
	if args, err := Args(pid); err != nil || !slices.Equal(args, []string{"sleep", "60"}) {
		t.Errorf("args: %q, %v", args, err)
	}
	if name, err := Program(pid); err != nil || name == "" {
		t.Errorf("program: %q, %v", name, err)
	}
	seen := false
	if err := Walk(os.Getpid(), func(p int) bool { seen = seen || p == pid; return false }); err != nil || !seen {
		t.Errorf("walk found it: %v, %v", seen, err)
	}
}
