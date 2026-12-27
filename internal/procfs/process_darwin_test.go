package procfs

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const helperEnv = "PROCFS_TEST_HELPER"

// The programs of macOS keep their environment back, so the marked processes here are this
// test program. A stubborn one does not end when asked, and has a protected one below it.
func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) != "" {
		signal.Ignore(syscall.SIGTERM)
		if err := exec.Command("/bin/sleep", "60").Run(); err != nil {
			os.Exit(1)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func helper(t *testing.T, mark string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), helperEnv+"=1", mark)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	return cmd
}

func TestEndFindsAStubbornProcessAndAProtectedOne(t *testing.T) {
	value := t.Name() + time.Now().String()
	cmd := helper(t, "PROCFS_TEST="+value)
	find := func() ([]Process, error) { return WithEnv("PROCFS_TEST", value) }
	waitFor(t, "both processes", func() bool {
		found, err := find()
		return err == nil && len(found) == 2 && slices.ContainsFunc(found, func(p Process) bool { return p.PID == cmd.Process.Pid })
	})
	if part, err := WithEnv("PROCFS_TEST", value[:len(value)-1]); err != nil || len(part) != 0 {
		t.Fatalf("matched part of a value: %v, %v", part, err)
	}
	if err := End(context.Background(), 200*time.Millisecond, find); err != nil {
		t.Fatal(err)
	}
}

// The real watch has to see a shell that leads its own session before it ends, since what it
// leaves behind has no visible parent and no visible mark.
func TestTheWatchFindsWhatAShellLeftBehind(t *testing.T) {
	root := exec.Command("/bin/bash", "-c", `sleep 1
/usr/bin/perl -MPOSIX -e 'POSIX::setsid(); exec @ARGV' /bin/bash -c '/bin/bash -c "while :; do sleep 1; done" & sleep 0.5'
sleep 60`)
	root.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := root.Start(); err != nil {
		t.Fatal(err)
	}
	k := NewKin("PROCFS_TEST_RUN", t.TempDir()+"/kin.json")
	// As where System Integrity Protection is on, also on a machine of CI, where it is off.
	k.classify = func(int, string, string) (marked, hidden bool) { return false, true }
	if err := k.Follow("run", root.Process.Pid); err != nil {
		t.Fatal(err)
	}
	find := func() ([]Process, error) { return k.Of("run") }
	t.Cleanup(func() {
		go func() { _ = root.Wait() }()
		if err := End(context.Background(), time.Second, find); err != nil {
			t.Error(err)
		}
	})
	time.Sleep(3 * time.Second) // nobody but the watch looks meanwhile
	found, err := find()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range found {
		if stat, err := ReadStat(p.PID); err == nil && stat.Parent == 1 {
			return
		}
	}
	t.Fatalf("the script is not among %v", found)
}

func TestNoRequestIsLeftForAnEndedProcess(t *testing.T) {
	kq, err := unix.Kqueue()
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(kq)
	cmd := exec.Command("/bin/sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	stat, statErr := ReadStat(pid)
	k := &Kin{runs: map[string]kinRun{"run": {pid: {Start: stat.Start}}}}
	_, added := k.register(kq, map[Process]bool{})
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if statErr != nil || !added {
		t.Fatal(statErr, added)
	}
	if err := await(kq, unix.NsecToTimespec(int64(5*time.Second))); err != nil {
		t.Fatal(err)
	}
	var change unix.Kevent_t
	unix.SetKevent(&change, pid, unix.EVFILT_PROC, unix.EV_DELETE)
	if _, err := unix.Kevent(kq, []unix.Kevent_t{change}, nil, nil); !errors.Is(err, unix.ENOENT) {
		t.Fatalf("a request was left: %v", err)
	}
}
