package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/engeloded/helmyard/internal/client"
	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/install"
)

// served is a daemon in the test, with a real configuration file.
type served struct {
	t             *testing.T
	path          string
	address, by   string
	how, withheld string
	refuses       string // the path that it refuses
	stuck         bool   // it does not come back at a new address
	asked         []string
}

func (s *served) Do(_ context.Context, method, path string, in any) (json.RawMessage, error) {
	s.asked = append(s.asked, method+" "+path)
	if s.refuses == path {
		return nil, &client.Refusal{Status: 409, Message: "the daemon says no"}
	}
	file, err := config.ReadFile(s.path)
	if err != nil {
		s.t.Fatal(err)
	}
	answer := map[string]any{}
	switch method + " " + path {
	case "GET /api/setup":
		answer["listen"] = map[string]string{"address": s.address, "by": s.by}
	case "GET /api/config":
		answer = map[string]any{"path": s.path, "exists": file.Exists, "revision": file.Revision, "text": string(file.Text),
			"withheld": s.withheld, "restart": map[string]any{"available": s.how == "", "how": s.how}}
	case "PUT /api/config":
		body := in.(map[string]string)
		if _, err := config.Save(s.path, []byte(body["text"]), body["revision"]); err != nil {
			s.t.Fatal(err)
		}
		now, _ := config.ReadFile(s.path)
		answer["revision"] = now.Revision
	case "POST /api/config/apply":
		if !s.stuck {
			s.start()
		}
		return nil, errors.New("the restart cut the answer off")
	case "POST /api/login/code":
		links := []string{"http://ab12.helmyard.localhost:7171/login#code=ABCD"}
		if ip, _ := (listening{Address: s.address}).parts(); !ip.IsLoopback() {
			links = append(links, "http://"+s.address+"/login#code=ABCD")
		}
		answer = map[string]any{"code": "ABCD", "expires_at": time.Date(2030, 1, 2, 9, 14, 0, 0, time.Local), "links": links}
	default:
		s.t.Fatalf("%s %s", method, path)
	}
	raw, err := json.Marshal(answer)
	return raw, err
}

// start takes the address of the file, as a daemon that starts.
func (s *served) start() {
	c, err := config.Load(s.path, "/home/me")
	if err != nil {
		s.t.Fatal(err)
	}
	s.address = c.Listen
}

func (s *served) file() string {
	file, err := config.ReadFile(s.path)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(file.Text)
}

var ownForTests = []ownAddress{
	{netip.MustParseAddr("fd00::7"), "eth0", false}, {netip.MustParseAddr("172.17.0.1"), "docker0", true},
	{netip.MustParseAddr("192.168.1.5"), "wlan0", false}, {netip.MustParseAddr("10.8.0.20"), "eth0", false},
	{netip.MustParseAddr("203.0.113.5"), "eth1", false},
}

// openingFor has the answers typed one after the other; "" as answers is a terminal that ends at once.
func openingFor(t *testing.T, answers string) (*opening, *served, *strings.Builder) {
	t.Helper()
	s := &served{t: t, path: filepath.Join(t.TempDir(), "helmyard", "config.yaml"), address: config.DefaultListen}
	out := &strings.Builder{}
	typed := strings.SplitAfter(answers, "\n")
	return &opening{
		ctx: t.Context(), out: out, home: "/home/me", comesBack: 50 * time.Millisecond, isReached: 50 * time.Millisecond,
		seat: seat{away: true, reach: reachOf("10.8.0.9 5000 10.8.0.20 22", "me", "box"), program: "helmyard"},
		line: func() (string, error) {
			if typed[0] == "" {
				return "", io.EOF
			}
			line := strings.TrimSpace(typed[0])
			fmt.Fprintln(out, line) // as a terminal shows it
			typed = typed[1:]
			return line, nil
		},
		daemon:  func() (install.API, error) { return s, nil },
		restart: func(context.Context) error { s.start(); return nil },
		own:     func() ([]ownAddress, error) { return ownForTests, nil },
		answers: func(context.Context, string) error { return nil },
	}, s, out
}

const theQuestion = `Helmyard answers only on this machine.

How will you open Helmyard?
  1. Directly, over your network or VPN
  2. Through SSH only. Nothing is opened to the network
  3. From a Helmyard you already use on another computer
`

const onLoopback = `Helmyard answers only on this machine. On your own computer, run this and leave it running:
  ssh -N -o ExitOnForwardFailure=yes -L 7171:127.0.0.1:7171 me@10.8.0.20
Then open this there in Chrome or Firefox and press "Log in":
  http://ab12.helmyard.localhost:7171/login#code=ABCD
If you connect in another way than to me@10.8.0.20, such as by a name, use that.

The code ABCD works for one browser, once, until 09:14. For a new one, run here: helmyard login
Other ways, such as your network, a VPN or a tunnel that stays: helmyard network
`

func TestTheThreeWays(t *testing.T) {
	for name, c := range map[string]struct{ answers, want string }{
		"directly": {"1\n\ny\n", theQuestion + `Your choice (Enter changes nothing): 1

At which address of this machine?
  1. 10.8.0.20 (eth0), where your SSH connection came in
  2. 192.168.1.5 (wlan0)
  3. 203.0.113.5 (eth1), which is not a private address
  4. fd00::7 (eth0)
Your choice [1]: 

Helmyard will answer at http://10.8.0.20:7171, besides this machine itself.
This is plain HTTP and not encrypted. Whoever can read the traffic can take over the login and run programs
as you. A VPN protects it only as far as its gateway. Do this only on a network that you trust.
Open it? [y/N] y

Restarting Helmyard. Your sessions keep running.

Helmyard answers at http://10.8.0.20:7171 now. Open this and press "Log in":
  http://10.8.0.20:7171/login#code=ABCD
The code ABCD works for one browser, once, until 09:14. For a new one, run here: helmyard login

If the page does not open, a firewall may block port 7171. Helmyard changes no firewall.
Notifications in the browser and installing the app need HTTPS; alerts through ntfy do not. How to get HTTPS:
  https://github.com/engeloded/helmyard/blob/develop/docs/remote-access.md
To go back to this machine only: helmyard network --listen 127.0.0.1
`},
		"through SSH": {"2\n", theQuestion + `Your choice (Enter changes nothing): 2

On your own computer, run ONE of these there, not here.

For a tunnel that stays, on a Mac or Linux. It comes back after a drop, a sleep and each login:
  ssh me@10.8.0.20 "sh -c 'PATH=~/.local/bin:\$PATH helmyard network tunnel'" | sh -s -- me@10.8.0.20
It needs an SSH login that works without typing. It ends with the link to open.

For a tunnel only while the command runs:
  ssh -N -o ExitOnForwardFailure=yes -L 7171:127.0.0.1:7171 me@10.8.0.20
Then open this there in Chrome or Firefox and press "Log in":
  http://ab12.helmyard.localhost:7171/login#code=ABCD
If ssh says that the address is in use, write another number for the first 7171, and in the link too.

If you connect in another way than to me@10.8.0.20, such as by a name, use that.
The code ABCD works for one browser, once, until 09:14. For a new one, run here: helmyard login
`},
		"from another Helmyard": {"x\n3\n", theQuestion + `Your choice (Enter changes nothing): x
Type a number from 1 to 3.
Your choice (Enter changes nothing): 3

On the computer whose Helmyard you use, run this there, not here. No login is needed here:
  helmyard servers add me@10.8.0.20

If you connect in another way than to me@10.8.0.20, such as by a name, use that.
`},
		"Enter alone": {"\n", theQuestion + "Your choice (Enter changes nothing): \n\nNothing was changed.\n\n" + onLoopback},
		"no answer":   {"", theQuestion + "Your choice (Enter changes nothing): \n\nNothing was changed.\n\n" + onLoopback},
	} {
		o, s, out := openingFor(t, c.answers)
		if err := o.ask(); err != nil || out.String() != c.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, out, c.want)
		}
		want := ""
		if name == "directly" {
			want = "listen: \"10.8.0.20:7171\"\n"
		}
		if s.file() != want {
			t.Errorf("%s: the file is %q", name, s.file())
		}
	}
}

func TestAnAddressIsOpenedOnlyAfterAYes(t *testing.T) {
	for answers, want := range map[string]string{
		"1\n\n\n": "", "1\n\nn\n": "", "1\n\n": "", "1\n2\ny\n": "192.168.1.5", "1\n4\nyes\n": "fd00::7",
		"1\n3\ny\n": "", "1\n3\n\n": "", "1\n3\nyes\n": "203.0.113.5", "1\n9\n0\n1\ny\n": "10.8.0.20",
	} {
		o, s, out := openingFor(t, answers)
		if err := o.ask(); err != nil {
			t.Errorf("%q: %v", answers, err)
		}
		at := ""
		if want != "" {
			at = "listen: \"" + net.JoinHostPort(want, "7171") + "\"\n"
		}
		if s.file() != at || (want == "") != strings.Contains(out.String(), "Nothing was changed") {
			t.Errorf("%q: %q\n%s", answers, s.file(), out)
		}
		if strings.Contains(out.String(), "whole internet") != strings.HasPrefix(answers, "1\n3") {
			t.Errorf("%q: the warning of the internet\n%s", answers, out)
		}
	}
}

func TestAnAddressGivenAsAFlag(t *testing.T) {
	for given, want := range map[string]struct{ file, said string }{
		"10.8.0.20":        {"listen: \"10.8.0.20:7171\"\n", "not encrypted. Whoever can read"},
		"172.17.0.1":       {"listen: \"172.17.0.1:7171\"\n", "not encrypted. Whoever can read"},
		"[fd00::7]":        {"listen: \"[fd00::7]:7171\"\n", "http://[fd00::7]:7171/login#code=ABCD"},
		"203.0.113.5":      {"listen: \"203.0.113.5:7171\"\n", "WARNING: 203.0.113.5 is not a private address"},
		"127.0.0.1":        {"", "answers only on this machine now"},
		"10.8.0.21":        {"", "does not have the address 10.8.0.21. It has: 10.8.0.20, 192.168.1.5, 203.0.113.5, fd00::7"},
		"0.0.0.0":          {"", "every address"},
		"::":               {"", "every address"},
		"fe80::1%eth0":     {"", "cannot be opened"},
		"224.0.0.1":        {"", "cannot be opened"},
		"10.8.0.20:7171":   {"", "without a port"},
		"box.example; id;": {"", "is no IP address"},
	} {
		o, s, out := openingFor(t, "")
		o.line = nil // for a script
		if err := o.at(given); err != nil {
			fmt.Fprint(out, err)
		}
		if s.file() != want.file || !strings.Contains(out.String(), want.said) {
			t.Errorf("%s: %q\n%s", given, s.file(), out)
		}
	}
	// And back again, with what else is in the file.
	o, s, out := openingFor(t, "")
	if err := errors.Join(os.MkdirAll(filepath.Dir(s.path), 0o700), os.WriteFile(s.path, []byte("listen: 10.8.0.20:7171 # the VPN\ntasks: {mode: off}\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	s.start()
	if err := o.at("127.0.0.1"); err != nil || s.file() != "listen: \"127.0.0.1:7171\" # the VPN\ntasks: {mode: off}\n" || !strings.HasSuffix(out.String(), "only on this machine now.\n\n"+onLoopback) {
		t.Errorf("%v %q\n%s", err, s.file(), out)
	}
}

// An install with an address that cannot be opened stops before it begins.
func TestAnInstallAtAWrongAddress(t *testing.T) {
	h := newHome(t)
	for given, want := range map[string]string{"0.0.0.0": "every address", "box": "is no IP address"} {
		if code, said := h.exit("install", "--listen", given); code != exitFailed || !strings.Contains(said, want) {
			t.Errorf("%s: %d %s", given, code, said)
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, ".local")); !os.IsNotExist(err) {
		t.Errorf("something was installed: %v", err)
	}
}

// Without a terminal nothing is asked, and each state is said.
func TestTheStateOfTheNetwork(t *testing.T) {
	for address, want := range map[string]string{
		"127.0.0.1:7171": "Helmyard answers only on this machine.\n", "[::1]:7171": "Helmyard answers only on this machine.\n", "localhost:7171": "Helmyard answers only on this machine.\n",
		"10.8.0.20:7171": "Helmyard answers at http://10.8.0.20:7171, over plain HTTP, and on this machine.\n",
		"0.0.0.0:7171":   "Helmyard answers at every address of this machine, port 7171, over plain HTTP.\n",
	} {
		o, s, out := openingFor(t, "")
		o.line, s.address = nil, address
		if err := o.ask(); err != nil || !strings.HasPrefix(out.String(), want) || !strings.Contains(out.String(), "helmyard network --listen ADDRESS\n") {
			t.Errorf("%s: %v\n%s", address, err, out)
		}
	}
}

func TestSSHClosesTheNetworkOnlyAfterAYes(t *testing.T) {
	for answer, want := range map[string]string{"y\n": "127.0.0.1:7171", "\n": "10.8.0.20:7171", "": "10.8.0.20:7171"} {
		o, s, out := openingFor(t, "2\n"+answer)
		s.address = "10.8.0.20:7171"
		if err := o.ask(); err != nil || s.address != want || !strings.Contains(out.String(), "open to the network at 10.8.0.20. Close that? [y/N]") {
			t.Errorf("%q: %v %s\n%s", answer, err, s.address, out)
		}
	}
}

func TestWhatKeepsTheAddress(t *testing.T) {
	const old = "# mine\nlisten: 127.0.0.1:7171\n"
	for name, c := range map[string]struct {
		change func(o *opening, s *served)
		want   string
		by     string // where it answers after that
	}{
		"a variable":   {func(_ *opening, s *served) { s.by = "HELMYARD_ADDR" }, "is set by HELMYARD_ADDR", ""},
		"no service":   {func(_ *opening, s *served) { s.how = "the daemon does not run as a service" }, "nothing was changed: the daemon does not run as a service", ""},
		"a key in it":  {func(_ *opening, s *served) { s.withheld = "line 3 seems to hold a key" }, "line 3 seems to hold a key", ""},
		"a taken port": {func(_ *opening, s *served) { s.refuses = "/api/config" }, "the daemon says no", ""},
		"no restart":   {func(_ *opening, s *served) { s.refuses = "/api/config/apply" }, "nothing was changed: the daemon says no", ""},
		"not reached": {func(o *opening, _ *served) {
			o.answers = func(_ context.Context, at string) error {
				if at != config.DefaultListen {
					return errors.New("no route")
				}
				return nil
			}
		}, "does not answer at 10.8.0.20:7171: no route. It is back at 127.0.0.1:7171", ""},
		"did not start": {func(o *opening, s *served) { s.stuck = true }, "did not start at 10.8.0.20:7171", ""},
		"did not come back": {func(o *opening, _ *served) {
			o.answers = func(context.Context, string) error { return errors.New("no route") }
		}, "It did not come back at 127.0.0.1:7171 either: helmyard doctor says", ""},
	} {
		for _, text := range []string{old, ""} {
			o, s, _ := openingFor(t, "1\n\ny\n")
			if text != "" {
				if err := errors.Join(os.MkdirAll(filepath.Dir(s.path), 0o700), os.WriteFile(s.path, []byte(text), 0o600)); err != nil {
					t.Fatal(err)
				}
			}
			c.change(o, s)
			if err := o.ask(); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v", name, err)
			}
			if _, err := os.Stat(s.path); s.file() != text || (err == nil) != (text != "") || s.address != config.DefaultListen {
				t.Errorf("%s: it is at %s with %q", name, s.address, s.file())
			}
		}
	}
}

func TestOwnAddressesOfThisMachine(t *testing.T) {
	all, err := ownAddresses()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all {
		if one.ip.IsLoopback() || one.ip.IsLinkLocalUnicast() || one.ip.Is4In6() || one.inter == "" {
			t.Errorf("%+v", one)
		}
	}
	for name, want := range map[string]bool{"docker0": true, "br-1f2e": true, "virbr0": true, "veth12": true, "eth0": false, "vmbr0": false, "br0": false, "tailscale0": false, "wg0": false, "en0": false, "bridge100": true} {
		if virtual.MatchString(name) != want {
			t.Errorf("%s", name)
		}
	}
	// The one that the connection came in at is offered also when it is one of containers.
	if got := usable(ownForTests, reachOf("172.17.0.2 1 172.17.0.1 22", "me", "box")); len(got) != 5 || got[0].inter != "docker0" {
		t.Errorf("%+v", got)
	}
	if got := usable(ownForTests, reach{host: "10.8.0.20", guessed: true}); len(got) != 4 || got[0].ip.String() != "192.168.1.5" {
		t.Errorf("%+v", got)
	}
}

// A real daemon goes to an address of this machine and back, under a stand-in for systemd. The page of the
// setup still opens for a new user.
func TestTheNetworkWithARealDaemon(t *testing.T) {
	if hostOS != "linux" {
		t.Skip("the stand-in is one for systemd")
	}
	all, err := ownAddresses()
	if err != nil || len(all) == 0 {
		t.Skipf("this machine has no address on a network: %v", err)
	}
	h := newHome(t)
	bin := filepath.Join(h.dir, "bin")
	const systemctl = `#!/bin/sh
case "$*" in
*" show "*) cat "$HOME/pid" ;;
*" restart "*) : >"$HOME/restart" ;;
esac
`
	if err := errors.Join(os.Mkdir(bin, 0o700), os.WriteFile(filepath.Join(bin, "systemctl"), []byte(systemctl), 0o700)); err != nil {
		t.Fatal(err)
	}
	h.path = bin
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	loopback := free.Addr().String()
	_, port, _ := net.SplitHostPort(loopback)
	_ = free.Close()
	h.config("listen: " + loopback + "\n")
	h.more = []string{"HELMYARD_ADDR=", "SSH_CONNECTION=10.0.0.2 5000 10.0.0.1 22"}
	stop := supervise(h)
	defer stop()
	at := func() string {
		_, body := h.api("GET", "/api/setup")
		var got struct {
			Pending bool
			Listen  listening
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil || !got.Pending {
			t.Errorf("the setup no longer opens: %s", body)
		}
		return got.Listen.Address
	}
	target := net.JoinHostPort(all[0].ip.String(), port)
	code, said := h.exit("network", "--listen", all[0].ip.String())
	if code != exitOK || !strings.Contains(said, "http://"+target+"/login#code=") || at() != target {
		t.Fatalf("%d %s", code, said)
	}
	if err := reached(t.Context(), loopback); err != nil {
		t.Errorf("not over the loopback any more: %v", err)
	}
	if code, said := h.exit("network"); code != exitOK || !strings.HasPrefix(said, "Helmyard answers at http://"+target) {
		t.Errorf("%d %s", code, said)
	}
	code, said = h.typed([]string{"nothing): ", "2\n", "Close that? [y/N] ", "y\n"}, "network")
	if code != exitOK || !strings.Contains(said, "network tunnel'\" | sh -s -- ") || at() != loopback {
		t.Errorf("%d %s", code, said)
	}
	if err := reached(t.Context(), target); err == nil {
		t.Error("it is still open")
	}
	if code, script := h.exit("network", "tunnel"); code != exitOK || !strings.Contains(script, "remote_port='"+port+"'") || strings.Contains(script, "='@") {
		t.Errorf("%d %s", code, script)
	}
}

// supervise runs the daemon and starts it anew when the stand-in for systemctl was asked to.
func supervise(h *home) (stop func()) {
	h.t.Helper()
	pid, wish := filepath.Join(h.dir, "pid"), filepath.Join(h.dir, "restart")
	start := func() func() {
		cmd, out := h.program("serve")
		if err := cmd.Start(); err != nil {
			h.t.Error(err)
			return func() {}
		}
		_ = os.WriteFile(pid, fmt.Appendln(nil, cmd.Process.Pid), 0o600)
		return func() {
			_ = cmd.Process.Signal(os.Interrupt)
			if wait(h.t, cmd) != exitOK {
				h.t.Errorf("the daemon ended badly: %s", out)
			}
		}
	}
	ended, done := make(chan struct{}), make(chan struct{})
	end := start()
	go func() {
		defer close(done)
		for {
			select {
			case <-ended:
				end()
				return
			case <-time.After(20 * time.Millisecond):
			}
			if os.Remove(wish) == nil {
				end()
				end = start()
			}
		}
	}()
	for range 500 {
		if _, err := os.Stat(filepath.Join(h.dir, "data", "daemon.json")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return func() { close(ended); <-done }
}

// typed runs the program in a terminal. What is typed follows on what the program says before it.
func (h *home) typed(talk []string, args ...string) (int, string) {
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
	var said, all strings.Builder
	part := make([]byte, 4096)
	for {
		n, err := screen.Read(part)
		said.Write(part[:n])
		all.Write(part[:n])
		if len(talk) > 1 && strings.Contains(said.String(), talk[0]) {
			said.Reset()
			_, _ = io.WriteString(screen, talk[1])
			talk = talk[2:]
		}
		if err != nil { // it has ended
			break
		}
	}
	_ = cmd.Wait()
	return cmd.ProcessState.ExitCode(), strings.ReplaceAll(all.String(), "\r\n", "\n")
}
