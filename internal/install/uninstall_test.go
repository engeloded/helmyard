package install

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"

	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/update"
)

func names(tree map[string]string) []string { return slices.Sorted(maps.Keys(tree)) }

func TestUninstallTakesOutWhatWasInstalled(t *testing.T) {
	r := newRig(t)
	r.write(filepath.Join(r.home, ".config", "sessionbay", "config.yaml"), "tasks: {mode: off}\n")
	r.write(filepath.Join(r.home, ".codex", "hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"other"}]}]}}`)
	before := names(r.tree())
	r.check(r.install())
	r.host.Terminal, r.host.In = true, strings.NewReader("y\n")
	r.check(r.uninstall(Removal{}))
	p := r.paths()
	var left []string
	for _, name := range names(r.tree(".local/share/sessionbay")) {
		if !strings.Contains(name, ".bak.") {
			left = append(left, name)
		}
	}
	want := append(slices.Clone(before), ".local", ".local/share")
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left %q, want %q", left, want)
	}
	if r.linger || r.called("systemctl --user disable --now sessionbay.service") != 1 {
		t.Errorf("linger %v, %q", r.linger, r.calls)
	}
	if got := r.read(filepath.Join(r.home, ".codex", "hooks.json")); !strings.Contains(got, "other") || strings.Contains(got, "sessionbay") {
		t.Error(got)
	}
	if !strings.Contains(r.out.String(), p.data) {
		t.Error("it does not say what stays")
	}
	// Twice.
	r.check(r.uninstall(Removal{}))
}

// The app puts the hooks where the login shell says, which this terminal need not know.
func TestUninstallFindsTheHooksOfTheProfilesFolders(t *testing.T) {
	const others = `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"other"}]}]}}`
	for name, fails := range map[string]error{"asked": nil, "no answer": errors.New("bash gave no answer")} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			no := false
			r.options.Hooks = &no
			r.check(r.install())
			named, usual := filepath.Join(r.home, "named"), filepath.Join(r.home, ".claude", "settings.json")
			claude, codex := filepath.Join(named, "settings.json"), filepath.Join(named, "hooks.json")
			for path, harness := range map[string]store.Harness{claude: store.HarnessClaude, codex: store.HarnessCodex, usual: store.HarnessClaude} {
				r.write(path, others)
				_, err := hooks.Install(hooks.File{Harness: harness, Path: path}, r.paths().program, false)
				r.check(err)
			}
			skills := agentskill.DefaultFiles(r.home, func(name string) string { return map[string]string{"CLAUDE_CONFIG_DIR": named}[name] })
			for _, file := range skills {
				r.check(agentskill.Install(file))
			}
			r.host.LoginEnv = func(context.Context) (map[string]string, error) {
				if fails != nil {
					return map[string]string{"CLAUDE_CONFIG_DIR": ""}, fails
				}
				return map[string]string{"CLAUDE_CONFIG_DIR": named, "CODEX_HOME": named}, nil
			}
			r.check(r.uninstall(Removal{}))
			for path, stays := range map[string]bool{claude: fails != nil, codex: fails != nil, usual: false} {
				if got := r.read(path); !strings.Contains(got, `"other"`) || hooks.Mentioned(path) != stays {
					t.Errorf("%s: %s", path, got)
				}
			}
			for i, file := range skills {
				if stays := i == 0 && fails != nil; (agentskill.Of(file).State == agentskill.StateOK) != stays {
					t.Errorf("the skill: %+v", agentskill.Of(file))
				}
			}
			if _, err := os.Stat(r.paths().program); !os.IsNotExist(err) {
				t.Errorf("the program stays: %v", err)
			}
			if said := r.out.String(); strings.Contains(said, "could not be asked") != (fails != nil) || strings.Contains(said, "CODEX_HOME") != (fails != nil) {
				t.Error(said)
			}
		})
	}
}

func TestPurge(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.write(filepath.Join(r.home, ".config", "sessionbay", "config.yaml"), "")
	before := r.tree()
	r.host.In = strings.NewReader("yes\n")
	if err := r.uninstall(Removal{Purge: true}); err == nil || !maps.Equal(before, r.tree()) {
		t.Fatalf("without the word: %v", err)
	}
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	r.check(r.uninstall(Removal{Purge: true}))
	if got := names(r.tree()); !slices.Equal(got, []string{"."}) {
		t.Errorf("left %q", got)
	}
	r.host.Env["SESSIONBAY_DATA_DIR"] = filepath.Dir(r.home)
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	if err := r.uninstall(Removal{Purge: true}); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Errorf("%v", err)
	}
}

func TestOpenSessions(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.daemonRuns()
	r.sessions = []string{"s1", "s2"}
	before := r.tree()
	if err := r.uninstall(Removal{}); err == nil || !strings.Contains(err.Error(), "--stop-sessions") {
		t.Fatal(err)
	}
	r.host.Terminal, r.host.In = true, strings.NewReader("n\n")
	if err := r.uninstall(Removal{}); err == nil || !maps.Equal(before, r.tree()) {
		t.Fatalf("after no: %v", err)
	}
	r.host.Terminal = false
	// The fake's daemon is this test, which does not end: the program stays until it did.
	err := r.uninstall(Removal{StopSessions: true})
	if err == nil || !strings.Contains(err.Error(), "still runs") || r.called("POST /api/sessions/s") != 2 {
		t.Fatalf("%v: %q", err, r.calls)
	}
	r.check(os.Remove(filepath.Join(r.paths().data, "daemon.json")))
	r.check(r.uninstall(Removal{}))
}

// With a dead daemon the sessions are those of the app's own tmux server.
func TestOpenSessionsWithADeadDaemon(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	socket := r.paths().socket
	r.write(socket, "")
	list := "tmux -S " + socket + " list-sessions -F #{session_name}"
	r.answers[list] = "one\ntwo\n"
	if err := r.uninstall(Removal{}); err == nil || !strings.Contains(err.Error(), "2 sessions") {
		t.Fatal(err)
	}
	r.check(r.uninstall(Removal{StopSessions: true}))
	if r.called("tmux -S "+socket+" kill-server") != 1 || r.called("POST") != 0 {
		t.Errorf("%q", r.calls)
	}
}

func TestUninstallCutOffAndRunAgain(t *testing.T) {
	cut := errors.New("cut")
	for _, at := range []string{"unit", "hooks", "tmux", "program"} {
		t.Run(at, func(t *testing.T) {
			r := newRig(t)
			r.check(r.install())
			err := r.uninstall(Removal{After: func(step string) error {
				if step == at {
					return cut
				}
				return nil
			}})
			if !errors.Is(err, cut) {
				t.Fatal(err)
			}
			r.check(r.uninstall(Removal{}))
			if got := names(r.tree(".local/share/sessionbay")); !slices.Equal(got, []string{".", ".local", ".local/share"}) {
				t.Errorf("left %q", got)
			}
		})
	}
}

func TestAChangedFileStays(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.write(r.paths().program, "somebody's")
	r.check(r.uninstall(Removal{}))
	if r.read(r.paths().program) != "somebody's" || !strings.Contains(r.out.String(), "was changed") {
		t.Error(r.out.String())
	}
}

// A daemon that cannot be stopped keeps its unit, and its data.
func TestUninstallBesideARunningDaemon(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	r.daemonRuns()
	r.fails["systemctl --user disable --now sessionbay.service"] = true
	if err := r.uninstall(Removal{}); err == nil {
		t.Fatal("went on")
	}
	if _, err := os.Stat(r.paths().unit); err != nil {
		t.Error("the unit of a running service is gone")
	}
	r.check(os.Remove(r.paths().manifest()))
	r.host.In, r.host.lines = strings.NewReader("delete\n"), nil
	if err := r.uninstall(Removal{Purge: true}); err == nil || !strings.Contains(err.Error(), "still runs") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(r.paths().data); err != nil {
		t.Error("the data of a running daemon is gone")
	}
}

func TestAppUninstallChecksTheEditorLockBeforeStoppingAnything(t *testing.T) {
	r := newRig(t)
	r.check(r.install())
	p := r.paths()
	r.host.Editor = &editor.Editor{Home: r.home, DataDir: p.data}
	lock, err := update.Lock(p.data)
	r.check(err)
	defer lock.Close()
	before := r.tree()
	r.calls = nil
	if err := r.uninstall(Removal{StopSessions: true}); !errors.Is(err, update.ErrBusy) {
		t.Fatalf("app removal was admitted while Editor update was active: %v", err)
	}
	if !maps.Equal(before, r.tree()) || r.called("systemctl --user disable") != 0 || r.called("tmux kill-server") != 0 {
		t.Fatalf("the uninstall changed the app before getting its Editor lock: %v", r.calls)
	}
}
