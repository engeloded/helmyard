package doctor_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/daemon"
	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/jira/jiratest"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	rigEnv  = "SESSIONBAY_TEST_RIG" // marks every process of a rig
	planted = "0123456789-planted"
)

// The test program also plays the daemon's launch-exec and the agents.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == envelope.ExecCommand {
		fmt.Fprintln(os.Stderr, envelope.Exec(os.Args[2:]))
		os.Exit(75)
	}
	switch name := filepath.Base(os.Args[0]); name {
	case "claude", "codex", "drop-session", "drop-resume", "trust", "quits":
		if err := fakeAgent(name, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(70)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type rig struct {
	t      *testing.T
	dir    string
	config *config.Config
	daemon *daemon.Daemon
	fake   *jiratest.Fake
}

// newRig starts a daemon with the given configuration, in which BIN is the folder of the fake
// agents and DIR the rig's.
func newRig(t *testing.T, yaml string) *rig {
	t.Helper()
	dir, err := os.MkdirTemp("", "hy") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, dir: dir, fake: jiratest.New(func(s string) { t.Error(s) })}
	t.Cleanup(r.fake.Close)
	t.Cleanup(r.clean)
	for name, value := range map[string]string{
		"HOME": dir, "TMUX_TMPDIR": dir, "CLAUDE_CONFIG_DIR": "", "CODEX_HOME": "", rigEnv: dir,
		"DOCTOR_MARKER": planted,
	} {
		t.Setenv(name, value)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	for _, sub := range []string{bin, filepath.Join(dir, "work")} {
		r.check(os.Mkdir(sub, 0o700))
	}
	for _, name := range []string{"claude", "codex", "drop-session", "drop-resume", "trust", "quits"} {
		r.check(os.Symlink(self, filepath.Join(bin, name)))
	}
	r.check(os.WriteFile(filepath.Join(dir, "key"), []byte(planted+"\n"), 0o600))
	yaml = strings.NewReplacer("BIN", bin, "DIR", dir, "SITE", r.fake.URL, "EMAIL", jiratest.Email).Replace(yaml)
	r.check(os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o600))
	r.config, err = config.Load(filepath.Join(dir, "config.yaml"), dir)
	r.check(err)
	r.daemon, err = daemon.Start(context.Background(), daemon.Options{ConfigPath: filepath.Join(r.dir, "config.yaml"),
		Config: r.config, DataDir: filepath.Join(dir, "data"), Addr: "127.0.0.1:0", TmuxDir: filepath.Join(dir, "run"),
		NoSystemd: true, SessionPath: bin + ":/usr/bin:/bin",
		Boot:          procfs.Boot{ID: "first", StartedAt: time.Now().Add(-time.Hour)},
		HostStopping:  func(context.Context) (bool, error) { return false, nil },
		JiraTransport: r.fake.Transport(),
	})
	r.check(err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.daemon.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return r
}

func (r *rig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) clean() {
	_ = exec.Command("tmux", "-S", filepath.Join(r.dir, "run", "tmux.sock"), "kill-server").Run()
	if err := procfs.End(context.Background(), time.Second, func() ([]procfs.Process, error) { return procfs.WithEnv(rigEnv, r.dir) }); err != nil {
		r.t.Error(err)
	}
	_ = os.RemoveAll(r.dir)
}

var quick = doctor.Timing{Poll: 50 * time.Millisecond, Show: time.Second, Limit: 12 * time.Second, Alive: 2 * time.Second}

// run is doctor against the rig's daemon. It returns the checks and everything that was said.
func (r *rig) run(ctx context.Context, change func(*doctor.Options)) ([]doctor.Check, string) {
	r.t.Helper()
	api, err := client.Open(filepath.Join(r.dir, "data"))
	r.check(err)
	var said strings.Builder
	o := doctor.Options{
		API: api, Config: r.config, Cwd: filepath.Join(r.dir, "work"), Timing: quick, Progress: &said,
		Confirm: func(context.Context) (bool, error) { return true, nil },
		Emit:    func(c doctor.Check) { said.WriteString(c.String() + "\n") },
	}
	if change != nil {
		change(&o)
	}
	checks := doctor.Run(ctx, o)
	if strings.Contains(said.String(), planted) || strings.Contains(said.String(), planted[len(planted)-7:]) {
		r.t.Errorf("the secret is in the output:\n%s", said.String())
	}
	return checks, said.String()
}

func (r *rig) noSessionLeft() {
	r.t.Helper()
	rows, err := r.daemon.Store().ListSessions(store.Filter{}, 0, 0)
	r.check(err)
	if len(rows) != 0 {
		r.t.Errorf("sessions left: %+v", rows)
	}
	out, _ := exec.Command("tmux", "-S", filepath.Join(r.dir, "run", "tmux.sock"), "list-sessions", "-F", "#S").Output()
	if strings.Contains(string(out), "hy") {
		r.t.Errorf("tmux sessions left: %s", out)
	}
}

func find(t *testing.T, checks []doctor.Check, area string) doctor.Check {
	t.Helper()
	i := slices.IndexFunc(checks, func(c doctor.Check) bool { return c.Area == area })
	if i < 0 {
		t.Fatalf("no check of %s in %+v", area, checks)
	}
	return checks[i]
}

const faultyAgents = `agents:
  good: {harness: claude, command: [BIN/claude], api_key: {file: DIR/key}}
  cx: {harness: codex, command: [BIN/codex]}
  drop-session: {harness: claude, command: [BIN/drop-session]}
  drop-resume: {harness: claude, command: [BIN/drop-resume]}
  trust: {harness: claude, command: [BIN/trust], api_key: {file: DIR/key}}
  quits: {harness: claude, command: [BIN/quits]}
  nokey: {harness: claude, command: [BIN/claude], api_key: {env: DOCTOR_NOT_SET}}
  absent: {harness: claude, command: [no-such-program]}
default_agent: good
`

func TestEveryFaultHasItsOwnLineAndNoSessionIsLeft(t *testing.T) {
	r := newRig(t, faultyAgents)
	checks, said := r.run(context.Background(), nil)
	for area, want := range map[string]struct {
		level doctor.Level
		text  string
	}{
		"agent good":         {doctor.OK, "answered and was resumed"},
		"agent cx":           {doctor.OK, "answered and was resumed"},
		"agent drop-session": {doctor.Fail, "--session-id"},
		"agent drop-resume":  {doctor.Fail, "--resume"},
		"agent trust":        {doctor.Fail, "no answer"},
		"agent quits":        {doctor.Fail, "ended"},
		"agent nokey":        {doctor.Fail, "key"},
		"agent absent":       {doctor.Fail, "no-such-program"},
	} {
		c := find(t, checks, area)
		if c.Level != want.level || !strings.Contains(c.Message, want.text) {
			t.Errorf("%s: %s %q, want %s %q\n%s", area, c.Level, c.Message, want.level, want.text, said)
		}
	}
	for _, shown := range []string{"Do you trust the files", "Your key is [redacted], it ends in [redacted]", "attach -t"} {
		if !strings.Contains(said, shown) {
			t.Errorf("not shown: %q\n%s", shown, said)
		}
	}
	r.noSessionLeft()
}

func TestAgentsAreAskedForAndCanBeLeftOut(t *testing.T) {
	r := newRig(t, "agents:\n  one: {harness: claude, command: [BIN/claude]}\n  two: {harness: claude, command: [BIN/claude]}\n")
	for name, c := range map[string]struct {
		change func(*doctor.Options)
		want   string
	}{
		"declined": {func(o *doctor.Options) { o.Confirm = func(context.Context) (bool, error) { return false, nil } }, "not run"},
		"no agents": {func(o *doctor.Options) {
			o.NoAgents = true
			o.Confirm = func(context.Context) (bool, error) { t.Error("asked"); return true, nil }
		}, "not run"},
	} {
		checks, _ := r.run(context.Background(), c.change)
		if got := find(t, checks, "agent one"); !strings.Contains(got.Message, c.want) {
			t.Errorf("%s: %q", name, got.Message)
		}
	}
	checks, said := r.run(context.Background(), func(o *doctor.Options) { o.Agent = "two" })
	if find(t, checks, "agent two").Level != doctor.OK || slices.ContainsFunc(checks, func(c doctor.Check) bool { return c.Area == "agent one" }) {
		t.Errorf("%s", said)
	}
	if !strings.Contains(said, "tokens") {
		t.Errorf("the cost is not said: %s", said)
	}
	checks, _ = r.run(context.Background(), func(o *doctor.Options) { o.Agent = "three" })
	if find(t, checks, "agent three").Level != doctor.Fail {
		t.Error("an unknown agent passed")
	}
	r.noSessionLeft()
}

// Ctrl-C ends the check and takes its session with it.
func TestAnInterruptedRunLeavesNoSession(t *testing.T) {
	r := newRig(t, "agents:\n  trust: {harness: claude, command: [BIN/trust]}\ndefault_agent: trust\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checks, said := r.run(ctx, func(o *doctor.Options) {
		o.Timing.Limit = time.Minute
		time.AfterFunc(2*time.Second, cancel)
	})
	if c := find(t, checks, "agent trust"); c.Level != doctor.Fail || !strings.Contains(c.Message, "interrupted") {
		t.Errorf("%+v %s", c, said)
	}
	r.noSessionLeft()
}

func TestJiraAndTheActionsThatCannotMatch(t *testing.T) {
	r := newRig(t, `experimental: {jira: true}
projects:
  shop:
    folder: DIR
    tasks: {mode: jira, site: SITE, email: EMAIL, token: {env: DOCTOR_JIRA_TOKEN}}
actions:
  fine: {for: {type: bug, status: To Do}}
  no-type: {for: {type: Story}}
  half: {for: {type: [Bug, Saga]}}
`)
	r.fake.Site([]string{"Bug", "Epic"}, []string{"To Do", "Done"})
	t.Setenv("DOCTOR_JIRA_TOKEN", jiratest.Token)
	only := func(o *doctor.Options) { o.NoAgents = true }
	checks, said := r.run(context.Background(), only)
	if c := find(t, checks, "jira"); c.Level != doctor.OK || !strings.HasPrefix(c.Message, "shop: ") {
		t.Errorf("%+v %s", c, said)
	}
	if c := find(t, checks, "action no-type"); c.Level != doctor.Warn || !strings.Contains(c.Message, "never") || !strings.Contains(c.Message, "Story") {
		t.Errorf("%+v", c)
	}
	if c := find(t, checks, "action half"); !strings.Contains(c.Message, "Saga") || strings.Contains(c.Message, "never") {
		t.Errorf("%+v", c)
	}
	if slices.ContainsFunc(checks, func(c doctor.Check) bool { return c.Area == "action fine" }) || !strings.Contains(said, "Bug, Epic") {
		t.Errorf("%s", said)
	}
	if strings.Contains(said, jiratest.Token) || strings.Contains(said, jiratest.Email) {
		t.Errorf("the login is in the output: %s", said)
	}
	r.fake.Accept("another")
	checks, _ = r.run(context.Background(), only)
	if c := find(t, checks, "jira"); c.Level != doctor.Fail || !strings.Contains(c.Message, "refused the login") {
		t.Errorf("%+v", c)
	}
}

func TestWhatTheDaemonLacksOfTheTerminalIsNamedWithoutValues(t *testing.T) {
	r := newRig(t, "agents:\n  one: {harness: claude, command: [BIN/claude], api_key: {env: DOCTOR_KEY}}\n")
	checks, said := r.run(context.Background(), func(o *doctor.Options) {
		o.NoAgents = true
		o.Environ = []string{"AWS_PROFILE=" + planted, "https_proxy=" + planted, "DOCTOR_KEY=" + planted, "EDITOR=" + planted, "ANTHROPIC_EMPTY="}
	})
	c := find(t, checks, "environment")
	if c.Level != doctor.Warn || !strings.Contains(c.Message, "AWS_PROFILE, DOCTOR_KEY, https_proxy") || strings.Contains(said, "EDITOR") || strings.Contains(said, "EMPTY") {
		t.Errorf("%+v\n%s", c, said)
	}
}

func TestWithoutADaemonItSaysWhatItLeftOut(t *testing.T) {
	var said strings.Builder
	cfg, err := config.Load(filepath.Join(t.TempDir(), "none"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checks := doctor.Run(context.Background(), doctor.Options{Config: cfg, Emit: func(c doctor.Check) { said.WriteString(c.String() + "\n") }})
	if c := find(t, checks, "daemon"); c.Level != doctor.Fail || c.Fix == "" || !strings.Contains(c.Message, "agents and keys") || strings.Contains(said.String(), "Jira") {
		t.Errorf("%+v", c)
	}
}

func TestOneOfTheBuiltInAgentsIsEnough(t *testing.T) {
	for name, c := range map[string]struct {
		config string
		gone   []string
		ask    string
		want   doctor.Level
	}{
		"the other one is there":    {"", []string{"codex"}, "", doctor.OK},
		"another setting":           {"theme: {clock: false}\n", []string{"codex"}, "", doctor.OK},
		"none is there":             {"", []string{"codex", "claude"}, "", doctor.Fail},
		"it was asked for":          {"", []string{"codex"}, "codex", doctor.Fail},
		"it is configured":          {"agents: {claude: {harness: claude}, codex: {harness: codex}}\n", []string{"codex"}, "", doctor.Fail},
		"it is the default by name": {"default_agent: codex\n", []string{"codex"}, "", doctor.Fail},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, c.config)
			for _, program := range c.gone {
				r.check(os.Remove(filepath.Join(r.dir, "bin", program)))
			}
			checks, said := r.run(context.Background(), func(o *doctor.Options) { o.NoAgents, o.Agent = c.ask == "", c.ask })
			if got := find(t, checks, "agent codex"); got.Level != c.want {
				t.Errorf("%+v\n%s", got, said)
			}
			fails := slices.ContainsFunc(checks, func(one doctor.Check) bool { return one.Level == doctor.Fail })
			if fails != (c.want == doctor.Fail) {
				t.Errorf("%s", said)
			}
		})
	}
}
