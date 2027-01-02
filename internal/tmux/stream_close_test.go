package tmux

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Viewers that leave while the program writes take nothing with them. tmux up to 3.8b ends, and
// every session with it, where in one round it sees the end of a control client's input, then
// output of a pane, and then room for older output that still waits for that client. Here the
// server is stopped until all of these are there. In which order it then sees them is the
// kernel's matter, hence several viewers and rounds.
func TestStreamsLeaveABusyPaneWithoutEndingTheServer(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.view(80, 24) // keeps up, so that tmux goes on reading the pane
	server := r.run("display-message", "-p", "#{pid}")
	pid, err := strconv.Atoi(server)
	if err != nil {
		t.Fatal(err)
	}
	for round := range 5 {
		leaveAtOnce(r, pid)
		if now, err := r.ask(context.Background(), "display-message", "-p", "#{pid}"); err != nil || now != server+"\n" {
			t.Fatalf("round %d: the viewers left, and tmux is %q and not %s (%v)", round, now, server, err)
		}
	}
}

// leaveAtOnce has viewers fall behind, and lets them go while the server with this pid is stopped.
func leaveAtOnce(r *streamRig, pid int) {
	r.t.Helper()
	viewers := make([]*Stream, 6)
	for i := range viewers {
		s, err := r.Stream(context.Background(), "a", StreamOptions{Cols: 80, Rows: 24})
		if err != nil {
			r.t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		viewers[i] = s
	}
	for _, s := range viewers {
		s.queue.mu.Lock() // holds the reader, so that output waits in tmux
	}
	release := func() {
		for _, s := range viewers {
			s.queue.mu.Unlock()
		}
	}
	start := time.Now()
	r.print(strings.Repeat("0123456789012345678901234567890123456789\r\n", 6000))
	time.Sleep(30 * time.Millisecond) // the viewer that keeps up has all of it
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		release()
		r.t.Fatal(err)
	}
	for _, s := range viewers {
		s.leave()
	}
	time.Sleep(50 * time.Millisecond)
	if err := os.WriteFile(r.feed, []byte("more"), 0); err != nil {
		r.t.Error(err)
	}
	time.Sleep(50 * time.Millisecond)
	release()
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(pid, syscall.SIGCONT); err != nil {
		r.t.Fatal(err)
	}
	if took := time.Since(start); took > streamPauseAfter*time.Second {
		r.t.Logf("after %v tmux drops what waited, so this round shows nothing", took)
	}
}

// recorded is the input of a control client that is not there.
type recorded struct {
	strings.Builder
	closed chan struct{}
}

func (r *recorded) Close() error {
	close(r.closed)
	return nil
}

// A server that stalls holds the client's output open, also once the client is killed.
func TestStreamClosesWhileTheServerStalls(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	s, err := r.Stream(context.Background(), "a", StreamOptions{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(r.run("display-message", "-p", "#{pid}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Kill(pid, syscall.SIGCONT) }()
	closed := make(chan struct{})
	go func() {
		_ = s.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(streamEnd + 10*time.Second):
		t.Fatal("Close waits for a server that stalls")
	}
}

// A write that waits for a stalled server holds the lock of all writes, also the reader's: Close
// has to end it, or it can wait for ever.
func TestStreamCloseEndsAWriteToAStalledServer(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	s, err := r.Stream(context.Background(), "a", StreamOptions{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(r.run("display-message", "-p", "#{pid}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Kill(pid, syscall.SIGCONT) }()
	wrote := make(chan error, 1)
	go func() { wrote <- s.send(strings.Repeat("has-session\n", 1<<20)) }() // more than a pipe holds
	select {
	case err := <-wrote:
		t.Fatalf("the write did not wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	// Close can itself wait where this fails: the server has to go on then, for the test to end.
	go func() { _ = s.Close() }()
	select {
	case err := <-wrote:
		if err == nil {
			t.Fatal("the write says that all of it was taken")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the write still waits after Close")
	}
}

// A client detaches before its input ends: the other way round can end tmux, see above.
func TestStreamDetachesBeforeItsInputEnds(t *testing.T) {
	in := &recorded{closed: make(chan struct{})}
	done := make(chan struct{})
	(&Stream{stdin: in, done: done}).leave()
	select {
	case <-in.closed:
		t.Fatal("the input ended while the client was still there")
	case <-time.After(100 * time.Millisecond):
	}
	close(done)
	<-in.closed
	if got := in.String(); got != "detach-client\n" {
		t.Fatalf("the client was told %q", got)
	}
}

// Nothing that a viewer types is part of a command but as the numbers of its bytes.
func TestStreamInputCannotLeaveItsCommand(t *testing.T) {
	in := &recorded{}
	c := &Stream{stdin: in, marks: (&control{nonce: "N"}).mark}
	typed := "' ; kill-server ; '\nkill-server\n\"#{pid}\" $HOME }"
	if err := c.sendInputLocked("%1", inputCommands("%1", []byte(typed))); err != nil {
		t.Fatal(err)
	}
	want := regexp.MustCompile(`^display-message -p 'sessionbay-stream-N input'\n` +
		`if-shell -F -t %1 '[^'\n]*' 'send-keys -X -t %1 cancel'\n` +
		`send-keys -t %1 -H( [0-9a-f]{2})+\ndisplay-message -p 'sessionbay-stream-N sent'\n$`)
	if got := in.String(); !want.MatchString(got) {
		t.Fatalf("tmux is told %q", got)
	}
}
