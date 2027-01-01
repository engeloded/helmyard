package install

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/legacy"
	"github.com/engeloded/sessionbay/internal/store"
)

// oldRig is a rig with an install of the earlier name, with two open sessions, and everything of it
// that a move has to take along.
type oldRig struct {
	*rig
	old      map[string]string // its files and their content, which have to stay
	activity string
}

func (r *rig) at(parts ...string) string { return filepath.Join(append([]string{r.home}, parts...)...) }

const peerID = "0123456789abcdef"

func newOldRig(t *testing.T) *oldRig {
	t.Helper()
	r := &oldRig{rig: newRig(t), old: map[string]string{}, activity: "idle"}
	r.options.Hooks, r.options.Move = nil, true
	data, config, program := r.at(".local", "share", legacy.Name), r.at(".config", legacy.Name), r.at(".local", "bin", legacy.Name)
	unit := r.at(".config", "systemd", "user", legacy.Unit)
	put := func(path, content string) {
		r.write(path, content)
		if strings.HasPrefix(path, data) || strings.HasPrefix(path, config) {
			r.old[path] = content
		}
	}
	put(program, "the old program")
	put(unit, "the old unit")
	put(filepath.Join(config, "config.yaml"), "prompt: "+config+"/prompt.md\nalso: ~/.local/share/"+legacy.Name+"/x\ncwd: /src/"+legacy.Name+"\n")
	put(filepath.Join(data, "webpush.json"), `{"key":"kept"}`)
	put(filepath.Join(data, "server-id"), peerID)
	put(filepath.Join(data, "browser-host"), strings.Repeat("ab", 16)+legacy.HostSuffix)
	put(filepath.Join(data, "token"), "of a running daemon")
	put(filepath.Join(data, "servers", "one", "key"), "a private key")
	put(filepath.Join(data, "tasks", "installed", "a.json"), `{"python":"/usr/bin/python3","version":"3.12"}`)
	put(filepath.Join(data, manifestName), `{"version":"0.9.0","files":{"`+program+`":"`+hash([]byte("the old program"))+`","`+unit+`":"`+
		hash([]byte("the old unit"))+`"},"linger":true,"answers":{"service":true},"dirs":["`+data+`"]}`)
	put(r.at(".claude", "settings.json"), `{"model":"mine","hooks":{"Stop":[{"hooks":[{"type":"command","command":"their-own"}]},`+
		`{"hooks":[{"type":"command","command":"'`+program+`' hook claude `+legacy.HookTag+`"}]}]}}`)
	put(r.at(".ssh", "authorized_keys"), "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f mine\n"+
		`restrict,command="'`+program+`' bridge --peer `+peerID+`" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f `+
		legacy.PeerMark+" "+peerID+" laptop\n")
	r.check(os.Chmod(r.at(".ssh"), 0o700))
	r.check(os.Chmod(r.at(".ssh", "authorized_keys"), 0o600))
	// The ledger of the old daemon, with a session that runs.
	ledger, err := store.Open(filepath.Join(data, ledgerName))
	r.check(err)
	r.check(ledger.RecordBoot(context.Background(), "the boot", nil))
	r.check(ledger.Close())
	raw, err := os.ReadFile(filepath.Join(data, ledgerName))
	r.check(err)
	r.old[filepath.Join(data, ledgerName)] = string(raw)
	r.daemonOfOld()
	r.host.OpenEarlier = func(string) (API, error) { return oldDaemon{r}, nil }
	return r
}

// daemonOfOld records this test's process as the old daemon, until its service is stopped.
func (r *oldRig) daemonOfOld() {
	saved := r.host.Run
	dir := r.at(".local", "share", legacy.Name)
	info, err := appdir.OwnInfo(r.paths().addr)
	r.check(err)
	r.check(appdir.WriteInfo(dir, info))
	r.host.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if strings.Join(append([]string{name}, args...), " ") == "systemctl --user disable --now "+legacy.Unit {
			r.check(os.Remove(r.at(".local", "share", legacy.Name, "daemon.json")))
		}
		return saved(ctx, name, args...)
	}
}

type oldDaemon struct{ r *oldRig }

func (d oldDaemon) Do(_ context.Context, method, path string, _ any) (out json.RawMessage, err error) {
	d.r.calls = append(d.r.calls, "old "+method+" "+path)
	if method != http.MethodGet {
		return nil, errors.New("only asked")
	}
	return []byte(`{"sessions":[{"ID":"a","Label":"fix totals","Activity":"` + d.r.activity + `"},{"ID":"b","Activity":"finished"}]}`), nil
}

func (r *oldRig) unchanged() {
	r.t.Helper()
	for path, want := range r.old {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want && !strings.HasPrefix(path, r.at(".claude")) {
			r.t.Errorf("%s changed: %v", path, err)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(raw)
}

func TestAnInstallOfTheEarlierNameIsMoved(t *testing.T) {
	r := newOldRig(t)
	r.check(r.install())
	t.Log("\n" + r.out.String())

	data, config := r.at(".local", "share", appName), r.at(".config", appName)
	if got := read(t, filepath.Join(config, "config.yaml")); got != "prompt: "+config+"/prompt.md\nalso: ~/.local/share/"+appName+"/x\ncwd: /src/"+legacy.Name+"\n" {
		t.Errorf("config: %q", got)
	}
	for name, want := range map[string]string{"webpush.json": `{"key":"kept"}`, "server-id": peerID, "servers/one/key": "a private key",
		"browser-host": strings.Repeat("ab", 16) + ".sessionbay.localhost"} {
		if got := read(t, filepath.Join(data, name)); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	for _, gone := range []string{r.at(".local", "bin", legacy.Name), r.at(".config", "systemd", "user", legacy.Unit),
		filepath.Join(data, moveMark), filepath.Join(data, "token")} {
		if _, err := os.Lstat(gone); err == nil {
			t.Errorf("%s is still there", gone)
		}
	}
	hooks := read(t, r.at(".claude", "settings.json"))
	if strings.Contains(hooks, legacy.Name) || !strings.Contains(hooks, "their-own") || !strings.Contains(hooks, "# sessionbay-hook") {
		t.Errorf("hooks: %s", hooks)
	}
	keys := read(t, r.at(".ssh", "authorized_keys"))
	if strings.Contains(keys, legacy.Name) || !strings.Contains(keys, " mine\n") ||
		!strings.Contains(keys, `command="'`+r.at(".local", "bin", appName)+"' bridge --peer "+peerID) || !strings.Contains(keys, " sessionbay-peer "+peerID) {
		t.Errorf("keys: %s", keys)
	}
	stop := slices.Index(r.calls, "systemctl --user disable --now "+legacy.Unit)
	kill := slices.IndexFunc(r.calls, func(c string) bool { return strings.HasSuffix(c, "kill-server") })
	if stop < 0 || kill >= 0 && kill < stop {
		t.Errorf("calls: %q", r.calls)
	}
	ledger, err := store.Open(filepath.Join(data, ledgerName))
	r.check(err)
	last, err := ledger.LastBoot(context.Background())
	r.check(ledger.Close())
	if _, moved := store.MovedAt(last); err != nil || !moved {
		t.Errorf("boot: %q %v", last, err)
	}
	r.unchanged()

	// Running it again is an upgrade, and moves nothing.
	r.out.Reset()
	r.options.Move = false
	r.check(r.install())
	if strings.Contains(r.out.String(), legacy.Title) {
		t.Errorf("the second run: %s", r.out)
	}
}

func TestAMoveThatFailsGoesBack(t *testing.T) {
	for _, at := range []string{"stopped", "program", "unit", "enable", "ledger", "health"} {
		t.Run(at, func(t *testing.T) {
			r := newOldRig(t)
			hooks, keys := read(t, r.at(".claude", "settings.json")), read(t, r.at(".ssh", "authorized_keys"))
			r.options.After = func(step string) error {
				if step == at {
					return errors.New("cut off")
				}
				return nil
			}
			if err := r.install(); err == nil || !strings.Contains(err.Error(), "nothing was moved") {
				t.Fatalf("%v\n%s", err, r.out)
			}
			for _, path := range []string{r.at(".local", "bin", appName), r.at(".config", "systemd", "user", "sessionbay.service"),
				r.at(".local", "share", appName), r.at(".config", appName)} {
				if _, err := os.Lstat(path); err == nil {
					t.Errorf("%s stays", path)
				}
			}
			if read(t, r.at(".local", "bin", legacy.Name)) != "the old program" || read(t, r.at(".claude", "settings.json")) != hooks ||
				read(t, r.at(".ssh", "authorized_keys")) != keys {
				t.Error("the old install was changed")
			}
			if !slices.Contains(r.calls, "systemctl --user restart "+legacy.Unit) {
				t.Errorf("the old service was not started: %q", r.calls)
			}
			killed := slices.ContainsFunc(r.calls, func(c string) bool { return strings.HasSuffix(c, "kill-server") })
			if killed && at != "health" {
				t.Error("the sessions were closed before the point of no return")
			}
			r.unchanged()
		})
	}
}

func TestAMoveTakesTheEditorAndTheTunnelAlong(t *testing.T) {
	r := newOldRig(t)
	editorFake := r.withEditor()
	data, units := r.at(".local", "share", legacy.Name), r.at(".config", "systemd", "user")
	extensions := filepath.Join("editor", "data", "extensions", "extensions.json")
	r.write(filepath.Join(data, "editor", "installed.json"), `{}`)
	r.write(filepath.Join(data, extensions), `[{"path":"`+data+`/editor/data/extensions/one"}]`)
	r.write(filepath.Join(units, legacy.EditorUnit), "the old editor unit")
	r.write(filepath.Join(units, legacy.TunnelUnit), "# Written by "+legacy.Name+" remote, which replaces it.\n"+
		`ExecStart="/usr/bin/cloudflared" tunnel --config "`+data+`/tunnel/config.yml" run`+"\n")
	r.write(filepath.Join(data, "tunnel", "config.yml"), "credentials-file: '"+data+"/tunnel/credentials.json'\n")
	r.check(r.install())

	moved := r.at(".local", "share", appName)
	if !slices.Contains(r.calls, "editor install true") || !editorFake.installed {
		t.Errorf("editor: %q", r.calls)
	}
	if got := read(t, filepath.Join(moved, extensions)); !strings.Contains(got, moved+"/editor/") {
		t.Error(got)
	}
	if got := read(t, filepath.Join(moved, "tunnel", "config.yml")); !strings.Contains(got, "'"+moved+"/tunnel/credentials.json'") {
		t.Error(got)
	}
	tunnel := &cloudflared.Service{OS: "linux", Home: r.home, Folder: filepath.Join(moved, "tunnel"), Run: r.run}
	if err := tunnel.Taken(); err != nil {
		t.Errorf("the new daemon does not take the service as its own: %v", err)
	}
	for _, unit := range []string{legacy.EditorUnit, legacy.TunnelUnit} {
		if _, err := os.Lstat(filepath.Join(units, unit)); err == nil {
			t.Errorf("%s stays", unit)
		}
	}
	if !slices.Contains(r.calls, "systemctl --user restart sessionbay-tunnel.service") {
		t.Errorf("calls: %q", r.calls)
	}
	if !(cloudflared.Tunnel{Name: legacy.Prefix + "0123abcd", Host: "bay.example.com"}).IsValid() {
		t.Error("a tunnel that was made under the earlier name is refused")
	}
}

func TestAMoveOnAMac(t *testing.T) {
	r := newOldRig(t)
	r.host.OS = "darwin"
	r.host.FindAgent = func(string, string) error { return nil }
	agents := r.at("Library", "LaunchAgents")
	r.write(filepath.Join(agents, legacy.Label+".plist"), "the old unit")
	r.write(r.at(".local", "share", legacy.Name, manifestName), `{"files":{"`+filepath.Join(agents, legacy.Label+".plist")+`":"`+hash([]byte("the old unit"))+`"},"answers":{"service":true}}`)
	delete(r.old, r.at(".local", "share", legacy.Name, manifestName))
	r.host.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if strings.Join(args, " ") == "bootout gui/1000/"+legacy.Label {
			_ = os.Remove(r.at(".local", "share", legacy.Name, "daemon.json"))
		}
		return r.run(ctx, name, args...)
	}
	r.check(r.install())
	if _, err := os.Stat(filepath.Join(agents, "local.sessionbay.plist")); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(filepath.Join(agents, legacy.Label+".plist")); err == nil {
		t.Error("the old property list stays")
	}
}

func TestAMoveThatWasCutOffIsDoneAgain(t *testing.T) {
	r := newOldRig(t)
	r.write(filepath.Join(r.at(".local", "share", appName), moveMark), "{}")
	r.write(filepath.Join(r.at(".local", "share", appName), manifestName), `{"files":{}}`)
	r.check(r.install())
	if _, err := os.Stat(filepath.Join(r.at(".local", "share", appName), "webpush.json")); err != nil {
		t.Error(err)
	}
}

func TestWhatRefusesAMove(t *testing.T) {
	for name, test := range map[string]struct {
		prepare func(*oldRig)
		says    []string
	}{
		"a session of its own": {func(r *oldRig) { r.host.Env[legacy.SessionEnv] = "x" }, []string{"inside a " + legacy.Title + " session"}},
		"its editor":           {func(r *oldRig) { r.host.InEditor = true }, []string{"VS Code"}},
		"an agent at work":     {func(r *oldRig) { r.activity = "working" }, []string{"1 agent is in the middle of a turn", "fix totals", "--force"}},
		"no answer to give":    {func(r *oldRig) { r.options.Move = false }, []string{"give --move"}},
		"a no": {func(r *oldRig) {
			r.options.Move, r.host.Terminal, r.host.In = false, true, strings.NewReader("n\n")
		}, []string{"cancelled"}},
		"variables": {func(r *oldRig) {
			r.host.LegacyEnv = []string{legacy.EnvPrefix + "ADDR"}
			r.write(r.at(".config", "systemd", "user", legacy.Unit+".d", "mine.conf"),
				"[Service]\nEnvironment="+legacy.EnvPrefix+"CONFIG=/secret/value\n")
		}, []string{legacy.EnvPrefix + "ADDR", legacy.EnvPrefix + "CONFIG"}},
		"files in the way": {func(r *oldRig) { r.write(r.at(".config", appName, "mine"), "x") }, []string{"move it away"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOldRig(t)
			test.prepare(r)
			err := r.install()
			if err == nil {
				t.Fatal("moved")
			}
			for _, want := range test.says {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%v", err)
				}
			}
			if strings.Contains(err.Error(), "/secret/value") {
				t.Error("it says a value")
			}
			if slices.ContainsFunc(r.calls, func(c string) bool { return strings.Contains(c, "disable") }) {
				t.Errorf("something was stopped: %q", r.calls)
			}
			r.unchanged()
		})
	}
	r := newOldRig(t)
	r.activity, r.options.Force = "working", true
	r.check(r.install())
}

func TestADryRunOfAMoveChangesNothing(t *testing.T) {
	r := newOldRig(t)
	r.options.DryRun, r.options.Move = true, false
	r.check(r.install())
	if !strings.Contains(r.out.String(), "Open sessions: 2") {
		t.Error(r.out)
	}
	if _, err := os.Lstat(r.at(".local", "share", appName)); err == nil {
		t.Error("something was made")
	}
	r.unchanged()
}
