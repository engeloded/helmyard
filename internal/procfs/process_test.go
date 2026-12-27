package procfs

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func start(t *testing.T, env string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	return cmd
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}

func TestTree(t *testing.T) {
	cmd := start(t, "A=1", "sh", "-c", "sleep 60 & wait")
	waitFor(t, "the child", func() bool {
		tree, err := Tree(cmd.Process.Pid)
		return err == nil && len(tree) == 2 && tree[0].PID == cmd.Process.Pid
	})
}

func TestAReusedPidIsNotTheSameProcess(t *testing.T) {
	stat, err := ReadStat(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if alive, err := stat.Process.Alive(); err != nil || !alive {
		t.Fatalf("own process: %v %v", alive, err)
	}
	other := Process{PID: stat.PID, Start: stat.Start + 1}
	if alive, err := other.Alive(); err != nil || alive {
		t.Fatalf("another start: %v %v", alive, err)
	}
	if err := other.signal(syscall.SIGKILL); err != nil { // would end this test
		t.Fatal(err)
	}
}

func TestStartedAt(t *testing.T) {
	before := time.Now()
	stat, err := ReadStat(start(t, "", "sleep", "60").Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	at, err := stat.StartedAt()
	if err != nil || at.Before(before.Add(-time.Second)) || at.After(time.Now().Add(time.Second)) {
		t.Fatalf("%v, %v; started after %v", at, err, before)
	}
}
