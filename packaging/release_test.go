// Package packaging_test builds the release archive and installs from it, in a home of its
// own with stubs in place of systemd. Nothing here may reach the account's own home.
package packaging_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/macho"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// A push from a worktree starts these tests in a hook, with variables that would send every Git
// command here to the real repository.
func TestMain(m *testing.M) {
	for _, variable := range os.Environ() {
		if name, _, _ := strings.Cut(variable, "="); strings.HasPrefix(name, "GIT_") {
			_ = os.Unsetenv(name)
		}
	}
	// The vulnerability database changes by the day and is not what is tested here.
	_ = os.Setenv("SESSIONBAY_GOVULNCHECK", "true")
	os.Exit(m.Run())
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	check(t, os.MkdirAll(filepath.Dir(path), 0o700))
	check(t, os.WriteFile(path, []byte(content), mode))
}

func command(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// sourceCopy is a clean repository of what is here now, with a page in place of the built ones.
func sourceCopy(t *testing.T) string {
	t.Helper()
	list := exec.Command("git", "ls-files", "-z", "-co", "--exclude-standard")
	list.Dir = ".."
	out, err := list.Output()
	if err != nil {
		t.Skipf("no git repository: %v", err)
	}
	dir := t.TempDir()
	for _, name := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		// A link stays one: it can lead to a folder.
		if target, err := os.Readlink(filepath.Join("..", name)); err == nil {
			check(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700))
			check(t, os.Symlink(target, filepath.Join(dir, name)))
			continue
		}
		raw, err := os.ReadFile(filepath.Join("..", name))
		if os.IsNotExist(err) {
			continue
		}
		check(t, err)
		write(t, filepath.Join(dir, name), string(raw), 0o700)
	}
	command(t, dir, "git", "init", "-q")
	command(t, dir, "git", "add", "-A")
	command(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "copy")
	return dir
}

// target is this system, as the archives name it.
const target = runtime.GOOS + "-" + runtime.GOARCH

// build makes the archives of a version and returns the bytes of this system's.
func build(t *testing.T, source, version string) []byte {
	t.Helper()
	command(t, source, "packaging/release.sh", version)
	raw, err := os.ReadFile(filepath.Join(source, "dist", "sessionbay-"+version+"-"+target+".tar.gz"))
	check(t, err)
	command(t, filepath.Join(source, "dist"), "sh", "-c", "if command -v sha256sum >/dev/null; then sha256sum -c SHA256SUMS; else shasum -a 256 -c SHA256SUMS; fi")
	for arch, signed := range map[string]bool{"arm64": true, "amd64": false} {
		mac, err := os.ReadFile(filepath.Join(source, "dist", "sessionbay-"+version+"-darwin-"+arch+".tar.gz"))
		check(t, err)
		checkMac(t, unpack(t, mac), arch, signed)
	}
	return raw
}

// checkMac looks at what only a Mac would run: an Apple processor refuses a program without
// a signature.
func checkMac(t *testing.T, dir, arch string, signed bool) {
	t.Helper()
	script, err := os.ReadFile(filepath.Join(dir, "install.sh"))
	check(t, err)
	if !strings.Contains(string(script), "\nos=darwin\narch="+arch+"\n") {
		t.Errorf("%s: install.sh is not for it", arch)
	}
	program, err := macho.Open(filepath.Join(dir, "sessionbay"))
	check(t, err)
	defer program.Close()
	const codeSignature = 0x1d // LC_CODE_SIGNATURE
	has := slices.ContainsFunc(program.Loads, func(load macho.Load) bool {
		return program.ByteOrder.Uint32(load.Raw()) == codeSignature
	})
	if signed && !has {
		t.Errorf("%s: the program is not signed", arch)
	}
}

// unpack writes the archive into a new folder and returns that of the release.
func unpack(t *testing.T, archive []byte) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "un packed")
	zipped, err := gzip.NewReader(bytes.NewReader(archive))
	check(t, err)
	files := tar.NewReader(zipped)
	var names []string
	for {
		head, err := files.Next()
		if err == io.EOF {
			break
		}
		check(t, err)
		if head.Typeflag == tar.TypeReg {
			content, err := io.ReadAll(files)
			check(t, err)
			write(t, filepath.Join(dir, head.Name), string(content), head.FileInfo().Mode())
			names = append(names, head.Name)
		}
	}
	want := []string{"INSTALL", "LICENSE", "NOTICE", "THIRD_PARTY_LICENSES", "sessionbay", "install.sh"}
	if len(names) != len(want) {
		t.Fatalf("the archive holds %q", names)
	}
	for i, name := range want {
		if filepath.Base(names[i]) != name {
			t.Fatalf("the archive holds %q", names)
		}
	}
	return filepath.Join(dir, filepath.Dir(names[0]))
}

const systemctl = `#!/bin/sh
stop() {
	[ -f "$STATE/pid" ] || return 0
	pid=$(/bin/cat "$STATE/pid")
	kill "$pid" 2>/dev/null
	while kill -0 "$pid" 2>/dev/null; do /bin/sleep 0.05; done
	/bin/rm -f "$STATE/pid"
}
echo "$*" >>"$STATE/calls"
shift
case "$1" in
is-system-running) echo running ;;
restart)
	stop
	SESSIONBAY_SESSION_PATH=$PATH "$HOME/.local/bin/sessionbay" serve >>"$STATE/log" 2>&1 </dev/null &
	echo $! >"$STATE/pid" ;;
disable | stop) stop ;;
show) [ -f "$STATE/pid" ] && /bin/cat "$STATE/pid" ;;
is-active) [ -f "$STATE/pid" ] && kill -0 "$(/bin/cat "$STATE/pid")" ;;
esac
`

const loginctl = `#!/bin/sh
case "$1" in
show-user) [ -f "$STATE/linger" ] && echo yes || echo no ;;
enable-linger) : >"$STATE/linger" ;;
disable-linger) /bin/rm -f "$STATE/linger" ;;
esac
`

// needSystemdStubs keeps a test to Linux. On macOS the program would talk to the launchd of the
// account, for which host_test.go is.
func needSystemdStubs(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the stand-ins are for systemd")
	}
}

// sandboxFolder begins the name of the folder of each sandbox. It is short, for the socket's path.
const sandboxFolder = "sb-pkg-"

// sandbox is a home, its folders and the stubs, with an environment made from nothing.
type sandbox struct {
	t                *testing.T
	root, home, stub string
	data             string
	env              []string
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	root, err := os.MkdirTemp("", sandboxFolder)
	check(t, err)
	s := &sandbox{t: t, root: root, home: filepath.Join(root, "a home"), stub: filepath.Join(root, "stub")}
	account, err := user.Current()
	check(t, err)
	if s.home == account.HomeDir || strings.HasPrefix(account.HomeDir, s.home) {
		t.Fatal("the test's home is the account's own")
	}
	state := filepath.Join(root, "state")
	for _, dir := range []string{s.home, s.stub, state, filepath.Join(root, "run")} {
		check(t, os.MkdirAll(dir, 0o700))
	}
	write(t, filepath.Join(s.stub, "systemctl"), systemctl, 0o700)
	write(t, filepath.Join(s.stub, "loginctl"), loginctl, 0o700)
	write(t, filepath.Join(s.stub, "systemd-run"), "#!/bin/sh\nexit 1\n", 0o700)
	write(t, filepath.Join(s.stub, "journalctl"), "#!/bin/sh\n/bin/cat \"$STATE/log\"\n", 0o700)
	for _, agent := range []string{"claude", "codex"} {
		write(t, filepath.Join(s.stub, agent), "#!/bin/sh\nexec /bin/sleep 300\n", 0o700)
	}
	for _, name := range []string{"tmux", "sh", "uname", "id", "dirname"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("no %s: %v", name, err)
		}
		check(t, os.Symlink(path, filepath.Join(s.stub, name)))
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	addr := l.Addr().String()
	check(t, l.Close())
	s.data = filepath.Join(s.home, "my data")
	s.env = []string{"HOME=" + s.home, "PATH=" + s.stub, "STATE=" + state, "XDG_RUNTIME_DIR=" + filepath.Join(root, "run"),
		"SESSIONBAY_DATA_DIR=" + s.data, "SESSIONBAY_ADDR=" + addr}
	t.Cleanup(func() {
		if raw, err := os.ReadFile(filepath.Join(state, "pid")); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 1 {
				_ = syscall.Kill(pid, syscall.SIGTERM)
			}
		}
		tmux := exec.Command("tmux", "-S", filepath.Join(root, "run", "sessionbay", "tmux.sock"), "kill-server")
		_ = tmux.Run() // there is none when the test passed
		if t.Failed() {
			log, _ := os.ReadFile(filepath.Join(state, "log"))
			t.Logf("daemon:\n%s", log)
		}
		_ = os.RemoveAll(root)
	})
	return s
}

func (s *sandbox) run(program string, args ...string) string {
	s.t.Helper()
	return s.answer("", program, args...)
}

func (s *sandbox) answer(input, program string, args ...string) string {
	s.t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Stdin = strings.NewReader(input)
	cmd.Env, cmd.Dir = s.env, s.home
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("%s %q: %v\n%s", program, args, err, out)
	}
	return string(out)
}

// testPage is in every program that these tests build.
const testPage = "<title>test page</title>"

// keepAccount fails the test if it wrote into the account's own home what an install would.
func keepAccount(t *testing.T) {
	t.Helper()
	account, err := user.Current()
	check(t, err)
	before := installFiles(account.HomeDir)
	t.Cleanup(func() {
		for _, file := range leaks(account.HomeDir, before) {
			t.Errorf("the test reached the account's own home: %s", file)
		}
	})
}

// accountFile is a file of the account's own home.
type accountFile struct {
	state string // its size and time
	hooks int    // how many hooks of a SessionBay are in it
}

// hooksIn counts the hooks in the settings of an agent.
func hooksIn(path string) int {
	if filepath.Ext(path) != ".json" {
		return 0
	}
	content, _ := os.ReadFile(path)
	return bytes.Count(content, []byte("# sessionbay-hook"))
}

// installFiles are the files of a home that an install would write.
func installFiles(home string) map[string]accountFile {
	seen := map[string]accountFile{}
	for _, name := range []string{".config/systemd/user", ".local/bin", ".claude/settings.json", ".codex/hooks.json"} {
		path := filepath.Join(home, name)
		// The time of a folder says only that one of its files is another.
		_ = filepath.WalkDir(path, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				if info, err := e.Info(); err == nil {
					seen[p] = accountFile{strconv.FormatInt(info.Size(), 10) + " " + info.ModTime().String(), hooksIn(p)}
				}
			}
			return nil
		})
	}
	return seen
}

// leaks are the files that are gone since before or have fewer hooks, and those that a test wrote: they hold its
// page or name the folder of a sandbox. The account's own SessionBay and other programs can be updated while the tests run, so
// another time alone says nothing.
func leaks(home string, before map[string]accountFile) (out []string) {
	now := installFiles(home)
	for path := range before {
		if _, there := now[path]; !there {
			out = append(out, path+" is gone")
		}
	}
	for path, file := range now {
		if before[path] == file {
			continue
		}
		var content []byte
		target, err := os.Readlink(path)
		if err == nil {
			content = []byte(target)
		} else {
			content, err = os.ReadFile(path)
		}
		switch {
		case err != nil:
			out = append(out, path+" cannot be read")
		case file.hooks < before[path].hooks:
			out = append(out, path+" has lost hooks")
		case bytes.Contains(content, []byte(testPage)) || bytes.Contains(content, []byte(sandboxFolder)):
			out = append(out, path+" was written")
		}
	}
	slices.Sort(out)
	return out
}

func TestALeakIsToldFromAnUpdate(t *testing.T) {
	home := t.TempDir()
	program, unit, hooks := filepath.Join(home, ".local/bin/sessionbay"), filepath.Join(home, ".config/systemd/user/sessionbay.service"), filepath.Join(home, ".codex/hooks.json")
	dropIn, claude := filepath.Join(unit+".d", "more.conf"), filepath.Join(home, ".claude/settings.json")
	for _, file := range []string{program, unit, hooks, dropIn, claude} {
		check(t, os.MkdirAll(filepath.Dir(file), 0o700))
	}
	for _, file := range []string{program, unit, hooks} {
		write(t, file, "old", 0o600)
	}
	write(t, claude, "sessionbay hook claude # sessionbay-hook", 0o600)
	before := installFiles(home)
	write(t, program, "an update of the account's own", 0o600)
	write(t, claude, "another setting, and sessionbay hook claude # sessionbay-hook", 0o600)
	if got := leaks(home, before); got != nil {
		t.Errorf("an update is taken for a leak: %q", got)
	}
	write(t, program, "a build with "+testPage, 0o600)
	write(t, unit, "Environment=\"PATH="+filepath.Join(os.TempDir(), sandboxFolder+"1", "stub")+"\"", 0o600)
	write(t, dropIn, "# "+sandboxFolder, 0o600)
	write(t, claude, "another setting", 0o600)
	check(t, os.Remove(hooks))
	want := []string{hooks + " is gone", unit + " was written", dropIn + " was written", program + " was written", claude + " has lost hooks"}
	slices.Sort(want)
	if got := leaks(home, before); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// pages stand in for the built ones.
func pages(t *testing.T, source string) {
	t.Helper()
	write(t, filepath.Join(source, "internal/webui/dist/index.html"), testPage, 0o600)
	write(t, filepath.Join(source, "internal/webui/dist/licences/npm-packages.txt"), "some-npm-package 1.0.0 (MIT)\n", 0o600)
}

func TestReleaseInstallUpgradeAndUninstall(t *testing.T) {
	needSystemdStubs(t)
	keepAccount(t)
	source := sourceCopy(t)
	pages(t, source)
	first := build(t, source, "1.0.0")
	if !bytes.Equal(first, build(t, source, "1.0.0")) {
		t.Fatal("two builds of one commit differ")
	}
	raw, err := os.ReadFile(filepath.Join(unpack(t, first), "THIRD_PARTY_LICENSES"))
	check(t, err)
	for _, of := range []string{"The Go programming language", "Copyright 2009 The Go Authors", "modernc.org/sqlite v", "github.com/gorilla/websocket v", "some-npm-package"} {
		if !bytes.Contains(raw, []byte(of)) {
			t.Errorf("no licence of %s", of)
		}
	}
	s := newSandbox(t)
	program := filepath.Join(s.home, ".local", "bin", "sessionbay")

	dry := s.run(filepath.Join(unpack(t, first), "install.sh"), "--dry-run")
	if entries, err := os.ReadDir(s.home); err != nil || len(entries) != 0 {
		t.Fatalf("the dry run wrote %v:\n%s", entries, dry)
	}
	out := s.run(filepath.Join(unpack(t, first), "install.sh"), "--hooks", "--no-vscode")
	if !strings.Contains(out, "/login#code=") || !strings.Contains(s.run(program, "version"), "sessionbay 1.0.0 (commit ") {
		t.Fatal(out)
	}

	// From here on a shell that lacks the variable of the install.
	s.env = slices.DeleteFunc(s.env, func(kv string) bool { return strings.HasPrefix(kv, "SESSIONBAY_DATA_DIR=") })
	if out := s.run(program, "login"); !strings.Contains(out, "/login#code=") {
		t.Error(out)
	}
	id, _, _ := strings.Cut(s.run(program, "launch", "--cwd", s.home), "\n")
	out = s.run(filepath.Join(unpack(t, build(t, source, "1.1.0")), "install.sh"))
	if !strings.Contains(out, "1.1.0 is installed") {
		t.Fatal(out)
	}
	if list := s.run(program, "list"); !strings.Contains(list, id) || !strings.Contains(list, "running") {
		t.Fatalf("the session did not live on:\n%s", list)
	}
	if !strings.Contains(s.run(program+".previous", "version"), "1.0.0") {
		t.Error("the old program is not kept")
	}

	out = s.run(program, "uninstall", "--stop-sessions")
	for _, path := range []string{program, program + ".previous", filepath.Join(s.home, ".config"),
		filepath.Join(s.home, ".claude"), filepath.Join(s.home, ".codex"), filepath.Join(s.root, "run", "sessionbay")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			left, _ := filepath.Glob(path + "/*")
			t.Errorf("%s is left: %v %v\n%s", path, err, left, out)
		}
	}
	if _, err := os.Stat(filepath.Join(s.home, "my data", "ledger.db")); err != nil {
		t.Errorf("the data did not stay: %v", err)
	}
	// A purge later knows every file that a daemon made, and where.
	out = s.answer("delete\n", filepath.Join(unpack(t, first), "sessionbay"), "uninstall", "--purge")
	for _, path := range []string{filepath.Join(s.home, "my data"), filepath.Join(s.home, ".local", "share", "sessionbay")} {
		if left, err := filepath.Glob(path + "/*"); err != nil || len(left) > 0 {
			t.Errorf("left %q\n%s", left, out)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s is left: %v\n%s", path, err, out)
		}
	}
}

func TestAReleaseIsRefused(t *testing.T) {
	source := sourceCopy(t)
	refused := func(version, says string) {
		cmd := exec.Command("packaging/release.sh", version)
		cmd.Dir = source
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), says) {
			t.Errorf("%q: %v: %s", version, err, out)
		}
	}
	refused("", "x.y.z")
	refused("1.0.0", "web pages are not built")
	write(t, filepath.Join(source, "new-file"), "", 0o600)
	refused("1.0.0", "not clean")

	check(t, os.Remove(filepath.Join(source, "new-file")))
	// The pages are not in git, so the tree stays clean.
	write(t, filepath.Join(source, "internal", "webui", "dist", "index.html"), "page", 0o600)
	write(t, filepath.Join(source, "internal", "webui", "dist", "licences", "npm-packages.txt"), "licences", 0o600)
	t.Setenv("SESSIONBAY_GOVULNCHECK", "false")
	refused("1.0.0", "found vulnerabilities")
}
