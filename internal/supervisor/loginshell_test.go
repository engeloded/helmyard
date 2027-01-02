package supervisor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/store"
)

// The agent is in the folder that the user's own shell names, in the file that this shell reads, and that shell
// stays open afterwards. Those that this computer has are tried. CI installs zsh and fish.
func TestTheSessionOfEachShell(t *testing.T) {
	for name, file := range map[string]string{"bash": ".bash_profile", "zsh": ".zshrc", "fish": ".config/fish/config.fish", "dash": ".profile", "sh": ".profile"} {
		shell, err := exec.LookPath(name)
		if err != nil {
			t.Logf("no %s here", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			t.Setenv("SHELL", shell)
			for _, other := range []string{"XDG_CONFIG_HOME", "ZDOTDIR", "ENV"} {
				t.Setenv(other, "")
				_ = os.Unsetenv(other)
			}
			dir := filepath.Join(r.dir, "of the profile")
			text := "echo noise\nexport CLAUDE_CONFIG_DIR='" + dir + "'\n"
			if name == "fish" {
				text = "echo noise\nset -gx CLAUDE_CONFIG_DIR '" + dir + "'\n"
			}
			r.profile(file, text)
			r.restart()
			row := r.launched(r.request("plain-claude"))
			agent := r.started(1)
			if agent.ConfigDir != dir {
				t.Errorf("the agent is in %q", agent.ConfigDir)
			}
			r.endByItself(agent, row)
			waitFor(t, "the shell of the user", func() bool {
				now := r.tmux("display-message", "-p", "-t", row.TmuxSession, "#{pane_current_command}")
				return now == filepath.Base(r.login.Load().shell.Path) || name == "sh" && now == "bash" // which it is on a Mac
			})
		})
	}
}

func (r *rig) profile(name, text string) {
	r.t.Helper()
	file := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// A profile that ends the shell, and one that hung when the daemon started, cost the sessions their environment and
// no more.
func TestTheSessionOfABrokenProfile(t *testing.T) {
	for name, hung := range map[string]bool{"it ends the shell": false, "it hung": true} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			t.Setenv("SHELL", loginshell.Sh)
			r.profile(".profile", "exit 3\n")
			r.restart()
			if r.login.Load().shell.Path != loginshell.Sh {
				t.Fatalf("%+v", r.login.Load().shell)
			}
			if hung {
				r.profile(".profile", "sleep 300\n")
				r.login.Store(&loginState{r.login.Load().env, loginshell.Shell{}})
			}
			row := r.launched(r.request("plain-claude"))
			r.started(1)
			r.killed(row.ID)
			if hung {
				return
			}
			row = r.launched(LaunchRequest{Agent: AgentSpec{Name: "shell", Harness: store.HarnessShell, Command: []string{"sh"}}, Cwd: filepath.Join(r.dir, "work")})
			waitFor(t, "the reason in the terminal", func() bool {
				return strings.Contains(r.tmux("capture-pane", "-p", "-J", "-t", row.TmuxSession), "Going on without your login shell")
			})
			if path, _ := r.login.Load().shell.Interactive(); path != loginshell.Sh {
				t.Errorf("the user would be left in %s, which ends at once", path)
			}
		})
	}
}

// A profile that hangs later than at the start of the daemon can be skipped with Ctrl+C. Nothing of it is left, which
// would take keys from the agent.
func TestCtrlCSkipsTheProfile(t *testing.T) {
	for name, file := range map[string]string{"bash": ".bash_profile", "zsh": ".zshrc"} {
		shell, err := exec.LookPath(name)
		if err != nil {
			t.Logf("no %s here", name)
			continue
		}
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			t.Setenv("SHELL", shell)
			r.restart()
			note := filepath.Join(r.dir, "hangs")
			r.profile(file, "sh -c 'echo $$ > "+note+".new; mv "+note+".new "+note+"; exec sleep 300'\n")
			row := r.launched(r.request("plain-claude"))
			waitFor(t, "the profile", func() bool { _, err := os.Stat(note); return err == nil })
			r.tmux("send-keys", "-t", row.TmuxSession, "C-c")
			r.started(1)
			raw, err := os.ReadFile(note)
			pid, bad := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err != nil || bad != nil {
				t.Fatal(err, bad)
			}
			waitFor(t, "the end of what the profile hung in", func() bool { return !alive(pid) })
			if got := r.row(row.ID); got.State != store.StateRunning {
				t.Errorf("%+v", got)
			}
		})
	}
}

// A shell that was too slow at the start of the daemon is asked again.
func TestASlowLoginShellIsAskedAgain(t *testing.T) {
	r := newRig(t)
	t.Setenv("SHELL", loginshell.Sh)
	dir := filepath.Join(r.dir, "of the profile")
	r.profile(".profile", "export CLAUDE_CONFIG_DIR='"+dir+"' GPG_TTY=$(tty)\n")
	r.login.Store(&loginState{ownEnv(), loginshell.Shell{}})
	r.AskLoginAgain(ctx)
	r.launched(r.request("plain-claude"))
	if agent := r.started(1); agent.ConfigDir != dir {
		t.Errorf("the agent is in %q", agent.ConfigDir)
	}
}

// The script of the pane does the same in every shell that can be /bin/sh: it outlives Ctrl+C, records how the
// agent ended, and leaves the user's shell.
func TestThePaneInEachSh(t *testing.T) {
	for _, sh := range [][]string{{"sh"}, {"dash"}, {"bash", "--posix"}, {"busybox", "sh"}, {"zsh", "--emulate", "sh"}, {"mksh"}} {
		program, err := exec.LookPath(sh[0])
		if err != nil {
			t.Logf("no %s here", sh[0])
			continue
		}
		t.Run(sh[0], func(t *testing.T) {
			r := newRig(t)
			r.tmux("-f", "/dev/null", "new-session", "-d", "-s", "stays", "--", "sleep", "300") // the server ends with its last one
			for name, c := range map[string]struct{ agent, want string }{
				"ends":   {"exit 7", `{"run_id":"run-1","status":7}`},
				"killed": {"kill -TERM $$", `{"run_id":"run-1","status":143}`},
				"ctrlc":  {"echo ready; exec sleep 300", `{"run_id":"run-1","status":130}`},
			} {
				record := filepath.Join(r.dir, name+" it's.json")
				argv := paneArgv(store.HarnessClaude, loginshell.Shell{}, record, "run-1", []string{"/bin/sh", "-c", c.agent})
				argv = append(append([]string{program}, sh[1:]...), argv[1:]...)
				r.tmux(append([]string{"-f", "/dev/null", "new-session", "-d", "-s", name, "--"}, argv...)...)
				screen := func() string { return r.tmux("capture-pane", "-p", "-J", "-t", name) }
				if name == "ctrlc" {
					waitFor(t, "the agent", func() bool { return strings.Contains(screen(), "ready") })
					r.tmux("send-keys", "-t", name, "C-c")
				}
				waitFor(t, "the record", func() bool { _, err := os.Stat(record); return err == nil })
				if raw, err := os.ReadFile(record); err != nil || strings.TrimSpace(string(raw)) != c.want {
					t.Errorf("%s: %q, %v", name, raw, err)
				}
				waitFor(t, "the notice", func() bool { return strings.Contains(screen(), "This shell stays") })
				r.tmux("send-keys", "-t", name, "echo it is $((40+2))", "Enter")
				waitFor(t, "the shell", func() bool { return strings.Contains(screen(), "it is 42") })
				r.tmux("kill-session", "-t", name)
			}
		})
	}
}
