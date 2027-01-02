package tmux

import (
	"bufio"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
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

// viewingDaemon starts a daemon whose viewers watch session "a", and returns once they do.
func viewingDaemon(r *streamRig) *exec.Cmd {
	r.t.Helper()
	daemon := exec.Command(os.Args[0], "-test.run=^TestViewingProcess$")
	daemon.Env = append(os.Environ(), viewingEnv+"="+r.Dir())
	out, err := daemon.StdoutPipe()
	if err != nil {
		r.t.Fatal(err)
	}
	if err := daemon.Start(); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _, _ = daemon.Process.Kill(), daemon.Wait() })
	if said, err := bufio.NewReader(out).ReadString('\n'); err != nil || said != "viewing\n" {
		r.t.Fatalf("the daemon said %q (%v)", said, err)
	}
	return daemon
}

// clientsEnd waits until tmux has no client left.
func clientsEnd(r *streamRig, round int) {
	r.t.Helper()
	r.wait("the clients' end", func() bool {
		left, err := r.ask(context.Background(), "list-clients", "-F", "#{client_name}")
		if err != nil {
			r.t.Fatalf("round %d: the daemon was killed, and tmux is gone: %v", round, err)
		}
		return strings.TrimSpace(left) == ""
	})
}

// A daemon that is killed cannot detach its viewers. tmux goes on, and their clients end
// by themselves, also where the program writes all the time.
func TestAKilledDaemonLeavesTheServer(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("respawn-pane", "-k", "-t", exactPane("a"), "exec yes 0123456789012345678901234567890123456789")
	server := r.run("display-message", "-p", "#{pid}")
	for round := range 12 {
		daemon := viewingDaemon(r)
		time.Sleep(time.Duration(50+rand.IntN(200)) * time.Millisecond)
		_, _ = daemon.Process.Kill(), daemon.Wait()
		clientsEnd(r, round)
		if now := r.run("display-message", "-p", "#{pid}"); now != server {
			t.Fatalf("round %d: tmux is %s and not %s", round, now, server)
		}
	}
}

// The crash of tmux that the test above looks for takes luck. What keeps it away does not: until
// tmux has let go of the clients of a killed daemon, somebody holds the other ends of their
// pipes, so that tmux sees neither end. tmux stands still here, for a look at that moment.
func TestTheViewersPipesOutliveAKilledDaemon(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("respawn-pane", "-k", "-t", exactPane("a"), "exec yes 0123456789012345678901234567890123456789")
	server, err := strconv.Atoi(r.run("display-message", "-p", "#{pid}"))
	if err != nil {
		t.Fatal(err)
	}
	daemon := viewingDaemon(r)
	clients := strings.Fields(r.run("list-clients", "-F", "#{client_pid}"))
	if len(clients) != 6 {
		t.Fatalf("tmux has the clients %q", clients)
	}
	var inputs, outputs []string
	for _, pid := range clients {
		for fd, pipes := range map[string]*[]string{"0": &inputs, "1": &outputs} {
			pipe, err := os.Readlink(filepath.Join("/proc", pid, "fd", fd))
			if err != nil || !strings.HasPrefix(pipe, "pipe:") {
				t.Fatalf("file %s of client %s is %q (%v)", fd, pid, pipe, err)
			}
			*pipes = append(*pipes, pipe)
		}
	}
	if err := syscall.Kill(server, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	goOn := func() { _ = syscall.Kill(server, syscall.SIGCONT) }
	defer goOn()
	_, _ = daemon.Process.Kill(), daemon.Wait()
	r.wait("the end of the clients' processes", func() bool {
		return !slices.ContainsFunc(clients, func(pid string) bool {
			_, err := os.Readlink(filepath.Join("/proc", pid, "fd", "0")) // a zombie has none
			return err == nil
		})
	})
	held := pipeEnds(t)
	for i := range clients {
		if !held[inputs[i]+" w"] || !held[outputs[i]+" r"] {
			t.Errorf("client %s is gone, and tmux sees the end of its input (%v) or output (%v)",
				clients[i], !held[inputs[i]+" w"], !held[outputs[i]+" r"])
		}
	}
	goOn()
	clientsEnd(r, 0)
	r.wait("the end of the keepers", func() bool {
		held := pipeEnds(t)
		return !slices.ContainsFunc(append(inputs, outputs...), func(pipe string) bool { return held[pipe+" r"] || held[pipe+" w"] })
	})
}

// pipeEnds are the ends of pipes that the user's processes hold, such as "pipe:[123] w".
func pipeEnds(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("/proc/[0-9]*/fd/*")
	if err != nil {
		t.Fatal(err)
	}
	ends := map[string]bool{}
	for _, file := range files {
		pipe, err := os.Readlink(file)
		if err != nil || !strings.HasPrefix(pipe, "pipe:") {
			continue // gone, another user's, or no pipe
		}
		if info, err := os.Lstat(file); err == nil { // the link's mode says how it is open
			if info.Mode()&0o400 != 0 {
				ends[pipe+" r"] = true
			}
			if info.Mode()&0o200 != 0 {
				ends[pipe+" w"] = true
			}
		}
	}
	return ends
}
