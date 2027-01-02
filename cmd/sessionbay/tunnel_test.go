package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/service"
)

// The stand-ins for what the script of the tunnel calls. They note their calls, and the state of the
// computer is in files of its home: which ports are taken, whether ssh logs in and whether the service runs.
var stand = map[string]string{
	"uname": `cat "$HOME/system"`,
	"id":    `echo 1000`,
	"sleep": `:`,
	"ssh": `echo "ssh $* agent=${SSH_AUTH_SOCK-none}" >>"$HOME/calls"
if [ -e "$HOME/needs-agent" ] && [ "${SSH_AUTH_SOCK-}" != /the/service/agent ]; then echo "me@box: Permission denied (publickey)." >&2; exit 255; fi
[ ! -e "$HOME/no-login" ] || { echo "me@box: Permission denied (publickey)." >&2; exit 255; }`,
	"systemctl": `echo "systemctl $*" >>"$HOME/calls"
case "$*" in
*show-environment) [ ! -e "$HOME/no-session" ] || exit 1; echo "LANG=C"; [ ! -e "$HOME/needs-agent" ] || echo "SSH_AUTH_SOCK=/the/service/agent" ;;
*restart*) : >"$HOME/runs" ;;
*disable*) rm -f "$HOME/runs" ;;
esac`,
	"launchctl": `echo "launchctl $*" >>"$HOME/calls"
case "$*" in
"print "*) [ ! -e "$HOME/no-session" ] || exit 1 ;;
"getenv "*) [ ! -e "$HOME/needs-agent" ] || echo "/the/service/agent" ;;
"bootstrap "*) if [ -e "$HOME/busy" ]; then rm "$HOME/busy"; exit 5; fi; : >"$HOME/runs" ;;
"bootout "*) rm -f "$HOME/runs" ;;
esac`,
	// Something listens at the ports of the file taken. The tunnel answers as SessionBay does.
	"curl": `for last; do :; done
case $last in
*/api/healthz)
    [ -e "$HOME/runs" ] && [ ! -e "$HOME/dead" ] || exit 7
    echo "curl $* $(cat)" >>"$HOME/calls"
    echo '{"status":"ok"}' ;;
*) grep -qxF "$last" "$HOME/taken" || exit 7 ;;
esac`,
}

// computer is the user's own, with stand-ins for its programs.
type computer struct {
	t         *testing.T
	home, bin string
	script    string
}

func newComputer(t *testing.T, system string) *computer {
	t.Helper()
	root := t.TempDir()
	c := &computer{t: t, home: filepath.Join(root, "my home"), bin: filepath.Join(root, "bin")}
	script, err := loginCode{Code: "ABCD", ExpiresAt: time.Now(), Links: []string{"http://ab12.sessionbay.localhost:7171/login#code=ABCD"}}.tunnelScript()
	if err != nil {
		t.Fatal(err)
	}
	c.script = script
	if err := errors.Join(os.Mkdir(c.home, 0o700), os.Mkdir(c.bin, 0o700)); err != nil {
		t.Fatal(err)
	}
	for name, text := range stand {
		if err := os.WriteFile(filepath.Join(c.bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	c.put("system", system+"\n")
	c.put("taken", "")
	return c
}

func (c *computer) put(name, text string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.home, name), []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) read(name string) string {
	c.t.Helper()
	raw, err := os.ReadFile(filepath.Join(c.home, name))
	if err != nil && !os.IsNotExist(err) {
		c.t.Fatal(err)
	}
	return string(raw)
}

// run gives the script to sh through its input, as the pipe from ssh does.
func (c *computer) run(args ...string) (int, string) {
	c.t.Helper()
	cmd := exec.CommandContext(c.t.Context(), "sh", append([]string{"-s", "--"}, args...)...)
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + c.bin + ":/usr/bin:/bin", "SSH_AUTH_SOCK=/of/this/terminal"}
	cmd.Stdin = strings.NewReader(c.script)
	out, _ := cmd.CombinedOutput()
	return cmd.ProcessState.ExitCode(), strings.ReplaceAll(string(out), c.home, "HOME")
}

// files are those that the script can have made.
func (c *computer) files() (out []string) {
	for _, dir := range []string{".config/systemd/user", "Library/LaunchAgents"} {
		entries, _ := os.ReadDir(filepath.Join(c.home, dir))
		for _, one := range entries {
			out = append(out, dir+"/"+one.Name())
		}
	}
	return out
}

const (
	unitFile  = ".config/systemd/user/sessionbay-tunnel-me-10-8-0-20.service"
	plistFile = "Library/LaunchAgents/local.sessionbay.tunnel.me-10-8-0-20.plist"

	tunnelRuns = `Checking that ssh logs in to me@10.8.0.20 without typing ...
The tunnel to me@10.8.0.20 runs. It comes back by itself after a drop, a sleep and your next login.

Open this in Chrome or Firefox on this computer and press "Log in":
  http://ab12.sessionbay.localhost:7171/login#code=ABCD
The code works for one browser, once, within 10 minutes.

To remove the tunnel:
`
	againToRemove = "or run the same command again with --remove before the address: ... | sh -s -- --remove me@10.8.0.20\n"
)

func TestTheTunnelOnLinux(t *testing.T) {
	c := newComputer(t, "Linux")
	want := tunnelRuns + "  systemctl --user disable --now sessionbay-tunnel-me-10-8-0-20.service && rm \"HOME/" + unitFile + "\"\n" + againToRemove
	if code, said := c.run("me@10.8.0.20"); code != 0 || said != want {
		t.Fatalf("%d\n%s\nwant\n%s", code, said, want)
	}
	unit := strings.ReplaceAll(c.read(unitFile), c.bin, "BIN")
	const wantUnit = `# Written by "sessionbay network tunnel", which replaces it.
[Unit]
Description=SSH tunnel to the SessionBay on me@10.8.0.20
StartLimitIntervalSec=0

[Service]
Environment="SESSIONBAY_TUNNEL=7171 me@10.8.0.20"
Environment="PATH=BIN:/usr/bin:/bin"
ExecStart="BIN/ssh" "-N" "-T" "-o" "BatchMode=yes" "-o" "ExitOnForwardFailure=yes" "-o" "ServerAliveInterval=15" "-o" "ServerAliveCountMax=3" "-o" "ConnectTimeout=15" "-o" "ControlMaster=no" "-o" "ControlPath=none" "-o" "RemoteCommand=none" "-o" "GatewayPorts=no" "-o" "ForwardAgent=no" "-o" "ForwardX11=no" "-o" "PermitLocalCommand=no" "-L" "7171:127.0.0.1:7171" "--" "me@10.8.0.20"
Restart=always
RestartSec=10

[Install]
WantedBy=default.target
`
	if unit != wantUnit {
		t.Errorf("%s", unit)
	}
	for _, call := range []string{"systemctl --user daemon-reload\n", "systemctl --user enable sessionbay-tunnel-me-10-8-0-20.service\n", "systemctl --user restart sessionbay-tunnel-me-10-8-0-20.service\n",
		"-K - http://127.0.0.1:7171/api/healthz header = \"Host: ab12.sessionbay.localhost:7171\"\n", "BatchMode=yes", " agent=none\n"} {
		if !strings.Contains(c.read("calls"), call) {
			t.Errorf("no %q in\n%s", call, c.read("calls"))
		}
	}
	// Once more: its own port is taken by itself, and stays.
	c.put("taken", "http://127.0.0.1:7171/\n")
	if code, said := c.run("me@10.8.0.20"); code != 0 || said != want || len(c.files()) != 1 {
		t.Errorf("%d %s %q", code, said, c.files())
	}
	if code, said := c.run("--remove", "me@10.8.0.20"); code != 0 || said != "The tunnel to me@10.8.0.20 was removed.\n" || len(c.files()) > 0 || !strings.Contains(c.read("calls"), "systemctl --user disable --now sessionbay-tunnel-me-10-8-0-20.service\n") {
		t.Errorf("%d %s %q", code, said, c.files())
	}
	if code, said := c.run("--remove", "me@10.8.0.20"); code != 1 || !strings.Contains(said, "there is no tunnel to me@10.8.0.20") {
		t.Errorf("%d %s", code, said)
	}
}

func TestTheTunnelOnAMac(t *testing.T) {
	c := newComputer(t, "Darwin")
	c.put("busy", "") // launchd lets go of an earlier one only after a moment
	want := tunnelRuns + "  launchctl bootout gui/1000/local.sessionbay.tunnel.me-10-8-0-20; rm \"HOME/" + plistFile + "\"\n" + againToRemove
	if code, said := c.run("me@10.8.0.20"); code != 0 || said != want {
		t.Fatalf("%d\n%s\nwant\n%s", code, said, want)
	}
	plist := c.read(plistFile)
	for _, part := range []string{"<key>Label</key><string>local.sessionbay.tunnel.me-10-8-0-20</string>", "    <string>-L</string>\n    <string>7171:127.0.0.1:7171</string>\n    <string>--</string>\n    <string>me@10.8.0.20</string>\n",
		"<key>RunAtLoad</key><true/>", "<key>KeepAlive</key><true/>", "<string>7171 me@10.8.0.20</string>", "<string>ServerAliveInterval=15</string>", "<string>ExitOnForwardFailure=yes</string>"} {
		if !strings.Contains(plist, part) {
			t.Errorf("no %s in\n%s", part, plist)
		}
	}
	if got := service.PlistEnvironment([]byte(plist))["SESSIONBAY_TUNNEL"]; got != "7171 me@10.8.0.20" {
		t.Errorf("the property list has %q", got)
	}
	if code, said := c.run("me@10.8.0.20"); code != 0 || said != want {
		t.Errorf("again: %d %s", code, said)
	}
	if code, said := c.run("--remove", "me@10.8.0.20"); code != 0 || len(c.files()) > 0 || c.read("runs") != "" {
		t.Errorf("%d %s %q", code, said, c.files())
	}
}

func TestTheTunnelTakesAnotherPort(t *testing.T) {
	for _, taken := range []string{"http://127.0.0.1:7171/\n", "http://[::1]:7171/\n"} {
		c := newComputer(t, "Linux")
		c.put("taken", taken+"http://127.0.0.1:7272/\n")
		code, said := c.run("ssh://me%40corp@box:2222")
		if code != 0 || !strings.Contains(said, "Port 7171 of this computer is taken, so it is at port 7373 here.\n") || !strings.Contains(said, "http://ab12.sessionbay.localhost:7373/login#code=ABCD") {
			t.Fatalf("%d %s", code, said)
		}
		unit := c.read(".config/systemd/user/sessionbay-tunnel-me-40corp-box-2222.service")
		if !strings.Contains(unit, `"-L" "7373:127.0.0.1:7171" "--" "ssh://me%%40corp@box:2222"`) || !strings.Contains(unit, `SESSIONBAY_TUNNEL=7373 ssh://me%%40corp@box:2222"`) {
			t.Errorf("%s", unit)
		}
		if !strings.Contains(c.read("calls"), " -- ssh://me%40corp@box:2222 true agent") {
			t.Errorf("%s", c.read("calls"))
		}
		if code, said := c.run("--remove", "ssh://me%40corp@box:2222"); code != 0 || len(c.files()) > 0 {
			t.Errorf("%d %s", code, said)
		}
	}
}

// A run that fails leaves the tunnel that worked before as it was, at its port.
func TestATunnelStaysWhenItsNextRunFails(t *testing.T) {
	for system, file := range map[string]string{"Linux": unitFile, "Darwin": plistFile} {
		c := newComputer(t, system)
		c.put("taken", "http://127.0.0.1:7171/\n")
		if code, said := c.run("me@10.8.0.20"); code != 0 {
			t.Fatalf("%d %s", code, said)
		}
		c.put(file, c.read(file)+"\n") // to tell it from a new one
		before := c.read(file)
		c.put("dead", "")
		code, said := c.run("me@10.8.0.20")
		if _, err := os.Stat(filepath.Join(c.home, "runs")); err != nil || code != 1 || c.read(file) != before || len(c.files()) != 1 || !strings.Contains(said, "The tunnel that was here before is back, at port 7272.") {
			t.Errorf("%s: %v %d %s %q", system, err, code, said, c.files())
		}
		if err := os.Remove(filepath.Join(c.home, "dead")); err != nil {
			t.Fatal(err)
		}
		c.put("no-login", "")
		if code, _ := c.run("me@10.8.0.20"); code != 1 || c.read(file) != before {
			t.Errorf("%s without a login: %d", system, code)
		}
	}
}

// What cannot work changes nothing, and says why.
func TestATunnelThatCannotWork(t *testing.T) {
	for _, system := range []string{"Linux", "Darwin"} {
		for state, want := range map[string]string{
			"no-login": "cannot log in to me@10.8.0.20 without typing", "no-session": "Nothing was changed", "dead": "The service was taken out again",
		} {
			c := newComputer(t, system)
			c.put(state, "")
			if code, said := c.run("me@10.8.0.20"); code != 1 || !strings.Contains(said, want) || len(c.files()) > 0 || c.read("runs") != "" || strings.Contains(said, "#code=") {
				t.Errorf("%s, %s: %d %s %q", system, state, code, said, c.files())
			}
		}
		// A key that the agent of the service holds is as good as one without a passphrase.
		c := newComputer(t, system)
		c.put("needs-agent", "")
		if code, said := c.run("me@10.8.0.20"); code != 0 {
			t.Errorf("%s with an agent: %d %s", system, code, said)
		}
	}
	c := newComputer(t, "Linux")
	c.put("taken", strings.Join([]string{"http://127.0.0.1:7171/", "http://127.0.0.1:7272/", "http://127.0.0.1:7373/", "http://127.0.0.1:7474/", "http://127.0.0.1:7575/"}, "\n")+"\n")
	if code, said := c.run("me@10.8.0.20"); code != 1 || !strings.Contains(said, "all taken") || len(c.files()) > 0 {
		t.Errorf("%d %s", code, said)
	}
	// A file of somebody else, also of a tunnel whose address gives the same name, stays as it is.
	for _, text := range []string{"[Service]\n", "Environment=\"SESSIONBAY_TUNNEL=7171 me@10-8-0-20\"\n"} {
		c := newComputer(t, "Linux")
		if err := os.MkdirAll(filepath.Join(c.home, filepath.Dir(unitFile)), 0o700); err != nil {
			t.Fatal(err)
		}
		c.put(unitFile, text)
		for _, args := range [][]string{{"me@10.8.0.20"}, {"--remove", "me@10.8.0.20"}} {
			if code, said := c.run(args...); code != 1 || !strings.Contains(said, "is not the tunnel to me@10.8.0.20") || c.read(unitFile) != text {
				t.Errorf("%q: %d %s", args, code, said)
			}
		}
	}
	c = newComputer(t, "MINGW64_NT")
	if code, said := c.run("me@10.8.0.20"); code != 1 || !strings.Contains(said, "on a Mac and on Linux only") {
		t.Errorf("%d %s", code, said)
	}
	for _, address := range []string{"", "-oProxyCommand=id", "me@box;id", "$(id)", "me@[fd00::1]", "a b", "ssh://-x", "http://x", "me@box\nid", "box'", strings.Repeat("a", 252)} {
		c := newComputer(t, "Linux")
		if code, said := c.run(address); code != 1 || !strings.Contains(said, "address") || c.read("calls") != "" {
			t.Errorf("%q: %d %s\n%s", address, code, said, c.read("calls"))
		}
	}
	for _, args := range [][]string{nil, {"a", "b"}, {"--remove"}} {
		if code, said := c.run(args...); code != 1 || !strings.Contains(said, "give the address") {
			t.Errorf("%q: %d %s", args, code, said)
		}
	}
	// A copy that was cut off does nothing.
	c = newComputer(t, "Linux")
	c.script = c.script[:len(c.script)*9/10]
	if _, _ = c.run("me@10.8.0.20"); c.read("calls") != "" || len(c.files()) > 0 {
		t.Errorf("%s", c.read("calls"))
	}
}

func TestTheScriptTakesOnlyPlainValues(t *testing.T) {
	for _, c := range []loginCode{
		{Code: "AB'; id", Links: []string{privateLink}}, {Code: "ABCD", Links: []string{plainLink}}, {Code: "ABCD", Links: []string{"http://$(id).sessionbay.localhost:7171/"}},
	} {
		if script, err := c.tunnelScript(); err == nil || script != "" {
			t.Errorf("%+v gave a script", c)
		}
	}
}
