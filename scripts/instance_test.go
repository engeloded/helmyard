package scripts_test

import (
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
    echo '{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "'"$0"' hook"}]}]}}' | tee "$4" > "$6" ;;
fails) exit 3 ;;
*) echo "$BAY_DATA_DIR $*" ;;
esac
`

func newInstanceRig(t *testing.T, program string) skillsRig {
	t.Helper()
	r := newSkillsRig(t)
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

func (r skillsRig) start(args ...string) string {
	r.t.Helper()
	out := r.must(r.main, r.path("scripts/instance.py"), append([]string{"start", "bin/bay"}, args...)...)
	dir, _, _ := strings.Cut(out, "\n")
	r.t.Cleanup(func() { _, _ = r.run(r.main, r.path("scripts/instance.py"), "stop", dir) })
	return dir
}

func (r skillsRig) pid(dir string) int {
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
	for _, command := range []string{"install", "uninstall", "update", "hooks", "editor", "remote", "network"} {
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

func (r skillsRig) nothingLeft() {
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
