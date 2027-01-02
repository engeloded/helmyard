package scripts_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A program that says what it was given and then waits, as the daemon does.
const standIn = `#!/bin/sh
case "$1" in
serve)
    env > "$BAY_DATA_DIR/env"
    echo "{\"pid\": $$, \"address\": \"127.0.0.1:4321\"}" > "$BAY_DATA_DIR/daemon.json"
    while :; do sleep 0.05; done ;;
hooks)
    # As the real one: an installed program is preferred.
    program="$HOME/.local/bin/bay"
    [ -e "$program" ] || program="$0"
    echo '{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "'"$program"' hook"}]}]}}' | tee "$4" > "$6" ;;
stop)
    grep -q stubborn "$BAY_DATA_DIR/sessions" && { echo "stopping, not done yet: busy"; exit 0; }
    kill -0 "$(sed 's/[^0-9]//g' "$BAY_DATA_DIR/../instance.json")" && echo "$2" >> "$BAY_DATA_DIR/../../stopped"
    echo stopped ;;
"list")
    [ "$2" = --json ] || { echo "$BAY_DATA_DIR $*"; exit 0; }
    cat "$BAY_DATA_DIR/sessions" 2>/dev/null || echo '{"items": [], "total": 0}' ;;
fails) exit 3 ;;
*) echo "$BAY_DATA_DIR $*" ;;
esac
`

// instanceRig is a repository with a copy of instance.py.
type instanceRig struct {
	rig
}

func newInstanceRig(t *testing.T, program string) instanceRig {
	t.Helper()
	r := instanceRig{newRig(t)}
	for _, name := range []string{"dev.sh", "instance.py"} {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		r.put("scripts/"+name, string(text))
		if err := os.Chmod(r.path("scripts/"+name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r.put("cmd/bay/main.go", "package main")
	r.put("bin/bay", program)
	if err := os.Chmod(r.path("bin/bay"), 0o700); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r instanceRig) path(name string) string { return filepath.Join(r.main, name) }

func (r instanceRig) put(name, text string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(r.path(name)), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(r.path(name), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func readJSON[T any](t *testing.T, path string) (value T) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &value)
	}
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return value
}

func (r instanceRig) reads(name, want string) {
	r.t.Helper()
	if got, err := os.ReadFile(r.path(name)); err != nil || string(got) != want {
		r.t.Errorf("%s: %q, %v; want %q", name, got, err, want)
	}
}

func (r instanceRig) start(args ...string) string {
	r.t.Helper()
	out := r.must(r.main, r.path("scripts/instance.py"), append([]string{"start", "bin/bay"}, args...)...)
	dir, _, _ := strings.Cut(out, "\n")
	r.t.Cleanup(func() { _, _ = r.run(r.main, r.path("scripts/instance.py"), "stop", dir) })
	return dir
}

func (r instanceRig) pid(dir string) int {
	r.t.Helper()
	return int(readJSON[struct{ PID float64 }](r.t, filepath.Join(dir, "instance.json")).PID)
}

func TestAnInstanceIsPrivateAndGoesAway(t *testing.T) {
	r := newInstanceRig(t, standIn)
	dir := r.start()
	if filepath.Dir(dir) != r.path(".dev/tmp") {
		t.Errorf("in %s", dir)
	}
	env, err := os.ReadFile(filepath.Join(dir, "data", "env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"HOME=" + dir + "/home", "BAY_DATA_DIR=" + dir + "/data", "BAY_TMUX_DIR=" + dir + "/run", "BAY_CONFIG=" + dir + "/config.yaml"} {
		if !strings.Contains(string(env), want+"\n") {
			t.Errorf("without %s:\n%s", want, env)
		}
	}
	if got := r.must(filepath.Join(dir, "work"), "git", "rev-parse", "--show-toplevel"); got != filepath.Join(dir, "work") {
		t.Errorf("sessions work in the repository %s", got)
	}
	if strings.Contains(string(env), "GIT_AUTHOR_NAME") {
		t.Error("it has the environment of the caller")
	}
	app := filepath.Join(dir, "app")
	if got := r.must(r.main, app, "list", "--all"); got != dir+"/data list --all" {
		t.Errorf("app: %q", got)
	}
	// These change the user's own services, settings or network.
	for _, command := range []string{"install", "uninstall", "update", "hooks", "editor", "browser", "remote", "network"} {
		if out, err := r.run(r.main, app, command); err == nil || !strings.Contains(out, "not in an instance") {
			t.Errorf("%s: %v, %q", command, err, out)
		}
	}
	pid := r.pid(dir)
	// A narrow terminal must not hide from ps whose process it is.
	r.must(r.main, "env", "COLUMNS=20", r.path("scripts/instance.py"), "stop", dir)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the process still runs")
		}
	}
}

func TestAnInstanceWithARealAgent(t *testing.T) {
	r := newInstanceRig(t, standIn)
	// The user has the program installed. The hooks have to run this build all the same.
	installed := filepath.Join(filepath.Dir(r.main), ".local", "bin", "bay")
	if err := os.MkdirAll(filepath.Dir(installed), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"claude", "codex"} {
		dir := r.start("--real", agent)
		env, err := os.ReadFile(filepath.Join(dir, "data", "env"))
		if err != nil {
			t.Fatal(err)
		}
		// Its login is in the user's home.
		if !strings.Contains(string(env), "HOME="+filepath.Dir(r.main)+"\n") {
			t.Errorf("%s: another home:\n%s", agent, env)
		}
		config, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
		if err != nil || !strings.Contains(string(config), `"`+agent+`"`) || !strings.Contains(string(config), dir) {
			t.Errorf("%s: %v\n%s", agent, err, config)
		}
		hooks, err := os.ReadFile(filepath.Join(dir, agent+"-hooks.json"))
		if err != nil || !strings.Contains(string(hooks), dir+"/bay hook") {
			t.Errorf("%s: the hooks run another program: %v\n%s", agent, err, hooks)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(r.main), ".c*")); len(left) > 0 {
		t.Errorf("wrote into the user's home: %v", left)
	}
}

func TestStopTouchesOnlyAnInstance(t *testing.T) {
	r := newInstanceRig(t, standIn)
	r.put("precious/file", "keep")
	if out, err := r.run(r.main, r.path("scripts/instance.py"), "stop", r.path("precious")); err == nil || !strings.Contains(out, "no instance") {
		t.Errorf("%v, %q", err, out)
	}
	r.reads("precious/file", "keep")

	// The number of its process can belong to another program by now.
	dir := r.start()
	pid := r.pid(dir)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	r.put(strings.TrimPrefix(dir, r.main+"/")+"/instance.json", `{"pid": 1}`)
	if out, err := r.run(r.main, r.path("scripts/instance.py"), "stop", dir); err != nil {
		t.Errorf("%v, %q", err, out)
	}
}

func (r instanceRig) nothingLeft() {
	r.t.Helper()
	if left, _ := filepath.Glob(r.path(".dev/tmp/*")); len(left) > 0 {
		r.t.Errorf("left %v", left)
	}
}

// As when the time of an agent's tool is up. The daemon has a session of its own and is not told.
func TestAStartThatIsEndedLeavesNothing(t *testing.T) {
	r := newInstanceRig(t, "#!/bin/sh\necho $$ > \"$BAY_DATA_DIR/../../pid\"\nwhile :; do sleep 0.05; done\n")
	cmd := exec.Command(r.path("scripts/instance.py"), "start", "bin/bay")
	cmd.Dir = r.main
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := 0
	for deadline := time.Now().Add(20 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
		raw, _ := os.ReadFile(r.path(".dev/tmp/pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("the program was not started")
		}
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Error("it says that it started")
	}
	if syscall.Kill(pid, 0) == nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Error("the program still runs")
	}
	if err := os.Remove(r.path(".dev/tmp/pid")); err != nil {
		t.Fatal(err)
	}
	r.nothingLeft()
}

// The names of the variables come from the name of the program. With a wrong one it would use the
// user's own folders.
func TestOnlyAProgramOfTheRepositoryIsStarted(t *testing.T) {
	r := newInstanceRig(t, standIn)
	if err := os.Rename(r.path("bin/bay"), r.path("bin/bay-new")); err != nil {
		t.Fatal(err)
	}
	if out, err := r.run(r.main, r.path("scripts/instance.py"), "start", "bin/bay-new"); err == nil || !strings.Contains(out, "cmd/bay-new") {
		t.Errorf("%v, %q", err, out)
	}
	r.nothingLeft()
}

func TestAProgramThatDoesNotStartLeavesNothing(t *testing.T) {
	r := newInstanceRig(t, "#!/bin/sh\necho broken >&2\nexit 1\n")
	out, err := r.run(r.main, r.path("scripts/instance.py"), "start", "bin/bay")
	if err == nil || !strings.Contains(out, "broken") {
		t.Errorf("%v, %q; want what the program said", err, out)
	}
	r.nothingLeft()
}

// An agent can outlive its terminal, so the daemon has to end the sessions while it still runs.
func TestStopEndsTheSessionsFirst(t *testing.T) {
	r := newInstanceRig(t, standIn)
	dir := r.start()
	sessions := strings.TrimPrefix(dir, r.main+"/") + "/data/sessions"
	r.put(sessions, `{"items": [{"id": "stubborn"}], "total": 1}`)
	if out, err := r.run(r.main, r.path("scripts/instance.py"), "stop", dir); err == nil || !strings.Contains(out, "stubborn") {
		t.Errorf("a session that does not end: %v, %q", err, out)
	}
	if syscall.Kill(r.pid(dir), 0) != nil {
		t.Error("the daemon is gone and a session is not")
	}
	r.put(sessions, `{"items": [{"id": "a1"}, {"id": "b2"}], "total": 2}`)
	r.must(r.main, r.path("scripts/instance.py"), "stop", dir)
	r.reads(".dev/tmp/stopped", "a1\nb2\n")
}

func TestARestartReadsTheConfigurationAgain(t *testing.T) {
	r := newInstanceRig(t, standIn)
	dir := r.start()
	before := r.pid(dir)
	r.put(strings.TrimPrefix(dir, r.main+"/")+"/config.yaml", "changed")
	if out := r.must(r.main, r.path("scripts/instance.py"), "restart", dir); !strings.Contains(out, "127.0.0.1:4321") {
		t.Errorf("it does not say where it listens: %q", out)
	}
	if syscall.Kill(before, 0) == nil {
		t.Error("the one before still runs")
	}
	if after := r.pid(dir); after == before || syscall.Kill(after, 0) != nil {
		t.Errorf("process %d after %d", after, before)
	}
	r.reads(strings.TrimPrefix(dir, r.main+"/")+"/config.yaml", "changed")
	env, err := os.ReadFile(filepath.Join(dir, "data", "env"))
	if err != nil || !strings.Contains(string(env), "HOME="+dir+"/home\n") || strings.Contains(string(env), "GIT_AUTHOR_NAME") {
		t.Errorf("another environment: %v\n%s", err, env)
	}
}
