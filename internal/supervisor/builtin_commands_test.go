package supervisor

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not in time: %s", what)
		}
	}
}

// programAt is a program of that name which runs the script, and the PATH for it.
func programAt(t *testing.T, name, script string) (path string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	tmux, err := exec.LookPath("tmux") // on a Mac it is Homebrew's
	if err != nil {
		t.Fatal(err)
	}
	return dir + ":/usr/bin:/bin:" + filepath.Dir(tmux)
}

func TestBuiltinCommandsAreReadOnceForABuild(t *testing.T) {
	path := programAt(t, "claude", "")
	rules, file := harness.RulesOf(store.HarnessClaude), filepath.Join(t.TempDir(), "builtin.json")
	list := []harness.Command{{Name: "/mcp", Description: "Manage"}}
	var reads atomic.Int32
	var fails atomic.Bool
	goOn := make(chan struct{})
	start := func() *builtinCommands {
		return &builtinCommands{path: file, read: func(harness.CommandRules, string, string, string) ([]harness.Command, error) {
			reads.Add(1)
			<-goOn
			if fails.Load() {
				return nil, errors.New("no list")
			}
			return list, nil
		}}
	}
	b := start()
	for range 3 { // nobody waits, and it is read once
		if got, loading := b.get(rules, "claude", path); got != nil || !loading {
			t.Fatalf("while it is read: %+v %v", got, loading)
		}
	}
	goOn <- struct{}{}
	done := func() bool { _, loading := b.get(rules, "claude", path); return !loading }
	eventually(t, "the list", done)
	for _, b := range []*builtinCommands{b, start()} { // also when the daemon starts again
		if got, loading := b.get(rules, "claude", path); !reflect.DeepEqual(got, list) || loading || reads.Load() != 1 {
			t.Fatalf("%+v %v after %d reads", got, loading, reads.Load())
		}
	}

	// Another build that cannot be read keeps the list of the one before, and is tried again only by the next daemon.
	fails.Store(true)
	path = programAt(t, "claude", "# another\n")
	if got, loading := b.get(rules, "claude", path); !reflect.DeepEqual(got, list) || !loading {
		t.Fatalf("a new build: %+v %v", got, loading)
	}
	goOn <- struct{}{}
	eventually(t, "the failure", done)
	if got, _ := b.get(rules, "claude", path); !reflect.DeepEqual(got, list) || reads.Load() != 2 {
		t.Fatalf("%+v after %d reads", got, reads.Load())
	}
	fails.Store(false)
	b = start()
	if _, loading := b.get(rules, "claude", path); !loading {
		t.Fatal("the next daemon does not try")
	}
	goOn <- struct{}{}
	eventually(t, "the list of the new build", done)
}

func TestProgramsAreReadOneAtATimeWhenChatIsOpen(t *testing.T) {
	started, goOn := make(chan string, 9), make(chan struct{})
	b := &builtinCommands{path: filepath.Join(t.TempDir(), "builtin.json"), read: func(_ harness.CommandRules, name, _, _ string) ([]harness.Command, error) {
		started <- name
		<-goOn
		return []harness.Command{{Name: "/mcp"}}, nil
	}}
	path := programAt(t, "claude", "") + ":" + programAt(t, "codex", "")
	program := func(name string) func() (string, string, error) {
		return func() (string, string, error) { return name, path, nil }
	}
	claude, codex := harness.RulesOf(store.HarnessClaude), harness.RulesOf(store.HarnessCodex)
	for range 3 {
		b.look(claude, program("claude"))
		b.look(codex, program("codex"))
	}
	first := <-started
	select {
	case <-started:
		t.Fatal("two at a time")
	case <-time.After(200 * time.Millisecond):
	}
	goOn <- struct{}{}
	if second := <-started; second == first {
		t.Fatalf("%s was read twice", first)
	}
	goOn <- struct{}{}
	for name, rules := range map[string]harness.CommandRules{"claude": claude, "codex": codex} {
		eventually(t, "each list", func() bool {
			got, loading := b.get(rules, name, path)
			return len(got) == 1 && !loading
		})
	}
	if len(started) > 0 {
		t.Error("one was read again")
	}
}

// A wrapper can do anything when it is started with an empty home, so the usual program is read.
func TestTheProgramBelowAWrapperIsRead(t *testing.T) {
	r := newRig(t)
	for command, want := range map[string]string{"": "claude", "/opt/claude": "/opt/claude", "/opt/router": "claude"} {
		spec := AgentSpec{Harness: store.HarnessClaude}
		if command != "" {
			spec.Command = []string{command, "--stay"}
		}
		if got, _ := r.programOf(spec); got != want {
			t.Errorf("%q: %q, want %q", command, got, want)
		}
	}
}

func TestAListIsWholeOnlyWhenItHasComeRound(t *testing.T) {
	box := "────────────\n❯ \n────────────\n"
	first, second := "  /a   One\n  /b   Two\n", "  /b   Two\n  /c   Three\n"
	stopped := errors.New("no more time")
	go1 := func(views ...string) ([]harness.Command, error) {
		n := 0
		return goThrough(func(args ...string) (string, error) {
			if args[0] != "capture-pane" {
				return "", nil
			}
			if n++; n > len(views) {
				return "", stopped
			}
			return box + views[n-1], nil
		})
	}
	want := []harness.Command{{Name: "/a", Description: "One"}, {Name: "/b", Description: "Two"}, {Name: "/c", Description: "Three"}}
	if got, err := go1("", "", first, first, second, second, second, first); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("with stalls: %+v %v", got, err)
	}
	// The place in the list is told by a colour only.
	if got, err := go1("", "\x1b[7m  /a   One\x1b[0m\n  /b   Two\n", "  /a   One\n\x1b[7m  /b   Two\x1b[0m\n", "\x1b[7m  /a   One\x1b[0m\n  /b   Two\n"); err != nil || !reflect.DeepEqual(got, want[:2]) {
		t.Errorf("all in sight: %+v %v", got, err)
	}
	stalled := []string{""}
	for range 60 {
		stalled = append(stalled, first)
	}
	if got, err := go1(stalled...); !errors.Is(err, stopped) || got != nil {
		t.Errorf("a list that stalls counts as whole: %+v %v", got, err)
	}
}

// fakePopup shows a message box, and once there is a key two commands, the next one marked with each more.
const fakePopup = `stty -icanon -echo; key() { dd bs=1 count="$1" 2> /dev/null > /dev/null; }
printf '────────────\n❯ \n────────────\n  ready\n'; key 1
while :; do
	printf '\033[5;1H❯ /mcp   Manage MCP servers\n  /hooks   View hooks\n'; key 3
	printf '\033[5;1H  /mcp   Manage MCP servers\n❯ /hooks   View hooks\n'; key 3
done
`

func TestTheTerminalForTheListIsGoneAfterwards(t *testing.T) {
	if os.Getenv("READ_POPUP_HOME") != "" { // the daemon that is killed below
		_, _ = readPopup(harness.RulesOf(store.HarnessClaude), "claude", os.Getenv("READ_POPUP_PATH"), os.Getenv("READ_POPUP_HOME"))
		return
	}
	path := programAt(t, "claude", fakePopup)
	home := filepath.Join(t.TempDir(), "builtin.json.home")
	gone := func() bool { _, err := os.Stat(home); return errors.Is(err, fs.ErrNotExist) }
	running := func() bool {
		procs, _ := filepath.Glob("/proc/[0-9]*/cwd")
		for _, proc := range procs {
			if cwd, _ := os.Readlink(proc); strings.HasPrefix(cwd, home) {
				return true
			}
		}
		return false
	}
	got, err := readPopup(harness.RulesOf(store.HarnessClaude), "claude", path, home)
	if want := []harness.Command{{Name: "/mcp", Description: "Manage MCP servers"}, {Name: "/hooks", Description: "View hooks"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if !gone() {
		t.Error("its home is still there")
	}
	eventually(t, "its end", func() bool { return !running() })

	daemon := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	daemon.Env = append(os.Environ(), "READ_POPUP_HOME="+home, "READ_POPUP_PATH="+path)
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a terminal", func() bool { _, err := os.Stat(filepath.Join(home, "popup.sock")); return err == nil })
	if err := daemon.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = daemon.Wait()
	eventually(t, "the end after the daemon was killed", func() bool { return gone() && !running() })
}
