package procfs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
)

// The kernel answers ESRCH for an entry opened before the process exited.
func TestProcessExitDuringReadIsReportedAsExit(t *testing.T) {
	cmd := exec.Command("sleep", "300")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := false
	reap := func() {
		if !reaped {
			reaped = true
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}
	t.Cleanup(reap)
	pid := cmd.Process.Pid
	cmdline, err := os.Open(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		t.Fatal(err)
	}
	defer cmdline.Close()
	reads := 0
	var readErr error
	_, err = reader{readDir: func(path string) ([]os.DirEntry, error) {
		if reads++; reads > 1 {
			return os.ReadDir(path)
		}
		reap()
		_, readErr = cmdline.Read(make([]byte, 1))
		return nil, readErr
	}}.ReadChildren(pid)
	if !errors.Is(readErr, syscall.ESRCH) || !Exited(readErr) {
		t.Fatalf("read of an exited process = %v, want ESRCH reported as an exit", readErr)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("children of an exited process = %v, want os.ErrNotExist", err)
	}
	if Exited(os.ErrPermission) || Exited(nil) {
		t.Fatal("an unreadable process was reported as exited")
	}
}
