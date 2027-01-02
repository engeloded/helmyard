package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
)

// rig is a home with spaces in its name and a recording fake of the host.
type rig struct {
	t        *testing.T
	home     string
	source   string
	host     *Host
	out      *strings.Builder
	calls    []string
	answers  map[string]string
	fails    map[string]bool
	linger   bool
	active   bool
	health   string // the version that the daemon says, if not the installed one
	sessions []string
	options  Options
	editor   *fakeEditor // the host's own is nil until a test sets it
}

type fakeEditor struct {
	r                            *rig
	installed, refuses, noAnswer bool
	fails                        error
}

func (e *fakeEditor) Installed() bool { return e.installed }

func (e *fakeEditor) License(accept bool) (bool, error) {
	e.r.calls = append(e.r.calls, fmt.Sprintf("license %v", accept))
	if e.noAnswer {
		return false, errors.New("give --accept-vscode-license")
	}
	return accept || !e.refuses, nil
}

func (e *fakeEditor) Install(_ context.Context, accept bool) error {
	e.r.calls = append(e.r.calls, fmt.Sprintf("editor install %v", accept))
	e.installed = e.fails == nil
	return e.fails
}

func (e *fakeEditor) Uninstall(_ context.Context, purge bool) error {
	e.r.calls = append(e.r.calls, fmt.Sprintf("editor uninstall %v", purge))
	e.installed = false
	return e.fails
}

func (e *fakeEditor) BeginUninstall(context.Context) (func(context.Context, bool) error, func(), error) {
	return e.Uninstall, func() {}, nil
}

func (r *rig) withEditor() *fakeEditor {
	r.editor = &fakeEditor{r: r}
	r.host.Editor = r.editor
	return r.editor
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root := t.TempDir()
	r := &rig{t: t, home: filepath.Join(root, "a home"), source: filepath.Join(root, "sessionbay"),
		out: &strings.Builder{}, answers: map[string]string{"tmux -V": "tmux 3.3a\n",
			"systemctl --user is-system-running": "running\n"}, fails: map[string]bool{}}
	r.check(os.MkdirAll(r.home, 0o700))
	r.write(r.source, "program one")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	r.check(err)
	addr := l.Addr().String()
	r.check(l.Close())
	r.host = &Host{
		OS:   "linux", // the tests of macOS set theirs
		Home: r.home, User: "someone", UID: 1000, Run: r.run, Out: r.out, In: strings.NewReader(""),
		Env: map[string]string{"SESSIONBAY_ADDR": addr, "XDG_RUNTIME_DIR": filepath.Join(root, "run"),
			"PATH": filepath.Join(r.home, ".local", "bin")},
		LookPath:  func(name string) (string, error) { return "/usr/bin/" + name, nil },
		FindAgent: func(context.Context, string, string) error { return nil },
		Open:      func(string) (API, error) { return r, nil },
	}
	yes := true
	r.options = Options{Source: r.source, Version: "1.0.0", Commit: "abc", Hooks: &yes, Timeout: time.Second}
	return r
}

func (r *rig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) write(path, content string) {
	r.t.Helper()
	r.check(os.MkdirAll(filepath.Dir(path), 0o700))
	r.check(os.WriteFile(path, []byte(content), 0o700))
}

func (r *rig) run(_ context.Context, name string, args ...string) (string, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	switch {
	case r.fails[call]:
		return r.answers[call], errors.New("exit status 1")
	case strings.HasPrefix(call, "loginctl show-user"):
		return map[bool]string{true: "yes\n", false: "no\n"}[r.linger], nil
	case call == "loginctl enable-linger":
		r.linger = true
	case call == "loginctl disable-linger":
		r.linger = false
	case strings.HasPrefix(call, "launchctl bootstrap"):
		r.active = true
	case strings.HasPrefix(call, "launchctl bootout"):
		r.active = false
	case strings.HasPrefix(call, "launchctl print gui/1000/"):
		if !r.active {
			return "Could not find service\n", errors.New("exit status 113")
		}
		return "pid = 4321\n", nil
	case strings.HasPrefix(call, "systemctl --user restart"):
		r.active = true
	case strings.HasPrefix(call, "systemctl --user disable"):
		r.active = false
	case strings.HasPrefix(call, "systemctl --user is-active") && !r.active:
		return "inactive\n", errors.New("exit status 3")
	}
	return r.answers[call], nil
}

// Do is the daemon's API.
func (r *rig) Do(_ context.Context, method, path string, _ any) (json.RawMessage, error) {
	r.calls = append(r.calls, method+" "+path)
	switch {
	case path == "/api/healthz":
		version := r.options.Version
		if r.health != "" {
			version = r.health
		}
		return fmt.Appendf(nil, `{"version":%q,"commit":%q}`, version, r.options.Commit), nil
	case strings.HasPrefix(path, "/api/sessions?"):
		var items []string
		for _, id := range r.sessions {
			items = append(items, fmt.Sprintf(`{"ID":%q}`, id))
		}
		return []byte(`{"items":[` + strings.Join(items, ",") + `]}`), nil
	}
	return []byte("{}"), nil
}

// daemonRuns records this test's process as the running daemon.
func (r *rig) daemonRuns() {
	r.t.Helper()
	p := r.paths()
	info, err := appdir.OwnInfo(p.addr)
	r.check(err)
	r.check(os.MkdirAll(p.data, 0o700))
	r.check(appdir.WriteInfo(p.data, info))
}

func (r *rig) paths() paths {
	r.t.Helper()
	p, err := r.host.resolve(r.host.Env)
	r.check(err)
	return p
}

func (r *rig) install() error {
	r.calls = nil
	return Install(context.Background(), r.host, r.options)
}

func (r *rig) uninstall(removal Removal) error {
	r.calls = nil
	return Uninstall(context.Background(), r.host, removal)
}

// lacks finds every program but one.
func lacks(missing string) func(string) (string, error) {
	return func(name string) (string, error) {
		if name == missing {
			return "", fs.ErrNotExist
		}
		return "/usr/bin/" + name, nil
	}
}

// tree is every file and folder of the home, with content.
func (r *rig) tree(except ...string) map[string]string {
	r.t.Helper()
	tree := map[string]string{}
	r.check(filepath.WalkDir(r.home, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(r.home, path)
		if slices.Contains(except, name) {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			tree[name] = "folder"
			return nil
		}
		content, err := os.ReadFile(path)
		tree[name] = fmt.Sprintf("%s %s %s", info.Mode(), info.ModTime(), content)
		return err
	}))
	return tree
}

func (r *rig) read(path string) string {
	r.t.Helper()
	raw, err := os.ReadFile(path)
	r.check(err)
	return string(raw)
}

func (r *rig) called(prefix string) int {
	n := 0
	for _, call := range r.calls {
		if strings.HasPrefix(call, prefix) {
			n++
		}
	}
	return n
}
