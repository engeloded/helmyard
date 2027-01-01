package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/servers"
)

// fakeSSH stands in for ssh and the server behind it. The home of a machine is in the file hosts of
// this one's home. With a key it runs what the line of authorized_keys says, and without a line for
// that key it does what the real one does when the user has other keys too: it runs what was asked.
// Everything else is real: both programs, both daemons and the file.
func fakeSSH(args []string) int {
	fail := func(why string) int { fmt.Fprintln(os.Stderr, why); return 255 }
	if len(args) == 3 && args[0] == "-t" { // as the user is told to type
		args = []string{"-t", "--", args[1], args[2]}
	}
	i := slices.Index(args, "--")
	if i < 0 || len(args) != i+3 {
		return fail("Bad arguments")
	}
	address, command, key := args[i+1], args[i+2], ""
	if k := slices.Index(args[:i], "-i"); k >= 0 {
		key = args[k+1]
	}
	raw, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "hosts", strings.TrimPrefix(address, "ssh://")))
	if err != nil {
		return fail("ssh: Could not resolve hostname " + address + ": Name or service not known")
	}
	there := strings.TrimSpace(string(raw))
	if _, err := os.Stat(filepath.Join(there, "refuses-keys")); key != "" && err == nil {
		return fail("me@" + address + ": Permission denied (publickey).")
	}
	if key != "" {
		if background := strings.Join(args, " "); !strings.Contains(background, "BatchMode=yes") || !strings.Contains(background, "StrictHostKeyChecking=yes") {
			return fail("not safe in the background")
		}
		private, err := os.ReadFile(key)
		if err != nil {
			return fail(err.Error())
		}
		signer, err := ssh.ParsePrivateKey(private)
		if err != nil {
			return fail(err.Error())
		}
		lines, _ := os.ReadFile(filepath.Join(there, ".ssh", "authorized_keys"))
		for line := range strings.Lines(string(lines)) {
			known, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
			if err != nil || string(known.Marshal()) != string(signer.PublicKey().Marshal()) {
				continue
			}
			for _, option := range options {
				if forced, ok := strings.CutPrefix(option, "command="); ok {
					command = strings.ReplaceAll(strings.Trim(forced, `"`), `\"`, `"`)
				}
			}
		}
	}
	login, _ := os.ReadFile(filepath.Join(there, "login-shell")) // sshd runs commands with it, and names it in SHELL
	shell := cmp.Or(string(login), "/bin/sh")
	cmd := exec.Command(shell, "-c", "echo Welcome to this machine; "+command)
	cmd.Env = []string{asProgram + "=1", "HOME=" + there, "PATH=/usr/bin:/bin", "SESSIONBAY_DATA_DIR=" + filepath.Join(there, "data"),
		"XDG_CONFIG_HOME=" + there, "GOCOVERDIR=" + there, "SHELL=" + shell}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	var exit *exec.ExitError
	if err := cmd.Run(); errors.As(err, &exit) {
		return exit.ExitCode()
	} else if err != nil {
		return fail(err.Error())
	}
	return 0
}

// twoMachines are two homes, of which hub reaches box over the fake ssh.
func twoMachines(t *testing.T) (hub, box *home) {
	t.Helper()
	hub, box = newHome(t), newHome(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for path, to := range map[string]string{
		filepath.Join(hub.dir, "bin", "ssh"):                  self,
		filepath.Join(box.dir, ".local", "bin", "sessionbay"): self,
	} {
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.Symlink(to, path)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Mkdir(filepath.Join(hub.dir, "hosts"), 0o700), os.WriteFile(filepath.Join(hub.dir, "hosts", "box"), []byte(box.dir), 0o600)); err != nil {
		t.Fatal(err)
	}
	hub.path = filepath.Join(hub.dir, "bin")
	return hub, box
}

func (h *home) keysFile() string { return filepath.Join(h.dir, ".ssh", "authorized_keys") }

func (h *home) keys() string {
	raw, err := os.ReadFile(h.keysFile())
	if err != nil && !os.IsNotExist(err) {
		h.t.Fatal(err)
	}
	return string(raw)
}

// inTerminal runs the program in a terminal and types answer once it is asked.
func (h *home) inTerminal(answer string, args ...string) (int, string) {
	h.t.Helper()
	cmd, _ := h.program(args...)
	cmd.Stdout, cmd.Stderr = nil, nil
	screen, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 50, Cols: 200})
	if err != nil {
		h.t.Fatal(err)
	}
	defer screen.Close()
	kill := time.AfterFunc(60*time.Second, func() { _ = cmd.Process.Kill() })
	defer kill.Stop()
	var said strings.Builder
	part := make([]byte, 4096)
	for asked := false; ; {
		n, err := screen.Read(part)
		said.Write(part[:n])
		if !asked && strings.Contains(said.String(), "[y/N]") {
			asked = true
			_, _ = io.WriteString(screen, answer)
		}
		if err != nil { // it has ended
			break
		}
	}
	_ = cmd.Wait()
	return cmd.ProcessState.ExitCode(), strings.ReplaceAll(said.String(), "\r\n", "\n")
}

func (h *home) api(method, path string) (int, string) {
	h.t.Helper()
	data := filepath.Join(h.dir, "data")
	info, err := appdir.ReadInfo(data)
	if err != nil {
		h.t.Fatal(err)
	}
	token, err := appdir.ReadToken(data)
	if err != nil {
		h.t.Fatal(err)
	}
	request, _ := http.NewRequest(method, "http://"+info.Address+path, nil)
	request.Header.Set("X-SessionBay-Token", token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		h.t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

// state waits until the one server is in this state, and returns it.
func (h *home) state(want servers.State) servers.Status {
	h.t.Helper()
	var last string
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var got serverList
		_, last = h.api("GET", "/api/servers")
		if json.Unmarshal([]byte(last), &got) == nil && len(got.Items) == 1 && got.Items[0].State == want {
			return got.Items[0]
		}
	}
	h.t.Fatalf("not %s: %s", want, last)
	panic("not reached")
}

func (h *home) privateKeys() []string {
	found, _ := filepath.Glob(filepath.Join(h.dir, "data", "servers", "*", "*"))
	return found
}

func TestAddUseAndRemoveAServer(t *testing.T) {
	hub, box := twoMachines(t)
	stopHub, stopBox := hub.serve(), box.serve()
	const mine = "# my own line\n"
	if err := errors.Join(os.Mkdir(filepath.Dir(box.keysFile()), 0o700), os.WriteFile(box.keysFile(), []byte(mine), 0o600)); err != nil {
		t.Fatal(err)
	}

	// A no changes nothing, and neither does silence or somebody who cannot be asked.
	for _, answer := range []string{"n\n", "\n", "yep\n", "\x04"} {
		if code, said := hub.inTerminal(answer, "servers", "add", "box"); code != 1 || !strings.Contains(said, "nothing was changed") {
			t.Fatalf("%q: %d %s", answer, code, said)
		}
	}
	if code, said := hub.exit("servers", "add", "box"); code != 1 || !strings.Contains(said, "in a terminal") {
		t.Errorf("without a terminal: %d %s", code, said)
	}
	if box.keys() != mine || len(hub.privateKeys()) > 0 {
		t.Fatalf("something was changed: %s %v", box.keys(), hub.privateKeys())
	}

	code, said := hub.inTerminal("y\n", "servers", "add", "--name", "The Box", "box")
	if code != 0 || !strings.Contains(said, "The Box is connected.") {
		t.Fatalf("%d %s", code, said)
	}
	line, ok := strings.CutPrefix(box.keys(), mine)
	line = strings.TrimSpace(line)
	if !ok || !strings.HasPrefix(line, `restrict,command="`) || strings.Contains(line, "\n") {
		t.Fatalf("%s", box.keys())
	}
	for _, text := range []string{"  File:  " + box.keysFile() + "\n", "  Adds:  " + line + "\n", "sessionbay servers remove 'The Box'", "sessionbay peers remove", "run programs as you"} {
		before, _, _ := strings.Cut(said, "[y/N]")
		if !strings.Contains(before, text) {
			t.Errorf("not said before the question: %s\n%s", text, before)
		}
	}
	files := hub.privateKeys()
	if len(files) != 1 {
		t.Fatalf("%v", files)
	}
	if info, err := os.Stat(files[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info.Mode(), err)
	}

	server := hub.state(servers.Online)
	through := "/api/servers/" + server.Key
	if status, body := hub.api("GET", through+"/api/healthz"); status != 200 || !strings.Contains(body, `"default_cwd":"`+box.dir+`"`) {
		t.Errorf("not the other machine: %d %s", status, body)
	}
	if status, _ := hub.api("GET", through+"/api/config"); status != 404 {
		t.Errorf("its configuration: %d", status)
	}
	if code, said := hub.exit("servers"); code != 0 || !strings.Contains(said, "The Box") || !strings.Contains(said, "online") {
		t.Errorf("%d %s", code, said)
	}
	if code, said := box.exit("peers"); code != 0 || !strings.Contains(said, "yes") {
		t.Errorf("%d %s", code, said)
	}
	if code, said := hub.inTerminal("y\n", "servers", "add", "--name", "Other", "box"); code != 1 || !strings.Contains(said, "is there already") {
		t.Errorf("the same server again: %d %s", code, said)
	}
	if strings.TrimSpace(strings.TrimPrefix(box.keys(), mine)) != line {
		t.Errorf("a second line stayed: %s", box.keys())
	}

	// The connection comes back by itself, after either daemon was started anew.
	stopBox()
	hub.state(servers.Offline)
	if status, body := hub.api("GET", through+"/api/sessions"); status != 503 || !strings.Contains(body, "server_offline") {
		t.Errorf("%d %s", status, body)
	}
	box.serve()
	hub.api("POST", through+"/reconnect")
	hub.state(servers.Online)
	stopHub()
	hub.serve()
	hub.state(servers.Online)

	if code, said := hub.exit("servers", "remove", "the box"); code != 0 || strings.Contains(said, "could not be told") {
		t.Errorf("%d %s", code, said)
	}
	if box.keys() != mine || len(hub.privateKeys()) > 0 {
		t.Errorf("something is left: %s %v", box.keys(), hub.privateKeys())
	}
	if status, _ := hub.api("GET", through+"/api/sessions"); status != 404 {
		t.Errorf("after the removal: %d", status)
	}
}

// Nobody did the setup there. The user is told so with a command, which is run here as it was printed.
func TestAServerWithoutHooks(t *testing.T) {
	hub, box := twoMachines(t)
	agents := filepath.Join(box.dir, "agents") // and no others of this machine
	if err := errors.Join(os.Mkdir(agents, 0o700), os.WriteFile(filepath.Join(agents, "claude"), []byte("#!/bin/sh\nexit 1\n"), 0o700)); err != nil {
		t.Fatal(err)
	}
	box.more = []string{"SESSIONBAY_SESSION_PATH=" + agents}
	hub.serve()
	box.serve()
	if code, said := hub.exit("servers"); code != 0 || !strings.Contains(said, "ssh://me@my-server:2222") {
		t.Errorf("%d %s", code, said)
	}
	code, said := hub.inTerminal("y\n", "servers", "add", "--name", "box", "box")
	const command = `ssh -t box "sh -c 'PATH=~/.local/bin:\$PATH sessionbay hooks install'"`
	_, end, _ := strings.Cut(said, "Trying the connection.\n")
	if want := `box is connected.

Sessions of Claude Code on box cannot say "needs you" yet: SessionBay's hooks are not installed there.
To install them, run this here, on this computer:
  ` + command + "\n"; code != 0 || end != want {
		t.Fatalf("%d %s\nwant\n%s", code, end, want)
	}
	hub.state(servers.Online)
	if code, said := hub.exit("servers"); code != 0 || !strings.Contains(said, command) {
		t.Errorf("%d %s", code, said)
	}
	shell, out := hub.program()
	shell.Path, shell.Args = "/bin/sh", []string{"sh", "-c", command}
	if err := shell.Start(); err != nil {
		t.Fatal(err)
	}
	if code := wait(t, shell); code != 0 || !strings.Contains(out.String(), filepath.Join(box.dir, ".claude", "settings.json")+": installed") && !strings.Contains(out.String(), "PreToolUse") {
		t.Errorf("%d %s", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(box.dir, ".claude", "settings.json")); err != nil {
		t.Error(err)
	}
	// At once, though the connection is from before.
	if code, said := hub.exit("servers"); code != 0 || strings.Contains(said, "hooks") {
		t.Errorf("%d %s", code, said)
	}
}

// A command over SSH has nothing of the profile. The hooks go where the sessions' agents look for them
// nevertheless, and Codex is found and approves them. The same holds in a login shell on the machine.
func TestTheHookCommandsKnowTheProfile(t *testing.T) {
	fake, err := filepath.Abs("../../internal/hooks/testdata/fake-codex.py")
	if err != nil {
		t.Fatal(err)
	}
	// The login shell of a Mac is zsh for most, which reads no .profile, and bash for some.
	profiles := map[string]string{"/bin/bash": ".profile"}
	if hostOS == "darwin" {
		profiles["/bin/zsh"] = ".zprofile"
	}
	for login, file := range profiles {
		for _, address := range []string{"box", "ssh://me@box:2222", "in a login shell"} {
			theHookCommandsKnowTheProfile(t, fake, login, file, address)
		}
	}
}

func theHookCommandsKnowTheProfile(t *testing.T, fake, login, file, address string) {
	t.Helper()
	hub, box := twoMachines(t)
	box.more = []string{"SHELL=" + login}
	agents, claude, codex := filepath.Join(box.dir, "agents"), filepath.Join(box.dir, "my claude"), filepath.Join(box.dir, "my codex")
	profile := "echo Good morning\nPATH=\"" + agents + ":$PATH\"\nexport CLAUDE_CONFIG_DIR='" + claude + "' CODEX_HOME='" + codex + "'\n"
	if err := errors.Join(os.Mkdir(agents, 0o700), os.Symlink(fake, filepath.Join(agents, "codex")), os.WriteFile(filepath.Join(box.dir, file), []byte(profile), 0o600),
		os.WriteFile(filepath.Join(box.dir, "login-shell"), []byte(login), 0o600),
		os.WriteFile(filepath.Join(hub.dir, "hosts", "me@box:2222"), []byte(box.dir), 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"hooks install", "hooks approve"} {
		from, command := hub, onServer(address, what)
		if address == "in a login shell" {
			from, command = box, login+" -lc '~/.local/bin/sessionbay "+what+"'"
		}
		shell, out := from.program()
		shell.Path, shell.Args = "/bin/sh", []string{"sh", "-c", command}
		if err := shell.Start(); err != nil {
			t.Fatal(err)
		}
		if code := wait(t, shell); code != 0 {
			t.Fatalf("%s, %s, %s: %d %s", login, address, what, code, out.String())
		}
	}
	for path, want := range map[string]bool{filepath.Join(claude, "settings.json"): true, filepath.Join(codex, "hooks.json"): true,
		filepath.Join(box.dir, ".claude"): false, filepath.Join(box.dir, ".codex"): false} {
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s, %s, %s: %v", login, address, path, err)
		}
	}
	if code, said := box.exit("hooks", "status"); code != 0 || !strings.Contains(said, filepath.Join(codex, "hooks.json")+": installed, approved") {
		t.Errorf("%s, %s: %d %s", login, address, code, said)
	}
	// The daemon looks in the same files, also when it was started without the profile.
	box.serve()
	if _, said := box.api("GET", "/api/hooks"); !strings.Contains(said, `"path":"`+filepath.Join(codex, "hooks.json")+`","state":"ok"`) {
		t.Errorf("%s, %s: the daemon: %s", login, address, said)
	}
}

func TestHookAdvice(t *testing.T) {
	want := `Sessions of Claude Code and Codex on The Box cannot say "needs you" yet: SessionBay's hooks are not installed there.
To install them, run this here, on this computer:
  ssh -t ssh://me@box:2222 "sh -c 'PATH=~/.local/bin:\$PATH sessionbay hooks install'"
Codex also has to approve them:
  ssh -t ssh://me@box:2222 "sh -c 'PATH=~/.local/bin:\$PATH sessionbay hooks approve'"
`
	if got := hookAdvice("The Box", "ssh://me@box:2222", []string{"claude", "codex"}); got != want {
		t.Errorf("%s", got)
	}
	for _, none := range [][]string{nil, {}} {
		if got := hookAdvice("box", "box", none); got != "" {
			t.Errorf("%#v: %s", none, got)
		}
	}
}

// Whoever takes the key away on the other machine ends the connection, and no other key of the user
// opens it again.
func TestARevokedServer(t *testing.T) {
	hub, box := twoMachines(t)
	hub.serve()
	box.serve()
	if code, said := hub.inTerminal("yes\n", "servers", "add", "box"); code != 0 {
		t.Fatalf("%d %s", code, said)
	}
	server := hub.state(servers.Online)
	fields := strings.Fields(box.keys())
	name := fields[len(fields)-1]
	if code, said := box.exit("peers", "remove", name); code != 0 || !strings.Contains(said, "can no longer use") {
		t.Fatalf("%d %s", code, said)
	}
	if got := hub.state(servers.Attention); got.Reason != servers.ReasonKeyRefused {
		t.Errorf("%+v", got)
	}
	if code, said := box.exit("peers"); code != 0 || !strings.Contains(said, "No other SessionBay") {
		t.Errorf("%d %s", code, said)
	}
	if code, said := hub.exit("servers", "remove", server.Name); code != 0 || !strings.Contains(said, "sessionbay peers remove") {
		t.Errorf("%d %s", code, said)
	}
}

// A login key can have SessionBay's mark. It goes only when its id is given.
func TestPeersWarnsOfALoginKey(t *testing.T) {
	h := newHome(t)
	pair, err := servers.NewPair()
	if err != nil {
		t.Fatal(err)
	}
	const id = "0123456789abcdef"
	login := strings.TrimSpace(pair.Public) + " sessionbay-peer " + id + " laptop\n"
	if err := errors.Join(os.Mkdir(filepath.Dir(h.keysFile()), 0o700), os.WriteFile(h.keysFile(), []byte(login), 0o600)); err != nil {
		t.Fatal(err)
	}
	if code, said := h.exit("peers"); code != 0 || !strings.Contains(said, "it may be your own login") || !strings.Contains(said, "sessionbay peers remove "+id) {
		t.Errorf("%d %s", code, said)
	}
	if code, said := h.exit("peers", "remove", "laptop"); code != exitFailed || !strings.Contains(said, "nothing was removed") || h.keys() != login {
		t.Errorf("%d %s", code, said)
	}
	if code, said := h.exit("peers", "remove", id); code != 0 || h.keys() != "" || !strings.Contains(said, "A login key was removed from "+h.keysFile()+": that of laptop ("+id+").") {
		t.Errorf("%d %s", code, said)
	}
}

// A line that somebody changed by hand is not one that was removed: the hub says so, and the way back is
// to undo the change.
func TestAServerWithAChangedLine(t *testing.T) {
	hub, box := twoMachines(t)
	hub.serve()
	box.serve()
	if code, said := hub.inTerminal("yes\n", "servers", "add", "box"); code != 0 {
		t.Fatalf("%d %s", code, said)
	}
	through := "/api/servers/" + hub.state(servers.Online).Key
	line := box.keys()
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(box.keysFile(), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(strings.Replace(line, "restrict,", "restrict,pty,", 1))
	got := hub.state(servers.Attention)
	if got.Reason != servers.ReasonLineChanged || !strings.Contains(got.Problem, "sessionbay peers") || strings.Contains(got.Problem, "no longer takes the key") {
		t.Errorf("%+v", got)
	}
	write(line)
	hub.api("POST", through+"/reconnect")
	hub.state(servers.Online)
}

// A line that was changed to allow more is shown with a warning, and can be removed, also when it is
// there twice.
func TestPeersWarnsOfALineThatAllowsMore(t *testing.T) {
	h := newHome(t)
	pair, err := servers.NewPair()
	if err != nil {
		t.Fatal(err)
	}
	line := func(id, name string) string {
		return `restrict,command="/bin/sessionbay bridge --peer ` + id + `" ` + pair.Public + " sessionbay-peer " + id + " " + name + "\n"
	}
	good, wide := line("0123456789abcdef", "laptop"), "pty,"+line("fedcba9876543210", "desk")
	if err := errors.Join(os.Mkdir(filepath.Dir(h.keysFile()), 0o700), os.WriteFile(h.keysFile(), []byte(good+wide+wide), 0o600)); err != nil {
		t.Fatal(err)
	}
	code, said := h.exit("peers")
	if code != 0 || strings.Count(said, "Warning: ") != 2 || !strings.Contains(said, `"pty"`) || !strings.Contains(said, "sessionbay peers remove fedcba9876543210") || strings.Contains(said, "remove 0123456789abcdef") {
		t.Errorf("%d %s", code, said)
	}
	if code, said := h.exit("peers", "remove", "desk"); code != 0 || h.keys() != good {
		t.Errorf("%d %s\n%s", code, said, h.keys())
	}
	if code, said := h.exit("peers"); code != 0 || strings.Contains(said, "Warning") {
		t.Errorf("%d %s", code, said)
	}
}

// When the new key does not work, for example since the machine reads another file, all is as before.
func TestAnAddThatFailsIsUndone(t *testing.T) {
	hub, box := twoMachines(t)
	hub.serve()
	box.serve()
	if err := os.WriteFile(filepath.Join(box.dir, "refuses-keys"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, said := hub.inTerminal("y\n", "servers", "add", "box")
	if code != 1 || !strings.Contains(said, "it is not there yet and will be made") || !strings.Contains(said, "does not take the new key") || !strings.Contains(said, "the line is out of the file again") {
		t.Errorf("%d %s", code, said)
	}
	if box.keys() != "" || len(hub.privateKeys()) > 0 {
		t.Errorf("%s %v", box.keys(), hub.privateKeys())
	}
	if _, body := hub.api("GET", "/api/servers"); !strings.Contains(body, `"items":[]`) {
		t.Errorf("%s", body)
	}
}

func TestAddWithTheUsersOwnSSH(t *testing.T) {
	hub, box := twoMachines(t)
	hub.serve()
	box.serve()
	code, said := hub.exit("servers", "add", "--use-my-ssh", "--name", "box", "box")
	if code != 0 || !strings.Contains(said, "Nothing is changed on box") {
		t.Fatalf("%d %s", code, said)
	}
	hub.state(servers.Online)
	if code, said := box.exit("peers"); code != 0 || !strings.Contains(said, "1 connection through an SSH login of your own") {
		t.Errorf("%d %s", code, said)
	}
	if box.keys() != "" || len(hub.privateKeys()) > 0 {
		t.Errorf("%s %v", box.keys(), hub.privateKeys())
	}
	if code, said := hub.exit("servers", "remove", "box"); code != 0 || strings.Contains(said, "could not") || strings.Contains(said, "key") {
		t.Errorf("%d %s", code, said)
	}
}

func TestServersThatCannotBeAdded(t *testing.T) {
	hub, box := twoMachines(t)
	hub.serve()
	add := func(address, want string) {
		t.Helper()
		code, said := hub.inTerminal("y\n", "servers", "add", address)
		if code != 1 || !strings.Contains(said, want) || strings.Contains(said, "[y/N]") {
			t.Errorf("%s: %d %s", address, code, said)
		}
	}
	add("nowhere", "Could not resolve")
	add("me@box:2222", "sessionbay servers add ssh://me@box:2222\n")
	add("box:22", "sessionbay servers add ssh://box:22\n")
	add("me@corp@box:2222", "sessionbay servers add ssh://me%40corp@box:2222\n")
	const entry = "Add this to ~/.ssh/config on this computer:\n  Host my-server\n    HostName fd00::1\n    Port 2222\n"
	const then = "Then run: sessionbay servers add my-server\n"
	add("me@[fd00::1]:2222", entry+"    User me\n"+then)
	add("ssh://me%40corp@[fd00::1]:2222", entry+"    User me@corp\n"+then)
	add("[fd00::1]:2222", entry+then)
	add("me@[fd00::1]:22", "sessionbay servers add me@fd00::1\n")
	add("ssh://[fd00::1]", "sessionbay servers add fd00::1\n")
	for _, address := range []string{"fd00::1", "me@fd00::1:22", "::1", "me@box", "ssh://me@box:2222", "ssh://box", "-x@box:22", "$(id)@box:22", "me@[$(id)]:22", "me@[::1\n]:22"} {
		if got := asSSHTakesIt(address); got != "" {
			t.Errorf("%s: %s", address, got)
		}
	}
	add("box;id", "no address for SSH")
	add("box", "not running")
	start := "systemctl --user start sessionbay"
	if hostOS == "darwin" {
		start = "launchctl kickstart"
	}
	add("box", "try again:\n  "+start)
	hosts := filepath.Join(hub.dir, "hosts")
	empty := newHome(t)
	if err := errors.Join(os.WriteFile(filepath.Join(hosts, "me"), []byte(hub.dir), 0o600), os.WriteFile(filepath.Join(hosts, "empty"), []byte(empty.dir), 0o600),
		os.Symlink(filepath.Join(box.dir, ".local"), filepath.Join(hub.dir, ".local"))); err != nil {
		t.Fatal(err)
	}
	add("me", "this SessionBay itself")
	add("empty", "not installed there, or only under an earlier name. To install it, run this on empty, then try again here:\n  curl -fsSL https://")
	box.serve()
	if err := os.Symlink(hub.dir, filepath.Join(box.dir, ".ssh")); err != nil {
		t.Fatal(err)
	}
	add("box", "is a link")
	if len(hub.privateKeys()) > 0 {
		t.Errorf("%v", hub.privateKeys())
	}
}

// The hub may be gone in the middle, and nobody reads what is said.
func TestAnAcceptWhoseHubIsGoneIsUndone(t *testing.T) {
	h := newHome(t)
	h.serve()
	pair, err := servers.NewPair()
	if err != nil {
		t.Fatal(err)
	}
	cmd, stream := h.piped("peers", "accept")
	_, _ = io.WriteString(stream, `{"id":"0123456789abcdef","name":"laptop","public_key":"`+pair.Public+`"}`+"\n")
	said := make([]byte, 64<<10)
	for got := ""; !strings.Contains(got, "authorized_keys"); {
		n, err := stream.Reader.Read(said)
		if err != nil {
			t.Fatalf("%s %v", got, err)
		}
		got += string(said[:n])
	}
	_ = stream.Reader.(io.Closer).Close()
	_, _ = io.WriteString(stream, `{"write":true}`+"\n")
	wait(t, cmd)
	if h.keys() != "" {
		t.Errorf("the line is left: %s", h.keys())
	}
}
