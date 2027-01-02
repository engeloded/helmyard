package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/install"
)

// served is a daemon in the test, with a real configuration file.
type served struct {
	t             *testing.T
	path          string
	address, by   string
	how, withheld string
	refuses       string // the path that it refuses
	pending       bool   // the setup in the browser is to come
	stuck         bool   // it does not come back at a new address
	waits         int    // so many more times it says that this machine does not have the address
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
		answer["pending"] = s.pending
		waits := ""
		if ip, _ := (listening{Address: s.address}).parts(); s.waits > 0 && !ip.IsLoopback() {
			s.waits--
			waits = s.address
		}
		answer["listen"] = map[string]string{"address": s.address, "by": s.by, "waits_for": waits}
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
		links := []string{"http://ab12.sessionbay.localhost:7171/login#code=ABCD"}
		if ip, _ := (listening{Address: s.address}).parts(); s.waits > 0 && !ip.IsLoopback() {
			answer["waits_for"] = s.address
		} else if !ip.IsLoopback() {
			links = append(links, "http://"+s.address+"/login#code=ABCD")
		}
		answer["code"], answer["expires_at"], answer["links"] = "ABCD", time.Date(2030, 1, 2, 9, 14, 0, 0, time.Local), links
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
	s := &served{t: t, path: filepath.Join(t.TempDir(), "sessionbay", "config.yaml"), address: config.DefaultListen}
	out := &strings.Builder{}
	typed := strings.SplitAfter(answers, "\n")
	return &opening{
		ctx: t.Context(), out: out, home: "/home/me", comesBack: 50 * time.Millisecond, isReached: 50 * time.Millisecond,
		seat: seat{away: true, reach: reachOf("10.8.0.9 5000 10.8.0.20 22", "me", "box"), program: "sessionbay"},
		line: func() (string, error) {
			if typed[0] == "" {
				return "", io.EOF
			}
			line := strings.TrimSpace(typed[0])
			fmt.Fprintln(out, line) // as a terminal shows it
			typed = typed[1:]
			return line, nil
		},
		daemon:    func() (install.API, error) { return s, nil },
		restart:   func(context.Context) error { s.start(); return nil },
		setupOpen: func() error { s.asked = append(s.asked, "the setup stays open"); return nil },
		failed:    func(context.Context) string { return "" },
		own:       func() ([]ownAddress, error) { return ownForTests, nil },
		answers:   func(context.Context, string) error { return nil },
	}, s, out
}

const theQuestion = `SessionBay answers only on this machine.

How will you open SessionBay?
  1. Directly, over your network or VPN
  2. Through SSH only. Nothing is opened to the network
  3. From a SessionBay you already use on another computer
`

const onLoopback = `SessionBay answers only on this machine. On your own computer, run this and leave it running:
  ssh -N -o ExitOnForwardFailure=yes -L 7171:127.0.0.1:7171 me@10.8.0.20
Then open this there in Chrome or Firefox and press "Log in":
  http://ab12.sessionbay.localhost:7171/login#code=ABCD
If you connect in another way than to me@10.8.0.20, such as by a name, use that.

The code ABCD works for one browser, once, until 09:14. For a new one, run here: sessionbay login
Other ways, such as your network, a VPN or a tunnel that stays: sessionbay network
`

func TestTheThreeWays(t *testing.T) {
	for name, c := range map[string]struct{ answers, want string }{
		"directly": {"1\n\ny\n", theQuestion + `Your choice (Enter changes nothing): 1

At which address of this machine?
  1. 10.8.0.20 (eth0), where your SSH connection came in
  2. 192.168.1.5 (wlan0)
  3. 203.0.113.5 (eth1), which is not a private address
  4. fd00::7 (eth0)
Addresses of containers and virtual machines are left out. To take one: sessionbay network --listen ADDRESS
Your choice [1]: 

SessionBay will answer at http://10.8.0.20:7171, besides this machine itself.
This is plain HTTP and not encrypted. Whoever can read the traffic can take over the login and run programs
as you. A VPN protects it only as far as its gateway. Do this only on a network that you trust.
Open it? [y/N] y

Restarting SessionBay. Your sessions keep running.
Waiting for it at http://10.8.0.20:7171, for about a minute at most.

SessionBay answers at http://10.8.0.20:7171 now. Open this and press "Log in":
  http://10.8.0.20:7171/login#code=ABCD
The code ABCD works for one browser, once, until 09:14. For a new one, run here: sessionbay login

If the page does not open, a firewall may block port 7171. SessionBay changes no firewall.
Notifications in the browser and installing the app need HTTPS; alerts through ntfy do not. How to get HTTPS:
  https://github.com/engeloded/sessionbay/blob/develop/docs/remote-access.md
To go back to this machine only: sessionbay network --listen 127.0.0.1
`},
		"through SSH": {"2\n", theQuestion + `Your choice (Enter changes nothing): 2

On your own computer, run ONE of these there, not here.

For a tunnel that stays, on a Mac or Linux. It comes back after a drop, a sleep and each login:
  ssh me@10.8.0.20 "sh -c 'PATH=~/.local/bin:\$PATH sessionbay network tunnel'" | sh -s -- me@10.8.0.20
It ends with the link to open. If it ends without one, ssh could not log in.
It needs an SSH login without typing. If yours wants a password or a code each time, only the one below works.
Your computer runs what this account sends: whoever controls the account at that moment, its agents included, can
run programs on your computer. To read the script first, leave out everything from the | on.

For a tunnel only while the command runs:
  ssh -N -o ExitOnForwardFailure=yes -L 7171:127.0.0.1:7171 me@10.8.0.20
Then open this there in Chrome or Firefox and press "Log in":
  http://ab12.sessionbay.localhost:7171/login#code=ABCD
If ssh says that the address is in use, write another number for the first 7171, and in the link too.

If you connect in another way than to me@10.8.0.20, such as by a name, use that.
The code ABCD works for one browser, once, until 09:14. For a new one, run here: sessionbay login
`},
		"from another SessionBay": {"x\n3\n", theQuestion + `Your choice (Enter changes nothing): x
Type a number from 1 to 3.
Your choice (Enter changes nothing): 3

On the computer whose SessionBay you use, run this there, not here. No login is needed here:
  sessionbay servers add me@10.8.0.20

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
		if err := o.at(given, given == "203.0.113.5"); err != nil {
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
	if err := o.at("127.0.0.1", false); err != nil || s.file() != "listen: \"127.0.0.1:7171\" # the VPN\ntasks: {mode: off}\n" || !strings.HasSuffix(out.String(), "only on this machine now.\n\n"+onLoopback) {
		t.Errorf("%v %q\n%s", err, s.file(), out)
	}
}

const forever = 1 << 30

const saysItWaits = `SessionBay waits for http://10.8.0.20:7171, an address that this machine does not have now
(a VPN that is not up?), and will answer there once the address is there. Until then it is reached directly
only from this machine.
`

// waitingFor is a daemon whose address this machine did not have at its start.
func waitingFor(t *testing.T, answers string, times int) (*opening, *served, *strings.Builder) {
	t.Helper()
	o, s, out := openingFor(t, answers)
	if err := errors.Join(os.MkdirAll(filepath.Dir(s.path), 0o700), os.WriteFile(s.path, []byte("listen: 10.8.0.20:7171\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	s.start()
	s.waits = times
	return o, s, out
}

func TestAnAddressThatThisMachineDoesNotHaveNow(t *testing.T) {
	o, _, out := waitingFor(t, "\n", forever)
	if err := o.ask(); err != nil {
		t.Fatal(err)
	}
	said := out.String()
	if !strings.HasPrefix(said, saysItWaits+"\nHow will you") || strings.Count(said, saysItWaits) != 2 || !strings.Contains(said, "ssh -N") || strings.Contains(said, "10.8.0.20:7171/login") {
		t.Error(said)
	}

	// Closing it takes back what was to come.
	o, s, out := waitingFor(t, "2\ny\n", forever)
	if err := o.ask(); err != nil || s.file() != "listen: \"127.0.0.1:7171\"\n" {
		t.Errorf("%v %q", err, s.file())
	}
	if !strings.Contains(out.String(), "\nSessionBay will be open to the network at http://10.8.0.20:7171 once this machine has that address. Close that? [y/N] ") {
		t.Error(out)
	}
}

// The VPN is up again, and the daemon has not looked yet.
func TestAnAddressThatHasJustCome(t *testing.T) {
	o, s, out := waitingFor(t, "", 1)
	if err := o.at("10.8.0.20", false); err != nil || !strings.Contains(out.String(), "answers at http://10.8.0.20:7171 now") {
		t.Errorf("%v\n%s", err, out)
	}
	if slices.Contains(s.asked, "POST /api/config/apply") {
		t.Error("it was restarted")
	}
	o, _, out = waitingFor(t, "", forever)
	if err := o.at("10.8.0.20", false); err == nil || !strings.Contains(err.Error(), "does not answer at 10.8.0.20:7171: it still waits for that address") || strings.Contains(out.String(), "/login#") {
		t.Errorf("%v\n%s", err, out)
	}
}

// Back is to a daemon that waits, which is not reached at its address.
func TestGoingBackToAnAddressThatIsWaitedFor(t *testing.T) {
	o, s, out := waitingFor(t, "", forever)
	o.answers = func(_ context.Context, address string) error { return errors.New("no answer at " + address) }
	if err := o.at("192.168.1.5", false); err == nil || !strings.HasSuffix(err.Error(), "All is as before. "+strings.TrimSpace(saysItWaits)) || s.file() != "listen: 10.8.0.20:7171\n" {
		t.Errorf("%v %q\n%s", err, s.file(), out)
	}
	if !strings.Contains(out.String(), "Going back to waiting for http://10.8.0.20:7171, which can take a minute too.") {
		t.Error(out)
	}
}

// An install with an address that cannot be opened stops before it begins.
func TestAnInstallAtAWrongAddress(t *testing.T) {
	h := newHome(t)
	for given, want := range map[string]string{"0.0.0.0": "every address", "box": "is no IP address", "192.0.2.77": "does not have the address"} {
		if code, said := h.exit("install", "--listen", given); code != exitFailed || !strings.Contains(said, want) {
			t.Errorf("%s: %d %s", given, code, said)
		}
	}
	for _, command := range []string{"install", "network"} {
		if code, said := h.exit(command, "--public"); code != exitFailed || !strings.Contains(said, "goes with --listen") {
			t.Errorf("%s: %d %s", command, code, said)
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, ".local")); !os.IsNotExist(err) {
		t.Errorf("something was installed: %v", err)
	}
}

// Scripts tell an install whose address did not work out from one that failed.
func TestTheStatusOfAnInstall(t *testing.T) {
	for err, want := range map[error]int{nil: exitOK, errors.New("no"): exitFailed, fmt.Errorf("%w x", install.ErrNotOpen): exitNotOpen} {
		var out strings.Builder
		if got := installer(flag.NewFlagSet("install", flag.ContinueOnError), nil, &out, &out, func(context.Context, *install.Host) error { return err }); got != want {
			t.Errorf("%v: %d", err, got)
		}
	}
}

func TestAReadEndsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	from, to := io.Pipe()
	defer to.Close()
	go func() { _, _ = io.WriteString(to, "yes\n") }()
	r, part := &interruptible{ctx: ctx, from: from}, make([]byte, 10)
	if n, err := r.Read(part); err != nil || string(part[:n]) != "yes\n" {
		t.Errorf("%q %v", part[:n], err)
	}
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err := r.Read(part); !errors.Is(err, errInterrupted) {
		t.Errorf("%v", err)
	}
}

// Without a terminal nothing is asked, and each state is said.
func TestTheStateOfTheNetwork(t *testing.T) {
	for address, want := range map[string]string{
		"127.0.0.1:7171": "SessionBay answers only on this machine.\n", "[::1]:7171": "SessionBay answers only on this machine.\n", "localhost:7171": "SessionBay answers only on this machine.\n",
		"10.8.0.20:7171": "SessionBay answers at http://10.8.0.20:7171, over plain HTTP, and on this machine.\n",
		"0.0.0.0:7171":   "SessionBay answers at every address of this machine, port 7171, over plain HTTP.\n",
	} {
		o, s, out := openingFor(t, "")
		o.line, s.address = nil, address
		if err := o.ask(); err != nil || !strings.HasPrefix(out.String(), want) || !strings.Contains(out.String(), "sessionbay network --listen ADDRESS\n") {
			t.Errorf("%s: %v\n%s", address, err, out)
		}
	}
}

func TestSSHClosesTheNetworkOnlyAfterAYes(t *testing.T) {
	for answer, want := range map[string]string{"y\n": "127.0.0.1:7171", "\n": "10.8.0.20:7171", "": "10.8.0.20:7171"} {
		o, s, out := openingFor(t, "2\n"+answer)
		s.address = "10.8.0.20:7171"
		if err := o.ask(); err != nil || s.address != want || !strings.Contains(out.String(), "open to the network at http://10.8.0.20:7171. Close that? [y/N]") {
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
		"a variable":   {func(_ *opening, s *served) { s.by = "SESSIONBAY_ADDR" }, "is set by SESSIONBAY_ADDR", ""},
		"no service":   {func(_ *opening, s *served) { s.how = "the daemon does not run as a service" }, "nothing was changed: the daemon does not run as a service", ""},
		"a key in it":  {func(_ *opening, s *served) { s.withheld = "line 3 seems to hold a key" }, "line 3 seems to hold a key", ""},
		"a taken port": {func(_ *opening, s *served) { s.refuses = "/api/config" }, "the daemon says no", ""},
		"no restart":   {func(_ *opening, s *served) { s.refuses = "/api/config/apply" }, "the daemon says no\nAll is as before. SessionBay answers only on this machine.", ""},
		"not reached": {func(o *opening, _ *served) {
			o.answers = func(_ context.Context, at string) error {
				if at != config.DefaultListen {
					return errors.New("no route")
				}
				return nil
			}
		}, "does not answer at 10.8.0.20:7171: no route\nAll is as before. SessionBay answers only on this machine.", ""},
		"did not start": {func(o *opening, s *served) { s.stuck = true }, "did not start at 10.8.0.20:7171", ""},
		"did not come back": {func(o *opening, _ *served) {
			o.answers = func(context.Context, string) error { return errors.New("no route") }
		}, "The configuration is as before, but SessionBay does not answer at 127.0.0.1:7171", ""},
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

const strongWarning = "WARNING: you came in from the internet, from 198.51.100.7. So this port may be reachable from there too,\n" +
	"if the firewall lets it, where nobody should put SessionBay with only its own login in front.\n" +
	"And a link with 10.0.0.5 may not open from your computer. Then use way 2, through SSH only.\n"

// A provider can lead a public address to a private one of the machine.
func TestAPrivateAddressBehindAPublicOne(t *testing.T) {
	for client, isRisky := range map[string]bool{"198.51.100.7": true, "2001:db8::7": true, "::ffff:198.51.100.7": true, "10.0.0.9": false, "100.64.3.4": false, "fd00::9": false, "fe80::1%eth0": false, "127.0.0.1": false} {
		cloud := func(answers string) (*opening, *served, *strings.Builder) {
			o, s, out := openingFor(t, answers)
			o.seat.reach = reachOf(client+" 5000 10.0.0.5 22", "me", "box")
			o.own = func() ([]ownAddress, error) {
				return []ownAddress{{netip.MustParseAddr("10.0.0.5"), "eth0", false}}, nil
			}
			return o, s, out
		}
		for answer, opens := range map[string]bool{"y\n": !isRisky, "yes\n": true} {
			o, s, out := cloud("1\n" + answer)
			err := o.ask()
			if err != nil || (s.file() != "") != opens || strings.Contains(out.String(), "WARNING: you came in from the internet") != isRisky {
				t.Errorf("%s, %q: %v %q\n%s", client, answer, err, s.file(), out)
			}
			if client == "198.51.100.7" && !strings.Contains(out.String(), "\n\n"+strongWarning+"Type yes to open it all the same: ") {
				t.Errorf("%s", out)
			}
		}
		o, s, _ := cloud("")
		if err := o.at("10.0.0.5", false); (err != nil) != isRisky || isRisky && (len(s.asked) > 0 || !strings.Contains(err.Error(), "give --public") || !strings.Contains(err.Error(), "not encrypted")) {
			t.Errorf("%s: %v", client, err)
		}
		if o, s, _ = cloud(""); o.at("10.0.0.5", true) != nil || s.file() == "" {
			t.Errorf("%s: not opened with --public", client)
		}
		if o, _, _ = cloud(""); o.at("127.0.0.1", false) != nil {
			t.Errorf("%s: this machine itself needs --public", client)
		}
	}
	o, s, _ := openingFor(t, "")
	if err := o.at("203.0.113.5", false); err == nil || !strings.Contains(err.Error(), "whole internet") || !strings.Contains(err.Error(), "give --public") || len(s.asked) > 0 {
		t.Errorf("%v %q", err, s.asked)
	}
}

// A service that failed is not waited for.
func TestAServiceThatFails(t *testing.T) {
	o, s, _ := openingFor(t, "1\n\ny\n")
	o.comesBack = time.Hour
	usual := o.daemon
	o.daemon = func() (install.API, error) {
		if s.address != config.DefaultListen {
			return nil, client.ErrNoDaemon
		}
		return usual()
	}
	o.failed = func(context.Context) string { return "address already in use" }
	err := o.ask()
	if err == nil || !strings.Contains(err.Error(), "the service failed: address already in use\nAll is as before.") || s.address != config.DefaultListen {
		t.Errorf("%v, at %s", err, s.address)
	}
}

// Only a bridge that leads to a network card is one of the machine's own network.
func TestABridgeOfVirtualMachines(t *testing.T) {
	dir := t.TempDir()
	for _, one := range []string{"eno1/device", "eth9/device", "bond0/lower_eno1", "vlan5/lower_bond0", "tap1", "office/bridge", "office/lower_vlan5", "office/lower_tap1",
		"inner/bridge", "inner/lower_tap1", "empty/bridge", "wg0", "br-lan/bridge", "br-lan/lower_eno1", "bridge0/bridge", "bridge0/lower_eno1", "br-1f2e/bridge", "docker0"} {
		if err := os.MkdirAll(filepath.Join(dir, one), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"inner": true, "empty": true, "office": false, "eno1": false, "wg0": false, "bond0": false, "br-lan": false, "bridge0": false, "br-1f2e": true, "docker0": true} {
		if isInner(dir, name) != want {
			t.Errorf("%s", name)
		}
	}
	o, _, _ := openingFor(t, "1\n")
	o.own = func() ([]ownAddress, error) {
		return []ownAddress{{netip.MustParseAddr("172.17.0.1"), "docker0", true}}, nil
	}
	if err := o.ask(); err == nil || !strings.Contains(err.Error(), "no address on a network. Addresses of containers") {
		t.Errorf("%v", err)
	}
}

func TestADaemonThatIsDownNamesItsService(t *testing.T) {
	h := newHome(t)
	h.more = []string{"XDG_CONFIG_HOME="}
	for _, command := range []string{"login", "network", "list"} {
		if _, said := h.exit(command); !strings.Contains(said, "start it with sessionbay serve") {
			t.Errorf("%s: %s", command, said)
		}
	}
	unit := appdir.UnitFileOn(goos, h.dir)
	if err := errors.Join(os.MkdirAll(filepath.Dir(unit), 0o700), os.WriteFile(unit, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"login", "network", "list"} {
		if _, said := h.exit(command); !strings.HasSuffix(said, "no daemon is running. To start it:\n  "+install.StartCommand(goos, h.dir)+"\n") {
			t.Errorf("%s: %s", command, said)
		}
	}
}

// With sudo or at a provider's console it is not known where the user comes from.
func TestAnUnknownClient(t *testing.T) {
	const more = "if its firewall lets it.\n"
	for connection, isSaid := range map[string]bool{"": true, "10.8.0.9 5000 10.8.0.20 22": false} {
		o, s, out := openingFor(t, "1\n1\ny\n")
		o.seat.reach = reachOf(connection, "me", "box")
		if err := o.ask(); err != nil || s.file() == "" || strings.Contains(out.String(), more+"Open it? [y/N] y") != isSaid {
			t.Errorf("%q: %v\n%s", connection, err, out)
		}
		o, _, out = openingFor(t, "")
		o.seat.reach = reachOf(connection, "me", "box")
		if err := o.at("10.8.0.20", false); err != nil || strings.Contains(out.String(), more) != isSaid {
			t.Errorf("%q: %v\n%s", connection, err, out)
		}
	}
}

// A Ctrl-C while the daemon restarts takes the way back too, and what is said then is what the daemon says.
func TestACtrlCDuringTheRestart(t *testing.T) {
	for name, c := range map[string]struct {
		restart func(s *served) error
		want    string
		at      string
	}{
		"it goes back":        {func(s *served) error { s.start(); return nil }, "interrupted\nAll is as before. SessionBay answers only on this machine.", config.DefaultListen},
		"it cannot":           {func(*served) error { return errors.New("no systemd") }, "could not be started again: no systemd\nSessionBay answers at http://10.8.0.20:7171, over plain HTTP", "10.8.0.20:7171"},
		"the file is changed": {nil, "could not be put back: config: the file was changed meanwhile", "10.8.0.20:7171"},
	} {
		o, s, out := openingFor(t, "1\n\ny\n")
		ctx, cancel := context.WithCancel(t.Context())
		o.ctx = ctx
		o.answers = func(_ context.Context, at string) error {
			if at == config.DefaultListen {
				return nil
			}
			if c.restart == nil {
				if err := os.WriteFile(s.path, []byte("# mine\n"), 0o600); err != nil {
					t.Error(err)
				}
			}
			cancel()
			return context.Canceled
		}
		o.restart = func(ctx context.Context) error {
			if ctx.Err() != nil {
				t.Error("the way back is cut off too")
			}
			return c.restart(s)
		}
		err := o.ask()
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "interrupted") || s.address != c.at || !strings.Contains(out.String(), "Going back to http://127.0.0.1:7171") {
			t.Errorf("%s: %v, at %s\n%s", name, err, s.address, out)
		}
	}
}

// Only a user who was not through the setup yet is still to see it.
func TestTheSetupOfANewUserStaysOpen(t *testing.T) {
	for _, isNew := range []bool{true, false} {
		o, s, _ := openingFor(t, "")
		s.pending = isNew
		err := o.at("10.8.0.20", false)
		mark, saved := slices.Index(s.asked, "the setup stays open"), slices.Index(s.asked, "PUT /api/config")
		if err != nil || (mark >= 0) != isNew || mark > saved {
			t.Errorf("%v: %v %q", isNew, err, s.asked)
		}
	}
}

// Settings can save an address that only the next start takes.
func TestAnAddressThatIsSavedOnly(t *testing.T) {
	saved := func(answers string) (*opening, *served, *strings.Builder) {
		o, s, out := openingFor(t, answers)
		if err := errors.Join(os.MkdirAll(filepath.Dir(s.path), 0o700), os.WriteFile(s.path, []byte("listen: 10.8.0.20:7171\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		s.how = "no service" // none is needed: only the file changes
		return o, s, out
	}
	o, s, out := saved("")
	if err := o.at("127.0.0.1", false); err != nil || s.file() != "listen: \"127.0.0.1:7171\"\n" || strings.Contains(strings.Join(s.asked, " "), "apply") {
		t.Errorf("%v %q %q\n%s", err, s.file(), s.asked, out)
	}
	for answer, want := range map[string]string{"y\n": "listen: \"127.0.0.1:7171\"\n", "n\n": "listen: 10.8.0.20:7171\n"} {
		o, s, out = saved("2\n" + answer)
		if err := o.ask(); err != nil || s.file() != want || !strings.Contains(out.String(), "After its next start it answers at http://10.8.0.20:7171 too") ||
			!strings.Contains(out.String(), "open to the network at http://10.8.0.20:7171 after its next start. Close that?") {
			t.Errorf("%q: %v %q\n%s", answer, err, s.file(), out)
		}
	}
}

// networkTests names an address of this machine that TestTheNetworkWithARealDaemon may open.
const networkTests = "SESSIONBAY_TEST_NETWORK"

// ownNetwork is its value in a network of the test's own, where addresses can also go away.
const ownNetwork = "own"

// A real daemon goes to an address of the network and back, under a stand-in for systemd. The page of the
// setup still opens for a new user. It runs in a network of its own, which nobody outside reaches. CI has
// none for a user's program, and lets it use the address of its own machine.
func TestTheNetworkWithARealDaemon(t *testing.T) {
	if hostOS != "linux" {
		t.Skip("the stand-in is one for systemd")
	}
	if os.Getenv(networkTests) == "" {
		const own = `ip link set lo up && ip address add 10.8.0.20/32 dev lo && exec "$0" "$@"`
		if out, err := exec.Command("unshare", "-Urn", "sh", "-c", own, "true").CombinedOutput(); err != nil {
			t.Skipf("no network of its own here: %v %s", err, out)
		}
		cmd := exec.Command("unshare", "-Urn", "sh", "-c", own, os.Args[0], "-test.run=^TestTheNetworkWithARealDaemon$", "-test.v")
		cmd.Env = append(os.Environ(), networkTests+"="+ownNetwork)
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS: TestTheNetworkWithARealDaemon") {
			t.Errorf("%v %s", err, out)
		}
		return
	}
	all, err := ownAddresses()
	if err != nil {
		t.Fatal(err)
	}
	if all = usable(all, reach{}); len(all) == 0 {
		t.Fatal("no address on a network")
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
	// The usual address is free in a network of its own, and a new user has no configuration.
	loopback := config.DefaultListen
	_, port, _ := net.SplitHostPort(loopback)
	h.more = []string{"SESSIONBAY_ADDR=", "SSH_CONNECTION=10.0.0.2 5000 10.0.0.1 22"}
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
	code, said := h.exit("network", "--listen", all[0].ip.String(), "--public")
	if code != exitOK || !strings.Contains(said, "http://"+target+"/login#code=") || at() != target {
		t.Fatalf("%d %s", code, said)
	}
	if err := reached(t.Context(), loopback); err != nil {
		t.Errorf("not over the loopback any more: %v", err)
	}
	if code, said := h.exit("network"); code != exitOK || !strings.HasPrefix(said, "SessionBay answers at http://"+target) {
		t.Errorf("%d %s", code, said)
	}
	if os.Getenv(networkTests) == ownNetwork {
		goesAndComes(t, h, all[0].ip.String(), target)
	}
	code, said = h.typed([]string{"nothing): ", "2\n", "Close that? [y/N] ", "y\n"}, "network")
	if code != exitOK || !strings.Contains(said, "network tunnel'\" | sh -s -- ") || at() != loopback {
		t.Errorf("%d %s", code, said)
	}
	if err := reached(t.Context(), target); err == nil {
		t.Error("it is still open")
	}
	// One Ctrl-C is enough at a question.
	begun := time.Now()
	code, said = h.typed([]string{"nothing): ", "\x03"}, "network")
	if code != exitFailed || !strings.HasSuffix(said, "sessionbay: nothing was changed: interrupted\n") || time.Since(begun) > 10*time.Second {
		t.Errorf("%d %s", code, said)
	}
	if code, script := h.exit("network", "tunnel"); code != exitOK || !strings.Contains(script, "remote_port='"+port+"'") || strings.Contains(script, "='@") {
		t.Errorf("%d %s", code, script)
	}
}

// goesAndComes takes the address away from under the daemon, as a VPN that ends, and gives it back.
func goesAndComes(t *testing.T, h *home, ip, target string) {
	t.Helper()
	address := func(do string) {
		t.Helper()
		if out, err := exec.Command("ip", "address", do, ip+"/32", "dev", "lo").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	pid := func() string {
		raw, _ := os.ReadFile(filepath.Join(h.dir, "pid"))
		return string(raw)
	}
	before := pid()
	address("del")
	if code, said := h.exit("network"); code != exitOK || !strings.HasPrefix(said, waits(target)+"\n") {
		t.Errorf("%d %s", code, said)
	}
	if code, said := h.exit("login"); code != exitOK || !strings.Contains(said, waits(target)+"\n") || strings.Contains(said, target+"/login") {
		t.Errorf("%d %s", code, said)
	}
	address("add")
	if err := reached(t.Context(), target); err != nil {
		t.Errorf("it does not serve again by itself: %v", err)
	}
	if code, said := h.exit("network"); code != exitOK || !strings.HasPrefix(said, "SessionBay answers at http://"+target) {
		t.Errorf("%d %s", code, said)
	}
	if pid() != before {
		t.Error("it was started again")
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
