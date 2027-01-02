package editor

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// rig is a home of its own, a fake of the host's commands, a server with a tiny fake "code" in
// place of Microsoft's, and a fake editor that listens while its unit runs.
type rig struct {
	t         *testing.T
	home      string
	e         *Editor
	out       *strings.Builder
	calls     []string
	fails     map[string]bool
	active    bool
	server    *http.Server
	listener  net.Listener
	answers   []int // of the editor's page, in order; the last one stays
	downloads int
	archive   []byte
}

func archive(t *testing.T, names ...string) []byte {
	t.Helper()
	var raw bytes.Buffer
	zipped := gzip.NewWriter(&raw)
	files := tar.NewWriter(zipped)
	for _, name := range names {
		content := "#!/bin/sh\n# fake\n"
		if err := files.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := files.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root, err := os.MkdirTemp("", "hy") // short, for the socket's path
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	r := &rig{t: t, home: filepath.Join(root, "a home"), out: &strings.Builder{}, fails: map[string]bool{}, answers: []int{200}}
	r.check(os.MkdirAll(r.home, 0o700))
	r.archive = archive(t, "../evil", "other", "code")
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.downloads++
		if q.URL.Path != "/1.2.3/"+r.e.platform()+"/stable" {
			http.NotFound(w, q)
			return
		}
		_, _ = w.Write(r.archive)
	}))
	t.Cleanup(web.Close)
	t.Cleanup(r.stop)
	sum := sha256.Sum256(r.archive)
	r.e = &Editor{Home: r.home, DataDir: filepath.Join(r.home, "my 100% $data"), RuntimeDir: filepath.Join(root, "run"),
		OS: "linux", Arch: "amd64", Run: r.run, Out: r.out, Line: func() (string, error) { return "", errors.New("nobody") },
		Pin: Pin{"1.2.3", "abc", map[string]string{"cli-linux-x64": hex.EncodeToString(sum[:])}}, Downloads: web.URL, Client: web.Client(),
		Timeout: 5 * time.Second, Poll: 5 * time.Millisecond}
	return r
}

func (r *rig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) run(_ context.Context, name string, args ...string) (string, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	if r.fails[call] {
		return "why", errors.New("exit status 1")
	}
	switch call {
	case "systemctl --user is-system-running":
		return "running\n", nil
	case "systemctl --user restart " + UnitName:
		r.stop()
		r.listen()
	case "systemctl --user stop " + UnitName, "systemctl --user disable --now " + UnitName, "launchctl bootout gui/501/local.sessionbay.editor":
		r.stop()
	case "launchctl bootstrap gui/501 " + r.e.unitPath():
		r.listen()
	case "launchctl print gui/501/local.sessionbay.editor":
		if !r.active {
			return "Could not find service", errors.New("exit status 113")
		}
		return "local.sessionbay.editor = {\n\tpid = 77\n}", nil
	case "systemctl --user is-active " + UnitName:
		if !r.active {
			return "inactive\n", errors.New("exit status 3")
		}
	}
	return "", nil
}

func (r *rig) listen() {
	dir := r.e.socketDir()
	r.check(os.MkdirAll(dir, 0o700))
	l, err := net.Listen("unix", filepath.Join(dir, socketName))
	r.check(err)
	r.listener = l
	answers := r.answers
	r.server = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path != "/vscode/" {
			http.NotFound(w, q)
			return
		}
		w.WriteHeader(answers[0])
		answers = answers[min(1, len(answers)-1):]
	})}
	go func(s *http.Server) { _ = s.Serve(l) }(r.server)
	r.active = true
}

func (r *rig) stop() {
	if r.listener != nil {
		_ = r.listener.Close()
		r.listener = nil
	}
	if r.server != nil {
		_ = r.server.Close()
		r.server = nil
	}
	r.active = false
}

func (r *rig) install(accept bool) error {
	r.calls = nil
	return r.e.Install(context.Background(), accept)
}

func (r *rig) called(verb string) int {
	n := 0
	for _, call := range r.calls {
		if strings.HasPrefix(call, "systemctl --user "+verb) {
			n++
		}
	}
	return n
}

// files are the names of all that is in the home.
func (r *rig) files() []string {
	var names []string
	r.check(filepath.WalkDir(r.home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			name, _ := filepath.Rel(r.home, path)
			names = append(names, name)
		}
		return err
	}))
	return names
}

func (r *rig) state() State {
	r.t.Helper()
	state, err := Read(r.e.DataDir)
	r.check(err)
	return state
}

func TestNothingIsDownloadedBeforeYes(t *testing.T) {
	r := newRig(t)
	if err := r.install(false); err == nil || !strings.Contains(err.Error(), "--accept-vscode-license") {
		t.Errorf("nobody to ask: %v", err)
	}
	for _, want := range []string{"Microsoft VS Code Server 1.2.3", LicenseLink, "no part of SessionBay", "send data", "do not host"} {
		if !strings.Contains(r.out.String(), want) {
			t.Errorf("the license does not say %q", want)
		}
	}
	r.e.Terminal = true
	for _, answer := range []string{"", "y", "no"} {
		r.e.Line = func() (string, error) { return answer, nil }
		if err := r.install(false); err == nil || !strings.Contains(err.Error(), "not accepted") {
			t.Errorf("%q: %v", answer, err)
		}
	}
	if r.downloads != 0 || len(r.files()) != 0 || r.called("restart") != 0 {
		t.Fatalf("%d downloads, %q", r.downloads, r.files())
	}
	r.e.Line = func() (string, error) { return "yes", nil }
	r.check(r.install(false))
	record, err := readRecord(Dir(r.e.DataDir))
	r.check(err)
	if l := record.License; l.Version != "1.2.3" || l.Link != LicenseLink || time.Since(l.AcceptedAt) > time.Minute {
		t.Errorf("%+v", l)
	}
	// A new version asks again, the same one does not.
	again := *r.e
	again.accepted, again.Terminal = time.Time{}, false
	if ok, err := again.License(false); !ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
	again.Pin.Version = "1.2.4"
	if _, err := again.License(false); err == nil {
		t.Error("a new version did not ask")
	}
}

func TestABadDownloadLeavesNothing(t *testing.T) {
	for name, spoil := range map[string]func(*rig){
		"checksum":   func(r *rig) { r.e.Pin.SHA256 = map[string]string{"cli-linux-x64": strings.Repeat("0", 64)} },
		"not found":  func(r *rig) { r.e.Pin.Version = "9" },
		"no program": func(r *rig) { r.setArchive(archive(t, "x/code")) },
		"no archive": func(r *rig) { r.setArchive([]byte("x")) },
		"http":       func(r *rig) { r.e.Downloads = strings.Replace(r.e.Downloads, "https", "http", 1) },
		"redirect to http": func(r *rig) {
			web := httptest.NewTLSServer(http.RedirectHandler("http://127.0.0.1:1/", http.StatusFound))
			t.Cleanup(web.Close)
			r.e.Downloads, r.e.Client = web.URL, web.Client()
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			spoil(r)
			if err := r.install(true); err == nil {
				t.Fatal("installed")
			}
			if _, err := os.Stat(Dir(r.e.DataDir)); !os.IsNotExist(err) || len(r.files()) != 0 {
				t.Errorf("left %q", r.files())
			}
			if r.called("restart")+r.called("enable")+r.called("daemon-reload") != 0 {
				t.Errorf("%q", r.calls)
			}
		})
	}
}

func (r *rig) setArchive(raw []byte) {
	sum := sha256.Sum256(raw)
	r.archive, r.e.Pin.SHA256 = raw, map[string]string{r.e.platform(): hex.EncodeToString(sum[:])}
}

func TestInstallAgainUpgradeAndUninstall(t *testing.T) {
	r := newRig(t)
	r.answers = []int{202, 202, 500, 200}
	r.check(r.install(true))
	program := filepath.Join(r.e.cliDir(), "1.2.3", "code")
	if info, err := os.Stat(program); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", info, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(program)); len(entries) != 1 {
		t.Errorf("more than the program: %v", entries)
	}
	if s := r.state(); !s.Installed || s.Version != "1.2.3" || !s.Running() || s.Socket != filepath.Join(r.e.RuntimeDir, "sessionbay-editor", "editor.sock") {
		t.Errorf("%+v", s)
	}
	if status, err := r.e.Status(context.Background()); err != nil || !status.Active || status.Pinned != "1.2.3" {
		t.Errorf("%+v %v", status, err)
	}

	r.check(r.install(false))
	if r.downloads != 1 || r.called("restart") != 0 {
		t.Errorf("again: %d downloads, %q", r.downloads, r.calls)
	}
	r.stop()
	if r.state().Running() {
		t.Error("runs without a socket")
	}
	r.check(r.install(false))
	if r.called("restart") != 1 {
		t.Errorf("one that was stopped: %q", r.calls)
	}

	// An upgrade whose restart fails is reported, and the next install completes it.
	r.e.Pin.Commit = "other"
	restart := "systemctl --user restart " + UnitName
	r.fails[restart] = true
	if err := r.install(false); err == nil || !strings.Contains(err.Error(), "why") {
		t.Fatal(err)
	}
	r.fails[restart] = false
	r.check(r.install(false))
	if r.called("restart") != 1 {
		t.Errorf("%q", r.calls)
	}
	r.check(os.MkdirAll(filepath.Join(r.e.cliDir(), "1.2.2"), 0o700))
	r.check(r.install(false))
	if entries, _ := os.ReadDir(r.e.cliDir()); len(entries) != 1 {
		t.Errorf("older programs stay: %v", entries)
	}

	settings := SettingsFile(r.e.DataDir)
	for _, path := range []string{settings, filepath.Join(Dir(r.e.DataDir), "server", "x")} {
		r.check(os.MkdirAll(filepath.Dir(path), 0o700))
		r.check(os.WriteFile(path, []byte("{}"), 0o600))
	}
	r.calls = nil
	r.check(r.e.Uninstall(context.Background(), false))
	rel, _ := filepath.Rel(r.home, settings)
	if got := r.files(); !slices.Equal(got, []string{rel}) || r.called("disable --now "+UnitName) != 1 || !strings.Contains(r.out.String(), "Kept: ") {
		t.Errorf("%q, %q", got, r.calls)
	}
	r.check(r.e.Uninstall(context.Background(), true))
	if got := r.files(); len(got) != 0 {
		t.Errorf("purged, and left %q", got)
	}
	r.calls = nil
	r.out.Reset()
	r.check(r.e.Uninstall(context.Background(), false))
	if len(r.calls) != 0 || r.out.Len() != 0 {
		t.Errorf("nothing was installed: %q %s", r.calls, r.out)
	}
}

func TestAnEditorThatDoesNotOpenIsReported(t *testing.T) {
	for name, c := range map[string]struct {
		answers []int
		says    string
	}{"blocked": {[]int{500}, "answers 500"}, "never ends": {[]int{202}, "did not end"}} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.answers, r.e.Timeout = c.answers, 300*time.Millisecond
			err := r.install(true)
			if err == nil || !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "proxy") {
				t.Fatal(err)
			}
			if !slices.Contains(r.calls, "journalctl --user --unit "+UnitName+" --lines 20 --no-pager") {
				t.Errorf("%q", r.calls)
			}
		})
	}
}

func TestWhatIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(*rig)
		says  string
	}{
		"other arch": {func(r *rig) { r.e.Arch = "riscv64" }, "not available for linux on riscv64"},
		"no systemd": {func(r *rig) { r.fails["systemctl --user is-system-running"] = true }, "systemd"},
		"no runtime": {func(r *rig) { r.e.RuntimeDir = "" }, "XDG_RUNTIME_DIR"},
		"line break": {func(r *rig) { r.e.DataDir += "\n" }, "line break"},
		"foreign unit": {func(r *rig) {
			r.check(os.MkdirAll(filepath.Dir(r.e.unitPath()), 0o700))
			r.check(os.WriteFile(r.e.unitPath(), []byte("[Service]\n"), 0o600))
		}, "not of this installer"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			c.spoil(r)
			if err := r.install(true); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v", err)
			}
			if r.downloads != 0 {
				t.Error("downloaded")
			}
			r.check(r.e.Uninstall(context.Background(), false))
			if _, err := os.Stat(r.e.unitPath()); name == "foreign unit" && err != nil {
				t.Error("a foreign unit was removed")
			}
		})
	}
}

func TestAnEditorThatCannotBeStoppedStays(t *testing.T) {
	r := newRig(t)
	r.check(r.install(true))
	disable := "systemctl --user disable --now " + UnitName
	r.fails[disable] = true
	if err := r.e.Uninstall(context.Background(), false); err == nil || !r.state().Installed {
		t.Errorf("%v", err)
	}
	r.stop()
	r.check(r.e.Uninstall(context.Background(), false))
}

func TestUnit(t *testing.T) {
	r := newRig(t)
	dir := Dir(r.e.DataDir)
	raw, err := unitWith(unitStart, r.program(), dir, serverData(dir), r.e.Pin)
	r.check(err)
	text := string(raw)
	for _, want := range []string{`"%t/sessionbay-editor" "` + strings.NewReplacer("%", "%%", "$", "$$").Replace(r.e.DataDir) + `/editor/cli/1.2.3/code" serve-web`, "RuntimeDirectoryMode=0700\n", `--socket-path "%t/sessionbay-editor/editor.sock"`,
		"--server-base-path /vscode ", `--default-folder "%h"`, "--commit-id abc", "--disable-telemetry\n", "MemoryHigh=50%\n", "MemoryMax=75%\n", "OOMPolicy=continue\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "Environment") {
		t.Error("the unit sets variables")
	}

	// The command as systemd hands it on: the program gets its arguments, and nothing of the app's own variables.
	// VS Code puts a socket that asks for no token into the folder for temporary files, whatever the profile
	// says of it.
	_, rest, _ := strings.Cut(text, "-c '")
	script, _, _ := strings.Cut(rest, "'")
	script = strings.ReplaceAll(script, "$$", "$")
	print := r.printer()
	cmd := exec.Command("/bin/sh", "-c", script, r.program(), ExecCommand, "/private run", print, "a b", "c")
	cmd.Env = r.printEnv("/bin/bash")
	if out, err := cmd.Output(); err != nil || string(out) != "||kept|of the profile|/private run|a b|c\n" {
		t.Errorf("%v %q", err, out)
	}

	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("no systemd-analyze")
	}
	path := filepath.Join(t.TempDir(), UnitName)
	r.check(os.WriteFile(path, raw, 0o600))
	cmd = exec.Command(analyze, "--user", "verify", path)
	cmd.Env = []string{"HOME=" + r.home, "XDG_RUNTIME_DIR=" + t.TempDir(), "PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); strings.Contains(string(out), UnitName) {
		t.Errorf("%v: %s", err, out)
	}
}

func TestABrokenRecordIsNoEditor(t *testing.T) {
	r := newRig(t)
	r.check(os.MkdirAll(Dir(r.e.DataDir), 0o700))
	r.check(os.WriteFile(filepath.Join(Dir(r.e.DataDir), recordName), []byte("{"), 0o600))
	if s, err := Read(r.e.DataDir); err == nil || s.Installed || r.e.Installed() {
		t.Errorf("%+v %v", s, err)
	}
}

// program is the app's own, which here is this test.
func (r *rig) program() string {
	r.t.Helper()
	program, err := r.e.program()
	r.check(err)
	return program
}

// printer stands for VS Code and prints what it was given, below a login shell with a profile.
func (r *rig) printer() string {
	r.t.Helper()
	path := filepath.Join(r.home, "print it")
	r.check(os.WriteFile(path, []byte("#!/bin/sh\necho \"$SESSIONBAY_DATA_DIR|$SESSIONBAY_X|$OTHER|$NAMED|$TMPDIR|$1|$2\"\n"), 0o700))
	for _, name := range []string{".bash_profile", ".zprofile"} {
		r.check(os.WriteFile(filepath.Join(r.home, name), []byte("export TMPDIR=/of/the/profile NAMED='of the profile'\necho noise\n"), 0o600))
	}
	return path
}

func (r *rig) printEnv(shell string) []string {
	return []string{"HOME=" + r.home, "SHELL=" + shell, "PATH=/usr/bin:/bin", "TMPDIR=/tmp", "SESSIONBAY_DATA_DIR=secret", "SESSIONBAY_X=secret", "OTHER=kept"}
}

// The editor that an older version of the app started does the same. Its service stays as it is, since a restart
// would end what runs in its terminals.
func TestAnOlderServiceOfTheSameVersionStays(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		r := newRig(t)
		if goos == "darwin" {
			r = newMac(t)
		}
		dir := Dir(r.e.DataDir)
		of := func(pin Pin) []byte {
			e := *r.e
			e.Pin = pin
			if goos == "darwin" {
				before, err := e.plistBefore(map[string]string{"SHELL": "/bin/zsh", "PATH": "/other"})
				r.check(err)
				return before
			}
			before, err := unitWith(unitStartBefore, "", dir, serverData(dir), pin)
			r.check(err)
			return before
		}
		r.check(os.MkdirAll(filepath.Dir(r.e.unitPath()), 0o700))
		for _, c := range []struct {
			pin   Pin
			stays bool
		}{{r.e.Pin, true}, {Pin{Version: "1.0.0", Commit: "old"}, false}} {
			before := of(c.pin)
			r.check(os.WriteFile(r.e.unitPath(), before, 0o600))
			got, err := r.e.wanted()
			r.check(err)
			if _, err := os.Stat("/bin/bash"); string(got) == string(before) != (c.stays && err == nil) || !c.stays && !strings.Contains(string(got), ExecCommand) {
				t.Errorf("%s, %s:\n%s", goos, c.pin.Version, got)
			}
		}
	}
}
