package tmux

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// viewingEnv has TestViewingProcess view session "a" of the server in this folder.
const viewingEnv = "SESSIONBAY_TEST_VIEWS_IN"

// TestViewingProcess is no test: it is a daemon with viewers, for the next one to kill.
func TestViewingProcess(t *testing.T) {
	dir := os.Getenv(viewingEnv)
	if dir == "" {
		return
	}
	s, err := New(Options{Dir: dir, NoSystemd: true})
	if err != nil {
		t.Fatal(err)
	}
	for range 6 {
		stream, err := s.Stream(context.Background(), "a", StreamOptions{Cols: 80, Rows: 24})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				if _, err := stream.Next(); err != nil {
					return
				}
			}
		}()
	}
	fmt.Println("viewing")
	select {}
}

// A daemon that is killed cannot detach its viewers. tmux goes on, and their clients end
// by themselves, also where the program writes all the time.
func TestAKilledDaemonLeavesTheServer(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("respawn-pane", "-k", "-t", exactPane("a"), "exec yes 0123456789012345678901234567890123456789")
	server := r.run("display-message", "-p", "#{pid}")
	for round := range 5 {
		daemon := exec.Command(os.Args[0], "-test.run=^TestViewingProcess$")
		daemon.Env = append(os.Environ(), viewingEnv+"="+r.Dir())
		out, err := daemon.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := daemon.Start(); err != nil {
			t.Fatal(err)
		}
		said, err := bufio.NewReader(out).ReadString('\n')
		time.Sleep(200 * time.Millisecond)
		_ = daemon.Process.Kill()
		_ = daemon.Wait()
		if err != nil || said != "viewing\n" {
			t.Fatalf("round %d: the daemon said %q (%v)", round, said, err)
		}
		r.wait("the clients' end", func() bool {
			left, err := r.ask(context.Background(), "list-clients", "-F", "#{client_name}")
			if err != nil {
				t.Fatalf("round %d: the daemon was killed, and tmux is gone: %v", round, err)
			}
			return strings.TrimSpace(left) == ""
		})
		if now := r.run("display-message", "-p", "#{pid}"); now != server {
			t.Fatalf("round %d: tmux is %s and not %s", round, now, server)
		}
	}
}
