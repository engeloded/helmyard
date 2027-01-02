package packaging_test

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// oldProgram stands in for Helmyard: it lists its sessions while its service runs, and removes itself.
const oldProgram = `#!/bin/sh
case $1 in
list)
	[ -f "$STATE/old-helmyard" ] || exit 1
	printf 'ID  STATE  AGENT  GROUP  NAME\n'
	/bin/cat "$STATE/sessions" ;;
show) /bin/cat "$STATE/show.$2" ;;
uninstall)
	echo "$*" >>"$STATE/old-calls"
	/bin/rm -f "$HOME/.config/systemd/user/helmyard.service"
	sed '/# helmyard-hook/d' "$HOME/.claude/settings.json" >"$STATE/hooks"
	/bin/cat "$STATE/hooks" >"$HOME/.claude/settings.json"
	/bin/rm -f "$0" ;;
*) echo "helmyard 0.5.5" ;;
esac
`

// oldSystemctl keeps the old units as files in the state, and leaves the rest to the usual stand-in.
const oldSystemctl = `#!/bin/sh
case "$*" in
*helmyard*)
	echo "$*" >>"$STATE/calls"
	unit=${3%.service}
	case $2 in
	stop | disable) /bin/rm -f "$STATE/old-$unit" ;;
	start) : >"$STATE/old-$unit" ;;
	is-active) [ -f "$STATE/old-$unit" ] ;;
	esac
	exit ;;
is-system-running) # of the host, which the daemon asks before it calls a session ended
	echo running
	exit ;;
"--user start sessionbay.service") # the usual stand-in knows only restart
	exec "${0%/*}/../state/systemctl" --user restart sessionbay.service ;;
"--user restart"*) [ ! -f "$STATE/fail-restart" ] || exit 1 ;;
esac
# Also for the daemon, which gives it few variables.
exec "${0%/*}/../state/systemctl" "$@"
`

// oldInstall is a Helmyard as a user has it, with two open sessions.
type oldInstall struct {
	*sandbox
	state, data, config, script string
	activity, addr              string
	ids                         []string
}

func (o *oldInstall) path(parts ...string) string {
	return filepath.Join(append([]string{o.home}, parts...)...)
}

func (o *oldInstall) migrate(args ...string) (string, error) {
	cmd := exec.Command("sh", append([]string{"-s", "--"}, args...)...)
	cmd.Stdin = strings.NewReader(o.script)
	cmd.Env, cmd.Dir = o.env, o.home
	// Without a terminal, also when the tests have one.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// files are the contents of a folder, to see that nothing changed.
func files(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	check(t, filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		// The installer's backups of hook files stay.
		if err != nil || !entry.Type().IsRegular() || strings.Contains(entry.Name(), ".bak.") {
			return err
		}
		raw, err := os.ReadFile(path)
		all.WriteString(path + "\x00" + string(raw) + "\x00")
		return err
	}))
	return all.String()
}

func newOldInstall(t *testing.T, web *releases, address string) *oldInstall {
	t.Helper()
	s := newSandbox(t)
	o := &oldInstall{sandbox: s, state: filepath.Join(s.root, "state"), activity: "idle",
		data: filepath.Join(s.home, ".local", "share", "helmyard"), config: filepath.Join(s.home, ".config", "helmyard")}
	for _, name := range []string{"curl", "mktemp", "grep", "head", "cut", "tar", "gzip", "sha256sum", "rm", "ssh-keygen", "sed",
		"sort", "tail", "awk", "cat", "cp", "mv", "mkdir", "chmod", "find", "readlink", "ln", "ls", "du", "df", "tr", "wc",
		"cmp", "sleep", "ps"} {
		at, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("no %s: %v", name, err)
		}
		_ = os.Remove(filepath.Join(s.stub, name))
		check(t, os.Symlink(at, filepath.Join(s.stub, name)))
	}
	check(t, os.Rename(filepath.Join(s.stub, "systemctl"), filepath.Join(o.state, "systemctl")))
	write(t, filepath.Join(s.stub, "systemctl"), oldSystemctl, 0o700)
	raw, err := os.ReadFile(filepath.Join(web.dir, "1.0.0", "migrate-from-helmyard.sh"))
	check(t, err)
	o.script, s.data = string(raw), o.path(".local", "share", "sessionbay")
	addr := value(s.env, "SESSIONBAY_ADDR=")
	o.addr = addr
	s.env = without(without(s.env, "SESSIONBAY_DATA_DIR="), "SESSIONBAY_ADDR=")
	s.env = append(s.env, "SESSIONBAY_RELEASES_URL="+address, "SESSIONBAY_CGROUP_FILE=/dev/null")

	o.seed(web, addr)
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("X-Helmyard-Token") != "old-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"sessions":[{"id":"a","activity":"`+o.activity+`","latest":"\"activity\":\"working\""}]}`)
	}))
	t.Cleanup(daemon.Close)
	write(t, filepath.Join(o.data, "daemon.json"), `{"address":"`+strings.TrimPrefix(daemon.URL, "http://")+`","pid":1}`, 0o600)
	write(t, filepath.Join(o.data, "token"), "old-token\n", 0o600)
	write(t, filepath.Join(o.data, "install.json"), `{"files":{}}`, 0o600)
	write(t, filepath.Join(o.data, "browser-host"), "0123456789abcdef0123456789abcdef.helmyard.localhost", 0o600)
	// The plugin of the old program, which the new one does not take along.
	write(t, filepath.Join(o.data, "claude-mod", "0123456789abcdef", "hooks", "report.ts"), "HELMYARD_SETTINGS_URL\n", 0o600)
	write(t, filepath.Join(o.data, "chat-results", "said.json"), `"`+o.data+`/x"`, 0o600)
	write(t, filepath.Join(o.config, "config.yaml"), "listen: "+addr+"\n# kept in "+o.data+"/notes and ~/.config/helmyard, not "+o.data+"-mine\n"+
		"theme: { palette: iris, clock: false }\nterminal:\n  view: tmux\n  history_limit: 12345\n  agent_screen: agent\n", 0o600)
	check(t, os.Symlink(filepath.Join(o.data, "browser-host"), filepath.Join(o.data, "link")))
	write(t, o.path(".local", "bin", "helmyard"), oldProgram, 0o700)
	write(t, o.path(".config", "systemd", "user", "helmyard.service"), "[Service]\nKillMode=process\n", 0o600)
	// VS Code's own unit drops these variables, which sets none.
	write(t, o.path(".config", "systemd", "user", "helmyard-editor.service"), "[Service]\nExecStart=/bin/bash -lc 'unset $${!HELMYARD_@}'\n", 0o600)
	write(t, o.path(".claude", "settings.json"), `{"hooks":{"Stop":[
{"hooks":[{"type":"command","command":"'`+o.path(".local", "bin", "helmyard")+`' hook claude # helmyard-hook"}]},
{"hooks":[{"type":"command","command":"my-own-hook"}]}]}}`+"\n", 0o600)
	write(t, o.path(".ssh", "authorized_keys"), "ssh-ed25519 AAAA me@laptop\n"+
		`restrict,command="`+o.path(".local", "bin", "helmyard")+` bridge" ssh-ed25519 BBBB helmyard-peer 1234 other`+"\n", 0o600)
	write(t, filepath.Join(o.state, "old-helmyard"), "", 0o600)
	return o
}

func value(env []string, name string) string {
	for _, one := range env {
		if v, ok := strings.CutPrefix(one, name); ok {
			return v
		}
	}
	return ""
}

func without(env []string, name string) (out []string) {
	for _, one := range env {
		if !strings.HasPrefix(one, name) {
			out = append(out, one)
		}
	}
	return out
}

// seed has a daemon of the release fill the old data folder with two sessions, whose terminals run in the
// old tmux server, and stops that daemon.
func (o *oldInstall) seed(web *releases, addr string) {
	t := o.t
	t.Helper()
	program := filepath.Join(unpack(t, archiveOf(t, web.dir, "1.0.0")), "sessionbay")
	env := o.env
	defer func() { o.env = env }()
	socket := filepath.Join(o.root, "run", "helmyard")
	write(t, filepath.Join(o.root, "seed.yaml"), "", 0o600)
	o.env = append(append([]string{}, env...), "SESSIONBAY_DATA_DIR="+o.data, "SESSIONBAY_TMUX_DIR="+socket,
		"SESSIONBAY_CONFIG="+filepath.Join(o.root, "seed.yaml"), "SESSIONBAY_ADDR="+addr)
	t.Cleanup(func() { _ = exec.Command("tmux", "-S", filepath.Join(socket, "tmux.sock"), "kill-server").Run() })
	daemon := exec.Command(program, "serve")
	daemon.Env, daemon.Dir = append(append([]string{}, o.env...), "SESSIONBAY_SESSION_PATH="+o.stub), o.home
	var said strings.Builder
	daemon.Stdout, daemon.Stderr = &said, &said
	check(t, daemon.Start())
	defer func() {
		if t.Failed() {
			t.Log(said.String())
		}
	}()
	defer func() {
		_ = daemon.Process.Signal(syscall.SIGTERM)
		_ = daemon.Wait()
	}()
	for range 100 {
		if _, err := os.Stat(filepath.Join(o.data, "daemon.json")); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var list strings.Builder
	// The second one stops by itself once its work is done, which it has not yet.
	for _, extra := range [][]string{{"--group", "kept-group"}, {"--temporary"}} {
		id, _, _ := strings.Cut(o.run(program, append([]string{"launch", "--cwd", o.home}, extra...)...), "\n")
		o.ids = append(o.ids, id)
		list.WriteString(id + "  running  claude  g  n\n")
		write(t, filepath.Join(o.state, "show."+id), o.run(program, "show", id), 0o600)
	}
	// A message that waits, as one does for an agent that is busy.
	write(t, filepath.Join(o.root, "message"), "do this next", 0o600)
	o.run(program, "send", o.ids[0], filepath.Join(o.root, "message"))
	write(t, filepath.Join(o.state, "show.ended-one"), "name:  ended\nagent:  claude\n", 0o600)
	list.WriteString("ended-one  exited  claude  g  n\n")
	write(t, filepath.Join(o.state, "sessions"), list.String(), 0o600)
	// A key that the user gave to a command, which the server keeps.
	o.shortcuts(addr, http.MethodPatch, `{"keyboard":"other","changes":{"palette":["Mod+KeyJ"]}}`)
}

// shortcuts asks the daemon at addr for the user's own keys, or changes them, with the token of the data
// folder that it serves.
func (o *oldInstall) shortcuts(addr, method, body string) string {
	t := o.t
	t.Helper()
	data := o.data
	if _, err := os.Stat(filepath.Join(o.sandbox.data, "token")); err == nil {
		data = o.sandbox.data
	}
	token, err := os.ReadFile(filepath.Join(data, "token"))
	check(t, err)
	request, err := http.NewRequest(method, "http://"+addr+"/api/shortcuts", strings.NewReader(body))
	check(t, err)
	request.Header.Set("X-SessionBay-Token", strings.TrimSpace(string(token)))
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	check(t, err)
	defer response.Body.Close()
	said, err := io.ReadAll(response.Body)
	check(t, err)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("shortcuts: %s: %s", response.Status, said)
	}
	return string(said)
}

func TestMigration(t *testing.T) {
	needSystemdStubs(t)
	before := untouched(t)
	defer func() {
		if after := untouched(t); after != before {
			t.Errorf("the account's own files changed:\n%s\nwere\n%s", after, before)
		}
	}()
	source := sourceCopy(t)
	pages(t, source)
	key := newKey(t)
	write(t, filepath.Join(source, keyFile), key.public, 0o600)
	command(t, source, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qam", "keys")
	web := &releases{dir: t.TempDir(), agents: make(chan string, 100)}
	web.publish(t, source, "1.0.0")
	key.sign(t, filepath.Join(web.dir, "1.0.0"))
	web.latest.Store("1.0.0")
	server := httptest.NewServer(web)
	t.Cleanup(server.Close)

	// unchanged checks that a run was refused, or went back, and left the old install as it was.
	unchanged := func(t *testing.T, o *oldInstall, was, says string, args ...string) {
		t.Helper()
		out, err := o.migrate(args...)
		if err == nil || !strings.Contains(out, says) {
			t.Fatalf("%v, not %q:\n%s", err, says, out)
		}
		if now := files(t, o.home); now != was {
			t.Errorf("the home changed:\n%q\nwas\n%q\n%s", now, was, out)
		}
		if _, err := os.Stat(filepath.Join(o.state, "old-helmyard")); err != nil {
			t.Errorf("the old service does not run:\n%s", out)
		}
		for _, path := range []string{o.sandbox.data, o.path(".config", "sessionbay"), o.path(".local", "bin", "sessionbay")} {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Errorf("%s is left", path)
			}
		}
	}

	t.Run("refusals and going back", func(t *testing.T) {
		o := newOldInstall(t, web, server.URL)
		was, env := files(t, o.home), o.env
		unchanged(t, o, was, "give --yes")
		for extra, says := range map[string]string{
			"HELMYARD_SESSION_ID=1":         "inside Helmyard",
			"HELMYARD_ADDR=a-private-value": "cannot be taken along: HELMYARD_ADDR",
		} {
			o.env = append(append([]string{}, env...), extra)
			unchanged(t, o, was, says, "--yes")
			if out, _ := o.migrate("--yes"); strings.Contains(out, "a-private-value") {
				t.Error("a value was printed")
			}
		}
		o.env = env
		o.activity = "working"
		unchanged(t, o, was, "1 agents are in the middle of a turn", "--yes")
		o.activity = "idle"
		for file, content := range map[string]string{
			"remote.json":        `{"way": "tailscale", "tailscale": {"made": true}}`,
			"tunnel/tunnel.json": `{}`,
		} {
			write(t, filepath.Join(o.data, file), content, 0o600)
			unchanged(t, o, files(t, o.home), "remote off", "--yes")
			check(t, os.Remove(filepath.Join(o.data, file)))
		}
		// The new service does not start, after the old one was stopped.
		write(t, filepath.Join(o.state, "fail-restart"), "", 0o600)
		unchanged(t, o, files(t, o.home), "Helmyard runs again", "--yes")
		if out, _ := o.migrate("--yes"); !strings.Contains(out, "2 of 2 sessions are back.") {
			t.Errorf("going back does not count the sessions:\n%s", out)
		}
		calls, err := os.ReadFile(filepath.Join(o.state, "calls"))
		check(t, err)
		if !strings.Contains(string(calls), "--user stop helmyard.service") {
			t.Errorf("the old service was not stopped:\n%s", calls)
		}
		command(t, ".", "tmux", "-S", filepath.Join(o.root, "run", "helmyard", "tmux.sock"), "has-session")
	})

	t.Run("moved", func(t *testing.T) {
		o := newOldInstall(t, web, server.URL)
		// A proxy or tunnel of the user's own is no reason to stop.
		write(t, filepath.Join(o.data, "remote.json"), `{"version":1,"way":"other","origin":"https://h.example.com"}`, 0o600)
		// A board that is being published when the service stops.
		sent, sending := filepath.Join(o.data, "tasks", "boards", "sent"), filepath.Join(o.data, "tasks", "engine", "1", "taskctl.py")
		write(t, sent, "no", 0o600)
		write(t, sending, "import os, sys, time\nwhile not os.path.exists(sys.argv[-1]): time.sleep(0.1)\ntime.sleep(3)\nopen(sys.argv[-2], 'w').write('yes')\n", 0o600)
		publisher := exec.Command("python3", "-I", sending, "publish", "--background", sent, o.path(".local", "share", "sessionbay"))
		check(t, publisher.Start())
		t.Cleanup(func() { _ = publisher.Process.Kill() })
		go func() { _ = publisher.Wait() }()
		// A ticket that an agent of an open session changes after the last copy, and before that session is closed.
		late := filepath.Join(o.data, "tasks", "boards", "late")
		write(t, late, "no", 0o600)
		over := make(chan struct{})
		defer close(over)
		go func() {
			for {
				select {
				case <-over:
					return
				case <-time.After(time.Millisecond):
				}
				calls, _ := os.ReadFile(filepath.Join(o.state, "calls"))
				if _, copied, ok := strings.Cut(string(calls), "--user stop sessionbay.service"); ok && strings.Contains(copied, "start sessionbay.service") {
					// With a project that is made meanwhile. The test writes no more once the board is there.
					_ = os.MkdirAll(filepath.Join(o.config, "tasks"), 0o700)
					_ = os.WriteFile(filepath.Join(o.config, "tasks", "late.yaml"), []byte("folder: "+o.data+"/notes\n"), 0o600)
					_ = os.Symlink(filepath.Join(o.data, "notes", "linked.yaml"), filepath.Join(o.config, "tasks", "linked.yaml"))
					_ = os.WriteFile(late, []byte("yes"), 0o600)
					return
				}
			}
		}()
		data, config := strings.Replace(files(t, o.data), sent+"\x00no\x00", sent+"\x00yes\x00", 1), files(t, o.config)
		out, err := o.migrate("--yes")
		if err != nil {
			calls, _ := os.ReadFile(filepath.Join(o.state, "calls"))
			said, _ := os.ReadFile(filepath.Join(o.state, "log"))
			t.Logf("CALLS\n%s\nLOG\n%s", calls, said)
		}
		if err != nil || !strings.Contains(out, "2 of 2 sessions are back.") || !strings.Contains(out, "1 more had an agent that had ended") || !strings.Contains(out, "/login#code=") {
			said, _ := os.ReadFile(filepath.Join(o.state, "log"))
			t.Logf("LOG\n%s", said)
			t.Fatalf("%v\n%s", err, out)
		}
		t.Log(out)
		program := o.path(".local", "bin", "sessionbay")
		if got := o.run(program, "message", "list"); !strings.Contains(got, "waiting") && !strings.Contains(got, "do this next") {
			t.Errorf("the queued message: %s", got)
		}
		list := o.run(program, "list")
		for _, id := range o.ids {
			if !strings.Contains(list, id+"  running") && !strings.Contains(strings.Join(strings.Fields(list), " "), id+" running") {
				t.Errorf("%s was not reopened:\n%s", id, list)
			}
		}
		read := func(parts ...string) string {
			raw, err := os.ReadFile(o.path(parts...))
			check(t, err)
			return string(raw)
		}
		if got := read(".local", "share", "sessionbay", "tasks", "boards", "sent"); got != "yes" || !strings.Contains(out, "Waiting until a ticket board is published") {
			t.Errorf("the board was copied while it was published: %q", got)
		}
		if got := read(".local", "share", "sessionbay", "tasks", "boards", "late"); got != "yes" {
			t.Errorf("a ticket that was changed during the move was left behind: %q", got)
		}
		if got, want := read(".config", "sessionbay", "tasks", "late.yaml"), "folder: "+o.path(".local", "share", "sessionbay")+"/notes\n"; got != want {
			t.Errorf("a project that was made during the move: %q", got)
		}
		if got, err := os.Readlink(o.path(".config", "sessionbay", "tasks", "linked.yaml")); err != nil || got != o.path(".local", "share", "sessionbay", "notes", "linked.yaml") {
			t.Errorf("a linked project that was made during the move: %q %v", got, err)
		}
		// What the server keeps of a session and of the user's choices.
		for i, want := range []string{"group: name:kept-group", "temporary: yes"} {
			shown := o.run(program, "show", o.ids[i])
			if !strings.Contains(strings.Join(strings.Fields(shown), " "), want) {
				t.Errorf("no %q in the session:\n%s", want, shown)
			}
		}
		if got := o.shortcuts(o.addr, http.MethodGet, ""); !strings.Contains(got, `"palette":["Mod+KeyJ"]`) {
			t.Errorf("the user's keys: %s", got)
		}
		if _, err := os.Stat(o.path(".local", "share", "sessionbay", "claude-mod", "0123456789abcdef")); !os.IsNotExist(err) {
			t.Errorf("the old plugin was taken along: %v", err)
		}
		settings := read(".config", "sessionbay", "config.yaml")
		for _, want := range []string{o.data[:len(o.data)-len("helmyard")] + "sessionbay/notes", "~/.config/sessionbay,", o.data + "-mine",
			"palette: iris, clock: false", "view: tmux", "history_limit: 12345", "agent_screen: agent"} {
			if !strings.Contains(settings, want) {
				t.Errorf("no %q in %s", want, settings)
			}
		}
		if got := read(".local", "share", "sessionbay", "browser-host"); got != "0123456789abcdef0123456789abcdef.sessionbay.localhost" {
			t.Errorf("browser-host: %q", got)
		}
		if got := read(".local", "share", "sessionbay", "chat-results", "said.json"); !strings.Contains(got, "/helmyard/x") {
			t.Errorf("what was said changed: %q", got)
		}
		if got, err := os.Readlink(o.path(".local", "share", "sessionbay", "link")); err != nil || !strings.HasSuffix(got, "/sessionbay/browser-host") {
			t.Errorf("link: %q %v", got, err)
		}
		want := "ssh-ed25519 AAAA me@laptop\n" + `restrict,command="` + program + ` bridge" ssh-ed25519 BBBB sessionbay-peer 1234 other` + "\n"
		if got := read(".ssh", "authorized_keys"); got != want {
			t.Errorf("keys: %q", got)
		}
		if got := read(".claude", "settings.json"); strings.Contains(got, "helmyard") || !strings.Contains(got, "my-own-hook") || !strings.Contains(got, "sessionbay-hook") {
			t.Errorf("hooks: %s", got)
		}
		check(t, os.RemoveAll(filepath.Join(o.config, "tasks")))
		if now := files(t, o.config); now != config {
			t.Errorf("the old configuration changed")
		}
		// The old terminals say that they ended as they are closed, so there can be more.
		now := files(t, o.data)
		for _, was := range []string{"daemon.json", "browser-host", "ledger.db", "chat-results/said.json", "remote.json"} {
			file := filepath.Join(o.data, was) + "\x00"
			if _, before, ok := strings.Cut(data, file); !ok || !strings.Contains(now, file+strings.SplitN(before, "\x00", 2)[0]+"\x00") {
				t.Errorf("the backup of %s changed", was)
			}
		}
		if out := exec.Command("tmux", "-S", filepath.Join(o.root, "run", "helmyard", "tmux.sock"), "has-session").Run(); out == nil {
			t.Error("the old terminals still run")
		}
		if out, err := o.migrate("--yes"); err != nil || !strings.Contains(out, "nothing to migrate") {
			t.Errorf("a second run: %v\n%s", err, out)
		}
		o.run(program, "uninstall", "--stop-sessions")
	})
}
