package procfs

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestProcChildrenPreservesOrderAndDeduplicatesThreads(t *testing.T) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	var want []int
	for range 2 {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("cat")
		cmd.Stdin, cmd.Stdout = r, io.Discard
		if err := cmd.Start(); err != nil {
			r.Close()
			w.Close()
			t.Fatal(err)
		}
		r.Close()
		t.Cleanup(func() {
			w.Close()
			if err := cmd.Wait(); err != nil {
				t.Errorf("owned child exit: %v", err)
			}
		})
		want = append(want, cmd.Process.Pid)
	}
	duplicateThreads := reader{readDir: func(path string) ([]os.DirEntry, error) {
		entries, err := os.ReadDir(path)
		return append(entries, entries...), err
	}}
	for name, read := range map[string]func(int) ([]int, error){
		"public": ReadChildren, "duplicate-thread-list": duplicateThreads.ReadChildren,
	} {
		t.Run(name, func(t *testing.T) {
			children, err := read(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			var got []int
			for _, pid := range children {
				for _, owned := range want {
					if pid == owned {
						got = append(got, pid)
					}
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("ordered unique children = %v, want %v", got, want)
			}
		})
	}
}

func TestProcChildrenPreservesReadErrors(t *testing.T) {
	if _, err := ReadChildren(-1); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing process = %v, want os.ErrNotExist", err)
	}
	want := errors.New("unreadable task directory")
	if _, err := (reader{readDir: func(string) ([]os.DirEntry, error) {
		return nil, want
	}}).ReadChildren(os.Getpid()); !errors.Is(err, want) {
		t.Fatalf("read error = %v, want original error", err)
	}
}

func TestProcChildrenStableThreadSnapshot(t *testing.T) {
	pid := os.Getpid()
	release := make(chan struct{})
	exited := make(chan struct{})
	identity := make(chan int, 1)
	var start func()
	start = func() {
		goruntime.LockOSThread()
		if syscall.Gettid() == pid {
			defer goruntime.UnlockOSThread()
			go start()
			<-exited
			return
		}
		defer close(exited)
		identity <- syscall.Gettid()
		<-release
		// Exiting this goroutine while locked retires its actual Linux thread.
	}
	go start()
	tid := <-identity
	released := false
	defer func() {
		if !released {
			close(release)
		}
		<-exited
	}()
	task := filepath.Join("/proc", strconv.Itoa(pid), "task")
	var captured []os.DirEntry
	calls := 0
	proc := reader{readDir: func(path string) ([]os.DirEntry, error) {
		calls++
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		if captured == nil {
			found := false
			for _, entry := range entries {
				if entry.Name() == strconv.Itoa(tid) {
					found = true
				}
			}
			if !found {
				t.Fatal("kernel fixture TID missing before captured listing")
			}
			captured = entries
			close(release)
			released = true
			<-exited
			deadline := time.Now().Add(time.Second)
			for {
				_, err := os.Stat(filepath.Join(task, strconv.Itoa(tid)))
				if errors.Is(err, os.ErrNotExist) {
					break
				}
				if err != nil || time.Now().After(deadline) {
					t.Fatal("kernel fixture TID did not actually disappear")
				}
				time.Sleep(time.Millisecond)
			}
			if _, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid))); err != nil {
				t.Fatal("fixture process vanished with thread")
			}
			t.Logf("actual captured TID %d disappeared while process %d remained alive", tid, pid)
		}
		return entries, nil
	}}
	if _, err := proc.ReadChildren(pid); err != nil {
		t.Fatalf("THREAD_SNAPSHOT_UNRETRIED: %v", err)
	}
	if calls < 3 {
		t.Fatal("transient kernel thread snapshot was not retried to stability")
	}
	t.Run("exhausted-is-uncertainty", func(t *testing.T) {
		attempts := 0
		uncertain := reader{readDir: func(path string) ([]os.DirEntry, error) {
			attempts++
			if attempts > 8 {
				t.Fatal("thread snapshot retries are unbounded")
			}
			return captured, nil
		}}
		_, err := uncertain.ReadChildren(pid)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			t.Fatalf("THREAD_VANISH_MASQUERADES_AS_PROCESS_EXIT: %v", err)
		}
		if attempts < 2 {
			t.Fatal("exhausted snapshot was not retried")
		}
	})
}
