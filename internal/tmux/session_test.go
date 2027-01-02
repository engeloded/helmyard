package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

func (r *rig) start(name, run string, argv ...string) error {
	if len(argv) == 0 {
		argv = []string{"/bin/cat"}
	}
	return r.Start(ctx, NewSession{Name: name, RunID: run, Cwd: r.Dir(), Argv: argv})
}

func (r *rig) session(name string) (Session, bool) {
	r.t.Helper()
	s, found, err := r.Session(ctx, name)
	if err != nil {
		r.t.Fatal(err)
	}
	return s, found
}

func TestStartMarksTheSessionAndItsPane(t *testing.T) {
	r := newRig(t)
	if _, found := r.session("a"); found {
		t.Fatal("found a session without a server")
	}
	if err := r.start("ab", "run-1"); err != nil {
		t.Fatal(err)
	}
	s, found := r.session("ab")
	pane, ok := s.AgentPane()
	if !found || !ok || s.RunID != "run-1" || pane.PID <= 0 {
		t.Fatalf("%+v", s)
	}
	if _, found := r.session("a"); found {
		t.Fatal("a prefix of the name was accepted")
	}
	// A pane the user splits off belongs to the session, but is not the agent's.
	r.run("split-window", "-t", exactPane("ab"), "cat")
	s, _ = r.session("ab")
	if again, ok := s.AgentPane(); len(s.Panes) != 2 || !ok || again != pane {
		t.Fatalf("%+v", s)
	}
}

func TestStartNeverReplacesASession(t *testing.T) {
	r := newRig(t)
	if err := r.start("a", "run-1"); err != nil {
		t.Fatal(err)
	}
	before, _ := r.session("a")
	if err := r.start("a", "run-2"); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v", err)
	}
	if after, _ := r.session("a"); after.RunID != "run-1" || !slices.Equal(after.Panes, before.Panes) {
		t.Fatalf("before %+v, after %+v", before, after)
	}
}

func TestKillSparesAnotherRun(t *testing.T) {
	r := newRig(t)
	for _, name := range []string{"a", "ab"} {
		if err := r.start(name, "run-1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Kill(ctx, "a", "run-0"); err != nil {
		t.Fatal(err)
	}
	if _, found := r.session("a"); !found {
		t.Fatal("killed another run's session")
	}
	for range 2 { // the second finds nothing to do
		if err := r.Kill(ctx, "a", "run-1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, found := r.session("a"); found {
		t.Fatal("still there")
	}
	if all, err := r.Sessions(ctx); err != nil || len(all) != 1 || all[0].Name != "ab" {
		t.Fatalf("%+v %v", all, err)
	}
	// The server stays after its last session.
	if err := r.Kill(ctx, "ab", "run-1"); err != nil {
		t.Fatal(err)
	}
	if all, err := r.Sessions(ctx); err != nil || len(all) != 0 {
		t.Fatalf("%+v %v", all, err)
	}
	r.run("show-options", "-g", "exit-empty")
}

func TestASilentServerIsNotAMissingSession(t *testing.T) {
	r := newRig(t)
	if err := r.start("a", "run-1"); err != nil {
		t.Fatal(err)
	}
	hidden := r.Socket() + ".hidden"
	if err := os.Rename(r.Socket(), hidden); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Session(ctx, "a"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
	if err := r.start("b", "run-2"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("a second server was started beside the first: %v", err)
	}
	if err := os.Rename(hidden, r.Socket()); err != nil {
		t.Fatal(err)
	}
	r.run("kill-server")
	if _, found := r.session("a"); found {
		t.Fatal("found after the server ended")
	}
	if err := r.start("a", "run-3"); err != nil {
		t.Fatalf("no new server: %v", err)
	}
}

// Two sessions that are resumed at once: one looks for the server just before the other starts it.
func TestAServerThatStartsDuringTheQuestionIsFound(t *testing.T) {
	r := newRig(t)
	if err := r.start("a", "run-1"); err != nil {
		t.Fatal(err)
	}
	hidden := r.Socket() + ".hidden"
	if err := os.Rename(r.Socket(), hidden); err != nil {
		t.Fatal(err)
	}
	// The socket file is there as soon as the first question has failed.
	late := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\n" + quote(r.bin) + " \"$@\"\nstatus=$?\n" +
		"[ ! -e " + quote(hidden) + " ] || mv " + quote(hidden) + " " + quote(r.Socket()) + "\nexit $status\n"
	if err := os.WriteFile(late, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	r.bin = late
	if _, found := r.session("a"); !found {
		t.Fatal("the session of a server that just started was not found")
	}
}

// Cancelled in the pause before the server is asked again.
func TestACancelledWaitForASilentServerSaysSo(t *testing.T) {
	r := newRig(t)
	if err := r.start("a", "run-1"); err != nil {
		t.Fatal(err)
	}
	hidden := r.Socket() + ".hidden"
	if err := os.Rename(r.Socket(), hidden); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(hidden, r.Socket()) })
	waiting, cancel := context.WithCancel(ctx)
	r.pause = func(time.Duration) <-chan time.Time { cancel(); return nil }
	if _, _, err := r.Session(waiting, "a"); !errors.Is(err, context.Canceled) || !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

func TestACancelledQuestionProvesNothing(t *testing.T) {
	r := newRig(t)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := r.Session(cancelled, "a"); err == nil {
		t.Fatal("took a cancelled question for an answer")
	}
}

func TestListsSocket(t *testing.T) {
	const table = "Num RefCount\n0000: 00000002 00000000 00010000 0001 01 99 /run/x/tmux.sock\n0000: 3 0 0 1 3 98\n"
	if !listsSocket(table, "/run/x/tmux.sock") || listsSocket(table, "/run/x/tmux") || listsSocket(table, "x/tmux.sock") {
		t.Fatal("matched the wrong socket")
	}
}

func TestNetstatOfMacOS(t *testing.T) {
	const table = "Active LOCAL (UNIX) domain sockets\n" +
		"Address          Type   Recv-Q Send-Q            Inode             Conn             Refs          Nextref Addr\n" +
		"5f0c1d2e3a4b5c6d stream      0      0 6a7b8c9d0e1f2a3b                0                0                0 /Users/me/my data/run/tmux.sock\n" +
		"5f0c1d2e3a4b5c6e stream      0      0                0 5f0c1d2e3a4b5c6d                0                0\n"
	for path, want := range map[string]bool{"/Users/me/my data/run/tmux.sock": true, "/Users/me/my data/run/tmux": false, "/other/tmux.sock": false} {
		if got, err := netstatLists(table, path); err != nil || got != want {
			t.Errorf("%s: %v, %v", path, got, err)
		}
	}
	if _, err := netstatLists("", "/x"); err == nil {
		t.Error("no list is no proof")
	}
}

// tmux expands formats in titles and folders, and #(...) runs a command.
func TestNoTextIsRunAsACommand(t *testing.T) {
	r := newRig(t)
	mark := filepath.Join(r.Dir(), "ran")
	evil := "#(touch " + mark + ") #S '"
	cwd := filepath.Join(r.Dir(), "#(touch ran)")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	err := r.Start(ctx, NewSession{Name: "a", RunID: "run-1", Cwd: cwd, Title: evil, Argv: []string{"/bin/sh", "-c", "pwd; cat"}})
	if err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_name}", evil)
	r.shows("a", cwd)
	if err := r.SetTitle(ctx, "a", "-x "+evil); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_name}", "-x "+evil)
	time.Sleep(200 * time.Millisecond) // tmux runs such commands in the background
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("the title was run")
	}
	if err := r.SetTitle(ctx, "gone", "x"); err != nil {
		t.Fatal(err)
	}
}

// tmux takes an argument that ends in a semicolon for the end of its command.
func TestASemicolonAtTheEndIsText(t *testing.T) {
	r := newRig(t)
	for i, end := range []string{";", `\;`, ";;", " ;"} {
		name, text := "s"+string(rune('a'+i)), "x"+end
		cwd := filepath.Join(r.Dir(), text)
		if err := os.Mkdir(cwd, 0o700); err != nil {
			t.Fatal(err)
		}
		err := r.Start(ctx, NewSession{Name: name, RunID: "run-1", Cwd: cwd, Title: text,
			Argv: []string{"/bin/sh", "-c", `printf '%s|' "$PWD" "$@"; exec cat`, "sh", text, "kill-server", ";", "last"}})
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		// Since tmux 3.8 this doubles a backslash in the name too, as rename-window does below.
		r.wait("the name "+text, func() bool {
			got := r.run("display-message", "-p", "-t", exactPane(name), "#{window_name}")
			return got == text || got == strings.ReplaceAll(text, `\`, `\\`)
		})
		r.shows(name, cwd+"|"+text+"|kill-server|;|last|")
		if err := r.SetTitle(ctx, name, "y"+end); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		// This command doubles a backslash in the name, wherever it stands.
		r.until(name, "#{window_name}", "y"+strings.ReplaceAll(end, `\`, `\\`))
	}
}

func TestTheServerDoesNotInheritASession(t *testing.T) {
	r := newRig(t)
	t.Setenv(RunEnv, "outer")
	t.Setenv("TMUX", "/elsewhere,1,0")
	if err := r.start("a", "run-1", "/bin/sh", "-c", `echo "run=$SESSIONBAY_RUN_ID."; cat`); err != nil {
		t.Fatal(err)
	}
	r.shows("a", "run=.")
}

// Scrolled-off lines come along and wrapped ones are whole, but the history from before a
// full-screen program does not pass for its text.
func TestReadText(t *testing.T) {
	r := newRig(t)
	long := strings.Repeat("wrapped-", 20) + "end"
	r.shell("a", `bash -c 'echo first; echo `+long+`; seq 20; printf done; read; printf "\033[?1049h\033[Hfull screen"; read'`)
	textWith := func(last string, screenOnly bool) string {
		t.Helper()
		var text Text
		r.wait(last, func() bool {
			var err error
			if text, err = r.ReadText(ctx, "a", false); err != nil {
				t.Fatal(err)
			}
			return strings.HasSuffix(text.Text, last)
		})
		if text.ScreenOnly != screenOnly {
			t.Fatalf("screen only %v: %q", text.ScreenOnly, text.Text)
		}
		return text.Text
	}
	if shell := textWith("\ndone", false); !strings.HasPrefix(shell, "first\n"+long+"\n1\n2\n") {
		t.Fatalf("the scrollback is missing or broken: %q", shell)
	}
	r.run("send-keys", "-t", exactPane("a"), "Enter")
	if text := textWith("full screen", true); strings.Contains(text, "first") {
		t.Fatalf("holds older output: %q", text)
	}
	if _, err := r.ReadText(ctx, "gone", false); !errors.Is(err, ErrGone) {
		t.Fatalf("got %v", err)
	}
}

func TestNewRefusesABadFolder(t *testing.T) {
	for _, dir := range []string{"", "relative", "/" + strings.Repeat("x", maxSocketPath), "/a\nb"} {
		if _, err := New(Options{Dir: dir}); err == nil {
			t.Errorf("accepted %q", dir)
		}
	}
}

// What systemd logs about the scope must not depend on any session.
func TestScopeArgs(t *testing.T) {
	args := scopeArgs([]string{"/usr/bin/tmux", "start-server"})
	if !slices.Contains(args, "--description=sessionbay terminal server") || !slices.Contains(args, "--slice=sessionbay-sessions.slice") ||
		!slices.Equal(args[len(args)-3:], []string{"--", "/usr/bin/tmux", "start-server"}) {
		t.Fatalf("%q", args)
	}
}

// A service can be started without any locale. tmux then answers in ASCII, with an
// underscore for each tab and each other character.
func TestAnswersWithoutALocale(t *testing.T) {
	for _, key := range []string{"LANG", "LC_ALL", "LC_CTYPE"} {
		t.Setenv(key, "")
	}
	r := newRig(t)
	if err := r.start("a", "run-1", "/bin/sh", "-c", "echo '❯ שלום'; exec cat"); err != nil {
		t.Fatal(err)
	}
	if s, found := r.session("a"); !found || s.RunID != "run-1" {
		t.Fatalf("%+v", s)
	}
	var got Text
	r.wait("the text", func() bool {
		var err error
		if got, err = r.ReadText(ctx, "a", false); err != nil {
			t.Fatal(err)
		}
		return got.Text != ""
	})
	if got.Text != "❯ שלום" {
		t.Fatalf("got %q", got.Text)
	}
}
