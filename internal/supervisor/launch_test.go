package supervisor

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// A wrapper stays the parent of the agent, so nothing may take the pane's process, or its
// child, for the agent.
func TestEveryAgentIsLaunchedStoppedAndResumed(t *testing.T) {
	for _, name := range []string{"plain-claude", "plain-codex", "routed-claude", "routed-codex"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			req := r.request(name)
			req.Prompt, req.Model, req.Label = "it's $(work) -x", "big", "My session"
			row := r.launched(req)
			first := r.started(1)
			if row.PermissionMode != store.PermissionAsk {
				t.Fatalf("the default permission mode is %s", row.PermissionMode)
			}
			if first.Session != row.ID || first.Run != r.run(row.ID).ID || first.Cwd != row.Cwd || !strings.HasPrefix(first.Path, r.dir) {
				t.Fatalf("%+v", first)
			}
			if first.Args[len(first.Args)-1] != req.Prompt || !slices.ContainsFunc(first.Args, func(a string) bool { return strings.Contains(a, "big") }) {
				t.Fatalf("arguments %q", first.Args)
			}
			r.reconcile() // a busy host can take longer than the launch waits
			if row = r.row(row.ID); row.ConversationID == "" || row.ConversationID != first.Conversation {
				t.Fatalf("conversation %q, the agent has %q", row.ConversationID, first.Conversation)
			}
			if title := r.tmux("display-message", "-p", "-t", "="+row.TmuxSession+":", "#{window_name}"); title != "My session" {
				t.Fatalf("title %q", title)
			}

			r.killed(row.ID)
			if left := r.processes(); len(left) != 0 || alive(first.PID) || r.hasTerminal(row) {
				t.Fatalf("left behind: %v", left)
			}

			r.resumed(row.ID)
			second := r.started(2)
			if second.Conversation != first.Conversation || second.Run == first.Run || second.Session != row.ID {
				t.Fatalf("first %+v\nsecond %+v", first, second)
			}
			want, err := harness.ResumeArgv(row.Harness, harness.Options{
				Command: r.agents[name].Command, Model: "big", PermissionMode: store.PermissionAsk, ConversationID: first.Conversation,
				NameHook: r.cfg.Executable, Name: "My session",
			})
			if err != nil {
				t.Fatal(err)
			}
			if argv := r.run(row.ID).Argv; !slices.Equal(argv[1:], want[1:]) || filepath.Base(argv[0]) != want[0] {
				t.Fatalf("argv %q, want %q", argv, want)
			}
		})
	}
}

func TestSecretsReachOnlyTheAgent(t *testing.T) {
	r := newRig(t)
	secret := "key-" + uuid.NewString()
	spec := r.agents["routed-claude"]
	spec.Secrets = map[string]string{secretEnv: secret}
	r.agents[spec.Name] = spec
	req := r.request(spec.Name)
	req.Prompt = "hello"
	row := r.launched(req)
	if got := r.started(1).Secret; got != secret {
		t.Fatalf("the agent got %q", got)
	}
	r.noSecret(secret)
	r.killed(row.ID)
	r.resumed(row.ID) // the secret comes from the resolver again
	agent := r.started(2)
	if agent.Secret != secret {
		t.Fatalf("the resumed agent got %q", agent.Secret)
	}
	r.noSecret(secret)
	terminal, _, err := r.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil {
		t.Fatal(err)
	}
	// The shell that stays after the agent does not have it.
	r.endByItself(agent, row)
	if runtime.GOOS == "linux" { // no other shows the environment of a shell
		waitFor(t, "the shell", func() bool {
			raw, err := os.ReadFile(filepath.Join("/proc", itoa(terminal.Panes[0].PID), "cmdline"))
			return err == nil && bytes.HasPrefix(raw, []byte(r.login.Load().shell.Path+"\x00-l\x00"))
		})
		if raw, err := os.ReadFile(filepath.Join("/proc", itoa(terminal.Panes[0].PID), "environ")); err != nil || bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("the shell has the secret, or cannot be read: %v", err)
		}
	}
	r.reconcile()
	r.noSecret(secret)
}

// noSecret looks everywhere but in the agent's own environment.
func (r *rig) noSecret(secret string) {
	r.t.Helper()
	files := 0
	err := filepath.WalkDir(r.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() || path == r.logFile() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if files++; bytes.Contains(raw, []byte(secret)) {
			r.t.Errorf("%s holds the secret", path)
		}
		return nil
	})
	if err != nil || files < 2 {
		r.t.Fatalf("looked at %d files, %v", files, err)
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("ps", "-Aww", "-o", "args=").Output(); err != nil || bytes.Contains(out, []byte(secret)) {
			r.t.Errorf("a command line holds the secret, or cannot be read: %v", err)
		}
	}
	commands, err := filepath.Glob("/proc/[0-9]*/cmdline")
	if err != nil {
		r.t.Fatal(err)
	}
	for _, path := range commands {
		if raw, _ := os.ReadFile(path); bytes.Contains(raw, []byte(secret)) {
			r.t.Errorf("a command line holds the secret: %s", path)
		}
	}
	for _, args := range [][]string{{"show-environment", "-g"}, {"list-panes", "-a", "-F", "#{pane_start_command}"}} {
		if strings.Contains(r.tmux(args...), secret) {
			r.t.Errorf("tmux %s tells the secret", args[0])
		}
	}
}

func TestALongPromptArrivesWhole(t *testing.T) {
	r := newRig(t)
	req := r.request("plain-claude")
	req.Prompt = strings.Repeat("Zeile 'eins' \"zwei\" $HOME `x` ;\n", 3500) // far beyond what tmux takes
	r.launched(req)
	if args := r.started(1).Args; args[len(args)-1] != req.Prompt {
		t.Fatalf("got %d of %d bytes", len(args[len(args)-1]), len(req.Prompt))
	}
}

func TestLaunchRefusesBeforeAnythingIsRecorded(t *testing.T) {
	r := newRig(t)
	for name, change := range map[string]func(*LaunchRequest){
		"no agent name":       func(q *LaunchRequest) { q.Agent.Name = "" },
		"an unknown harness":  func(q *LaunchRequest) { q.Agent.Harness = "other" },
		"a missing program":   func(q *LaunchRequest) { q.Agent.Command = []string{"no-such-program"} },
		"a relative program":  func(q *LaunchRequest) { q.Agent.Command = []string{"./claude"} },
		"a missing folder":    func(q *LaunchRequest) { q.Cwd = filepath.Join(r.dir, "missing") },
		"a relative folder":   func(q *LaunchRequest) { q.Cwd = "work" },
		"a file as folder":    func(q *LaunchRequest) { q.Cwd = filepath.Join(r.dir, "bin", "claude") },
		"a label with escape": func(q *LaunchRequest) { q.Label = "a\x1b[2J" },
		"a long label":        func(q *LaunchRequest) { q.Label = strings.Repeat("ä", maxLabel+1) },
		"a recovery setting":  func(q *LaunchRequest) { q.Recovery = "maybe" },
		"a permission mode":   func(q *LaunchRequest) { q.PermissionMode = "all" },
		"an unknown parent":   func(q *LaunchRequest) { q.ParentSessionID = "nobody" },
		"a secret in the command": func(q *LaunchRequest) {
			q.Agent.Secrets, q.Agent.Command = map[string]string{"KEY": "s3cret-value"}, []string{"claude", "--key=s3cret-value"}
		},
	} {
		req := r.request("plain-claude")
		change(&req)
		if row, err := r.Launch(ctx, req); err == nil {
			t.Errorf("%s: launched %+v", name, row)
		} else if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s: the error tells the secret: %v", name, err)
		}
	}
	if n, err := r.store.CountSessions(store.Filter{}); err != nil || n != 0 {
		t.Fatalf("%d sessions, %v", n, err)
	}
}

func TestAFailedStartIsOnRecordAndCanBeResumed(t *testing.T) {
	r := newRig(t)
	if err := os.Mkdir(r.launch, 0o500); err != nil { // nothing can be written
		t.Fatal(err)
	}
	row, err := r.Launch(ctx, r.request("plain-claude"))
	if err == nil || row.State != store.StateDead {
		t.Fatalf("%+v %v", row, err)
	}
	events, err := r.store.ListEvents(row.ID)
	if err != nil || len(events) != 1 || events[0].Kind != store.EventLaunchFailed {
		t.Fatalf("%+v %v", events, err)
	}
	if err := os.Chmod(r.launch, 0o700); err != nil {
		t.Fatal(err)
	}
	r.resumed(row.ID)
	r.started(1)
}

func TestParentAndDetailsAreKept(t *testing.T) {
	r := newRig(t)
	parent := r.launched(r.request("plain-claude"))
	req := r.request("plain-codex")
	req.ParentSessionID, req.TicketKey, req.GroupName, req.Action, req.Recovery = parent.ID, "ABC-1", "g", "build", store.RecoveryContinue
	row := r.launched(req)
	if row.ParentSessionID != parent.ID || row.TicketKey != "ABC-1" || row.GroupName != "g" || row.Action != "build" || row.Recovery != store.RecoveryContinue {
		t.Fatalf("%+v", row)
	}
	if owner, err := r.store.SessionOwner(ctx, row.ID); err != nil || owner != parent.ID {
		t.Fatalf("%q %v", owner, err)
	}
}

func TestSetLabel(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	if got, err := r.SetLabel(ctx, row.ID, "  -new #S name "); err != nil || got.Label != "-new #S name" {
		t.Fatalf("%+v %v", got, err)
	}
	if title := r.tmux("display-message", "-p", "-t", "="+row.TmuxSession+":", "#{window_name}"); title != "-new #S name" {
		t.Fatalf("title %q", title)
	}
	if _, err := r.SetLabel(ctx, row.ID, "a\nb"); err == nil {
		t.Fatal("accepted a line break")
	}
	r.killed(row.ID)
	r.resumed(row.ID)
	if title := r.tmux("display-message", "-p", "-t", "="+row.TmuxSession+":", "#{window_name}"); title != "-new #S name" {
		t.Fatalf("title after a resume %q", title)
	}
}

// The agent goes first when memory runs out, not the server that holds them all.
func TestTheAgentIsThePreferredVictim(t *testing.T) {
	r := newRig(t)
	r.launched(r.request("plain-claude"))
	score := func(pid int) int { return readScore(t, pid) }
	agent := r.started(1).PID
	parent, err := procfs.ReadStat(agent)
	if err != nil {
		t.Fatal(err)
	}
	if a, p := score(agent), score(parent.Parent); a <= p && p < 1000 {
		t.Fatalf("the agent has %d, its shell %d", a, p)
	}
}

// The agent reports what it writes to the daemon that started it, for its own session, also
// when the daemon has another address by the time it is resumed.
func TestAgentReportsWhatItWritesToThisDaemon(t *testing.T) {
	r := newRig(t)
	draft := func(args []string) string {
		if at := slices.Index(args, "--settings"); at >= 0 {
			return args[at+1]
		}
		return ""
	}
	quiet := r.launched(r.request("plain-claude"))
	if got := draft(r.started(1).Args); strings.Contains(got, "MessageDisplay") {
		t.Errorf("without an address: %s", got)
	}
	r.cfg.Addr, r.cfg.DraftKey = "127.0.0.1:9191", chat.DraftKey("k")
	row := r.launched(r.request("plain-claude"))
	if got := draft(r.started(2).Args); !strings.Contains(got, `"http://127.0.0.1:9191/api/sessions/`+row.ID+`/chat/draft"`) || !strings.Contains(got, `"`+chat.DraftHeader+`":"`+r.cfg.DraftKey.Secret(row.ID)+`"`) {
		t.Errorf("launch: %s", got)
	}
	if format, ok := r.Reports(row.ID); !ok || format != harness.TranscriptFormatClaude {
		t.Errorf("reports %q, %v", format, ok)
	}
	if _, ok := r.Reports(r.launched(r.request("plain-codex")).ID); ok {
		t.Error("Codex reports nothing")
	}
	if _, err := r.Kill(ctx, quiet.ID, KillOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Reports(quiet.ID); ok {
		t.Error("a session that does not run reports nothing")
	}
}

// The choice about the update check is read when a run starts, so a resume follows a change.
func TestCodexUpdateCheckFollowsTheConfiguration(t *testing.T) {
	r := newRig(t)
	req := r.request("plain-codex")
	req.Prompt = "hi"
	row := r.launched(req)
	const off = "check_for_update_on_startup=false"
	if argv := r.run(row.ID).Argv; !slices.Contains(argv, off) {
		t.Fatalf("launch %q", argv)
	}
	r.reconcile()
	r.killed(row.ID)
	spec := r.agents["plain-codex"]
	spec.UpdateCheck = true
	r.agents["plain-codex"] = spec
	r.resumed(row.ID)
	if argv := r.run(row.ID).Argv; slices.Contains(argv, off) {
		t.Fatalf("resume %q", argv)
	}
}

func TestAFolderThatCannotBeUsedIsToldInPlainWords(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for cwd, want := range map[string]string{dir + "/nope": "there is no folder " + dir + "/nope", file: file + " is not a folder"} {
		if err := checkFolder(cwd); err == nil || err.Error() != want {
			t.Errorf("%s: %v", cwd, err)
		}
	}
}
