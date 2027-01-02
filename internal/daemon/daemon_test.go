package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tracker/github/ghtest"
)

const (
	rigEnv  = "SESSIONBAY_TEST_RIG" // marks every process of a rig
	logEnv  = "FAKE_LOG"
	planted = "0123456789-planted"
)

// The test program also plays the daemon's launch-exec, the agents and a wrapper around them.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == envelope.ExecCommand {
		fmt.Fprintln(os.Stderr, envelope.Exec(os.Args[2:]))
		os.Exit(75)
	}
	// A real Claude of a test calls the test program as its hook for names.
	if len(os.Args) > 1 && os.Args[1] == harness.NameHookCommand {
		agentname.Hook(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	switch filepath.Base(os.Args[0]) {
	case "gh":
		os.Exit(ghtest.Main(os.Args[1:], os.Stdin, os.Stdout))
	case "claude", "codex":
		if err := fakeAgent(filepath.Base(os.Args[0]), os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(70)
		}
		os.Exit(0)
	case "router":
		cmd := exec.Command(os.Args[1], os.Args[2:]...)
		if cmd.Err == nil && slices.Equal(cmd.Args[1:], []string{"--version"}) {
			fmt.Fprintln(os.Stderr, syscall.Exec(cmd.Path, cmd.Args, os.Environ()))
			os.Exit(1)
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if cmd.Run() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type rig struct {
	t    *testing.T
	dir  string
	opts Options
}

func newRig(t *testing.T) *rig {
	t.Helper()
	dir, err := os.MkdirTemp("", "hy") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, dir: dir}
	t.Cleanup(r.clean)
	t.Setenv("HOME", dir)
	t.Setenv("TMUX_TMPDIR", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", "") // the test itself can run below an agent
	t.Setenv("CODEX_HOME", "")
	t.Setenv(rigEnv, dir)
	t.Setenv(logEnv, filepath.Join(dir, "starts"))
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"bin", "work"} {
		r.check(os.Mkdir(filepath.Join(dir, sub), 0o700))
	}
	for _, name := range []string{"claude", "codex", "router"} {
		r.check(os.Symlink(self, filepath.Join(dir, "bin", name)))
	}
	r.check(os.WriteFile(filepath.Join(dir, "key"), []byte(planted+"\n"), 0o600))
	yaml := fmt.Sprintf("agents:\n  wrapped:\n    harness: claude\n    command: [router, %q]\n    api_key: {file: %q}\n"+
		"  wrapped-codex:\n    harness: codex\n    command: [router, %q]\nhook_folders: [%q]\n",
		filepath.Join(dir, "bin", "claude"), filepath.Join(dir, "key"), filepath.Join(dir, "bin", "codex"), filepath.Join(dir, "work"))
	r.check(os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o600))
	cfg, err := config.Load(filepath.Join(dir, "config.yaml"), dir)
	r.check(err)
	r.opts = Options{
		Config: cfg, ConfigPath: filepath.Join(dir, "config.yaml"), DataDir: filepath.Join(dir, "data"), Addr: "127.0.0.1:0", TmuxDir: filepath.Join(dir, "run"),
		NoSystemd: true, SessionPath: filepath.Join(dir, "bin") + ":/usr/bin:/bin",
		Boot:         procfs.Boot{ID: "first", StartedAt: time.Now().Add(-time.Hour)},
		HostStopping: func(context.Context) (bool, error) { return false, nil },
	}
	return r
}

func (r *rig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) killTmux() {
	_ = exec.Command("tmux", "-S", filepath.Join(r.dir, "run", "tmux.sock"), "kill-server").Run()
}

func (r *rig) clean() {
	r.killTmux()
	if err := procfs.End(context.Background(), time.Second, func() ([]procfs.Process, error) { return procfs.WithEnv(rigEnv, r.dir) }); err != nil {
		r.t.Error(err)
	}
	_ = os.RemoveAll(r.dir)
}

// serve starts a daemon and returns it with what ends it.
func (r *rig) serve() (*Daemon, func()) {
	r.t.Helper()
	d, err := Start(context.Background(), r.opts)
	r.check(err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	var stopped bool
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil {
				r.t.Error(err)
			}
		case <-time.After(joinTimeout + 20*time.Second):
			r.t.Error("the daemon did not end")
		}
	}
	r.t.Cleanup(stop)
	return d, stop
}

func (r *rig) starts() []agentStart {
	r.t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.dir, "starts"))
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
	}
	var out []agentStart
	for line := range bytes.Lines(raw) {
		var one agentStart
		if json.Unmarshal(line, &one) != nil {
			break // still being written
		}
		out = append(out, one)
	}
	return out
}

func (r *rig) waitFor(what string, ok func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out: %s", what)
		}
	}
}

func alive(pid int) bool {
	stat, err := procfs.ReadStat(pid)
	return err == nil && !stat.Ended
}

// A wrapped agent keeps running while the daemon restarts, and its conversation is reopened
// after a reboot.
func TestSessionSurvivesRestartAndReboot(t *testing.T) {
	r := newRig(t)
	d, stop := r.serve()
	spec, err := r.opts.Config.Resolve(context.Background(), "wrapped")
	r.check(err)
	row, err := d.Supervisor().Launch(context.Background(), supervisor.LaunchRequest{Agent: spec, Cwd: filepath.Join(r.dir, "work"), Prompt: "hello"})
	r.check(err)
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	first := r.starts()[0]
	bin, err := os.Executable()
	r.check(err)
	if first.Key != planted || first.DataDir != r.opts.DataDir || first.Bin != bin {
		t.Fatalf("the agent's environment: data %q, bin %q", first.DataDir, first.Bin)
	}

	stop()
	if !alive(first.PID) {
		t.Fatal("the daemon's end ended the agent")
	}
	d, stop = r.serve()
	got, err := d.Store().GetSession(row.ID)
	r.check(err)
	if got.State != store.StateRunning || len(r.starts()) != 1 || !alive(first.PID) {
		t.Fatalf("after a restart: %s, %d starts", got.State, len(r.starts()))
	}
	stop()

	r.killTmux()
	r.waitFor("the end of the agent", func() bool { return !alive(first.PID) })
	r.opts.Boot = procfs.Boot{ID: "second", StartedAt: time.Now()}
	d, stop = r.serve()
	r.waitFor("the agent again", func() bool { return len(r.starts()) == 2 })
	second := r.starts()[1]
	if i := slices.Index(second.Args, "--resume"); i < 0 || second.Args[i+1] != first.Conversation || second.Key != planted {
		t.Fatalf("reopened with %q", second.Args)
	}
	r.waitFor("a running session", func() bool {
		got, err := d.Store().GetSession(row.ID)
		return err == nil && got.State == store.StateRunning
	})
	stop()
}

func TestFilesAreWrittenAndTheAPINeedsTheToken(t *testing.T) {
	r := newRig(t)
	d, stop := r.serve()
	info, err := appdir.ReadInfo(r.opts.DataDir)
	r.check(err)
	if info.Address != d.Addr() || info.PID != os.Getpid() {
		t.Fatalf("%+v", info)
	}
	for _, name := range []string{"", "token", "daemon.json", "hooks.json", "ledger.db"} {
		stat, err := os.Stat(filepath.Join(r.opts.DataDir, name))
		r.check(err)
		if stat.Mode().Perm()&0o077 != 0 {
			t.Errorf("%q has mode %v", name, stat.Mode())
		}
	}
	for path, want := range map[string]int{"/api/healthz": 200, "/api/unknown": 401, "/api/sessions": 401} {
		response, err := http.Get("http://" + d.Addr() + path)
		r.check(err)
		body, err := io.ReadAll(response.Body)
		r.check(err)
		r.check(response.Body.Close())
		if response.StatusCode != want || !json.Valid(body) {
			t.Errorf("%s: %d %s", path, response.StatusCode, body)
		}
	}
	if _, err := Start(context.Background(), r.opts); !errors.Is(err, store.ErrInUse) {
		t.Errorf("a second daemon: %v", err)
	}
	stop()
	if _, err := appdir.ReadInfo(r.opts.DataDir); err == nil {
		t.Error("the address outlived the daemon")
	}
}

func TestStartFailures(t *testing.T) {
	r := newRig(t)
	for _, addr := range []string{":0", "example.com:80", "127.0.0.1", "0.0.0.0"} {
		opts := r.opts
		opts.Addr = addr
		if _, err := Start(context.Background(), opts); !errors.Is(err, ErrAddress) {
			t.Errorf("%s: %v", addr, err)
		}
	}
	opts := r.opts
	opts.TmuxDir = "relative"
	if _, err := Start(context.Background(), opts); err == nil {
		t.Error("no error for a bad tmux folder")
	}
	// What failed gave the ledger back.
	d, err := Start(context.Background(), r.opts)
	r.check(err)
	r.check(d.Close())
}

type calls struct {
	made []string
	fail error
}

func (c *calls) Note(context.Context) error { c.made = append(c.made, "note"); return c.fail }

func (c *calls) Reconcile(context.Context) error {
	c.made = append(c.made, "reconcile")
	return errors.New("one session is odd")
}

func TestNoteComesBeforeReconcile(t *testing.T) {
	c := &calls{}
	if err := catchUp(context.Background(), c, c); err != nil || !slices.Equal(c.made, []string{"note", "reconcile"}) {
		t.Errorf("%v %v", c.made, err)
	}
	c = &calls{fail: errors.New("no ledger")}
	if err := catchUp(context.Background(), c, c); err == nil || !slices.Equal(c.made, []string{"note"}) {
		t.Errorf("%v %v", c.made, err)
	}
}

func TestNothingRunsAfterTheSignal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	count := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		every(ctx, time.Millisecond, "test", func(context.Context) error {
			if count++; count == 3 {
				cancel()
				time.Sleep(10 * time.Millisecond) // the next tick is due when it returns
			}
			return errors.New("the same each time")
		})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop did not end")
	}
	if count != 3 {
		t.Errorf("%d passes", count)
	}
}

// What waited while no daemon ran does not wait for the first tick.
func TestTheFirstLookIsAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		atOnceAndEvery(ctx, time.Hour, "test", func(context.Context) error { cancel(); return nil })
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for the tick")
	}
}

func TestNothingListensAfterTheEnd(t *testing.T) {
	r := newRig(t)
	d, stop := r.serve()
	stop()
	if _, err := http.Get("http://" + d.Addr() + "/"); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("still listening: %v", err)
	}
}

// Each start makes a new token, and the CLI finds the daemon and its token after a restart.
func TestARestartRotatesTheTokenAndTheCLIStillGetsIn(t *testing.T) {
	r := newRig(t)
	var tokens []string
	for range 2 {
		_, stop := r.serve()
		token, err := appdir.ReadToken(r.opts.DataDir)
		r.check(err)
		tokens = append(tokens, token)
		caller, err := client.Open(r.opts.DataDir)
		r.check(err)
		_, err = caller.Do(context.Background(), "GET", "/api/sessions", nil)
		r.check(err)
		stop()
	}
	if tokens[0] == tokens[1] {
		t.Fatal("the token outlived a restart")
	}
}
