package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/servers"
)

func TestWhereAnSSHConnectionCameIn(t *testing.T) {
	const tunnelTo, add = "me@10.8.0.20", "me@10.8.0.20"
	for connection, want := range map[string]struct {
		login, address string
		guessed        bool
	}{
		"10.0.0.2 5000 10.8.0.20 22":               {tunnelTo, add, false},
		"10.0.0.2 5000 10.8.0.20 2222":             {tunnelTo, "ssh://me@10.8.0.20:2222", false},
		"fd00::2 5000 fd00::1 22":                  {"me@fd00::1", "me@fd00::1", false},
		"fd00::2 5000 fd00::1 2222":                {"me@fd00::1", "", false},
		"::ffff:10.0.0.2 5000 ::ffff:10.8.0.20 22": {tunnelTo, add, false},
		"127.0.0.1 5000 127.0.0.1 22":              {"me@box", "me@box", true},
		"127.0.0.1 5000 127.0.0.1 2222":            {"me@box", "ssh://me@box:2222", true},
		"::1 5000 ::1 22":                          {"me@box", "me@box", true},
		"fe80::2%eth0 5000 fe80::1%eth0 22":        {"me@box", "me@box", true},
		"fd00::2 5000 fd00::1%$(id) 22":            {"me@box", "me@box", true},
		"0.0.0.0 1 0.0.0.0 22":                     {"me@box", "me@box", true},
		"":                                         {"me@box", "me@box", true},
		"garbage":                                  {"me@box", "me@box", true},
		"10.0.0.2 5000 10.8.0.20":                  {"me@box", "me@box", true},
		"10.0.0.2 5000 10.8.0.20 22 more":          {"me@box", "me@box", true},
		"10.0.0.2 5000 10.8.0.20 0":                {"me@box", "me@box", true},
		"10.0.0.2 5000 10.8.0.20 65536":            {"me@box", "me@box", true},
		"10.0.0.2 5000 10.8.0.20 22;id":            {"me@box", "me@box", true},
		"10.0.0.2 5000 $(id);`id` 22":              {"me@box", "me@box", true},
		"10.0.0.2 5000 10.8.0.20;id 22":            {"me@box", "me@box", true},
	} {
		got := reachOf(connection, "me", "box")
		if got.login() != want.login || got.address() != want.address || got.guessed != want.guessed {
			t.Errorf("%q: %s, %s, guessed %v", connection, got.login(), got.address(), got.guessed)
		}
		if got.address() != "" && !servers.ValidAddress(got.address()) {
			t.Errorf("%q: servers add would refuse %s", connection, got.address())
		}
	}
	for _, c := range []struct{ user, host, login, address string }{
		{"me@corp.example", "box.example", "me@corp.example@box.example", "ssh://me%40corp.example@box.example:2222"},
		{`CORP\me`, "a b", "USER@THIS-MACHINE", "ssh://USER@THIS-MACHINE:2222"},
		{"-oProxyCommand=x", "$(id)", "USER@THIS-MACHINE", "ssh://USER@THIS-MACHINE:2222"},
		{"", "", "USER@THIS-MACHINE", "ssh://USER@THIS-MACHINE:2222"},
	} {
		got := reachOf("::1 1 ::1 2222", c.user, c.host)
		if got.login() != c.login || got.address() != c.address || !servers.ValidAddress(got.address()) || !servers.ValidAddress(got.login()) {
			t.Errorf("%+v: %s %s", c, got.login(), got.address())
		}
	}
}

const (
	privateLink = "http://ab12.sessionbay.localhost:7171/login#code=ABCD"
	secureLink  = "https://sessionbay.example.com/login#code=ABCD"
	plainLink   = "http://10.8.0.20:7171/login#code=ABCD"
)

func codeWith(links ...string) loginCode {
	return loginCode{Code: "ABCD", ExpiresAt: time.Date(2030, 1, 2, 9, 14, 0, 0, time.Local), Links: links}
}

func TestTheWholeTextOfALogin(t *testing.T) {
	away := seat{away: true, reach: reachOf("10.8.0.9 5000 10.8.0.20 22", "me", "box"), program: "sessionbay"}
	unknown := away
	unknown.reach, unknown.program = reachOf("::1 1 ::1 2222", "me", "box"), "~/.local/bin/sessionbay"
	const end = `
The code ABCD works for one browser, once, until 09:14. For a new one, run here: sessionbay login
Other ways, such as your network, a VPN or a tunnel that stays: sessionbay network
`
	const risk = `With http:// it is not encrypted: whoever can read the traffic can run programs as you. Use it only
on a network that you trust.
`
	for name, c := range map[string]struct {
		seat  seat
		links []string
		want  string
	}{
		"over SSH": {away, []string{privateLink, "http://localhost:9000/login#code=ABCD"}, onLoopback},
		"a guessed address and another port": {unknown, []string{"http://ab12.sessionbay.localhost:7272/login#code=ABCD"}, `SessionBay answers only on this machine. On your own computer, run this and leave it running:
  ssh -N -o ExitOnForwardFailure=yes -L 7272:127.0.0.1:7272 ssh://me@box:2222
Then open this there in Chrome or Firefox and press "Log in":
  http://ab12.sessionbay.localhost:7272/login#code=ABCD
Instead of me@box, use the name or address that you give to ssh.
` + strings.ReplaceAll(end, "sessionbay ", "~/.local/bin/sessionbay ")},
		"with HTTPS":     {away, []string{privateLink, secureLink}, "Open this and press \"Log in\":\n  " + secureLink + "\n" + end},
		"on the network": {away, []string{privateLink, plainLink}, "Open this and press \"Log in\":\n  " + plainLink + "\n" + risk + end},
		"with both":      {away, []string{privateLink, plainLink, secureLink}, "Open this and press \"Log in\":\n  " + secureLink + "\n  " + plainLink + "\n" + risk + end},
		"at a desk": {seat{program: "sessionbay"}, []string{privateLink, secureLink}, `Code: ABCD
It logs in one browser, once, until 09:14. Open one of these and press "Log in":
  http://ab12.sessionbay.localhost:7171/login#code=ABCD
  https://sessionbay.example.com/login#code=ABCD
`},
		"at a desk, on the network": {seat{program: "sessionbay"}, []string{privateLink, plainLink}, `Code: ABCD
It logs in one browser, once, until 09:14. Open one of these and press "Log in":
  http://ab12.sessionbay.localhost:7171/login#code=ABCD
  http://10.8.0.20:7171/login#code=ABCD
At http://10.8.0.20:7171 the traffic is not encrypted. Whoever can read it can take over the login,
and with it run programs as you. Use it only inside a VPN or a network you trust.
`},
	} {
		if got := codeWith(c.links...).text(c.seat); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, c.want)
		}
	}
	v6 := away
	v6.reach = reachOf("fd00::2 1 fd00::1 2222", "me", "box")
	const entry = `An IPv6 address with a port needs a name of its own. Add this to ~/.ssh/config on your own computer:
  Host my-server
    HostName fd00::1
    Port 2222
    User me
On your own computer, run this and leave it running:
  ssh -N -o ExitOnForwardFailure=yes -L 7171:127.0.0.1:7171 my-server
`
	if got := codeWith(privateLink).text(v6); !strings.Contains(got, entry) {
		t.Errorf("%s", got)
	}
	if got := v6.fromAnother(); !strings.Contains(got, "    Port 2222\n") || !strings.Contains(got, "\n  sessionbay servers add my-server\n") {
		t.Errorf("%s", got)
	}
	const replace = "Write your user name on this machine in place of USER.\n"
	for _, connection := range []string{"10.8.0.9 1 10.8.0.20 22", "fd00::2 1 fd00::1 2222", ""} {
		nameless := away
		nameless.reach = reachOf(connection, "a b", "box")
		if got := codeWith(privateLink).text(nameless); !strings.Contains(got, replace) || !strings.Contains(nameless.fromAnother(), replace) {
			t.Errorf("%s: %s", connection, got)
		}
	}
	if got := codeWith(privateLink).text(away); strings.Contains(got, "in place of") {
		t.Errorf("%s", got)
	}
}

// The real ssh reads what is printed as it is meant. With -G it connects to nothing.
func TestSSHTakesWhatIsPrinted(t *testing.T) {
	asks := func(config string, args ...string) string {
		t.Helper()
		file := filepath.Join(t.TempDir(), "config")
		if err := os.WriteFile(file, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("ssh", append([]string{"-G", "-F", file}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v %s", args, err, out)
		}
		found := map[string]string{}
		for line := range strings.Lines(string(out)) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
			found[key] = value
		}
		return found["user"] + " " + found["hostname"] + " " + found["port"]
	}
	for _, host := range []string{"10.8.0.20", "fd00::1"} {
		for _, user := range []string{"me", "me@corp"} {
			for _, port := range []string{"22", "2222"} {
				r := reachOf("::2 1 "+host+" "+port, user, "box")
				want := user + " " + host + " " + port
				if got := asks("", "-p", port, r.login()); got != want {
					t.Errorf("the tunnel: %s, not %s", got, want)
				}
				if address := r.address(); address == "" {
					if got := asks(hostEntry("     ", r.user, r.host, port), entryName); got != want {
						t.Errorf("the entry: %s, not %s", got, want)
					}
				} else if got := asks("", address); got != want {
					t.Errorf("%s: %s, not %s", address, got, want)
				}
			}
		}
	}
	// ssh has the system read the address. That of macOS leaves out the name of an interface that is not
	// there, so this is one that every machine of the system has.
	link := "fe80::1%" + map[bool]string{true: "lo0", false: "lo"}[hostOS == "darwin"]
	if got, want := asks(hostEntry("", "me", link, "2222"), entryName), "me "+link+" 2222"; got != want {
		t.Errorf("%s, not %s", got, want)
	}
	if got := asks(hostEntry("", "", "fd00::1", "2222"), entryName); !strings.HasSuffix(got, " fd00::1 2222") {
		t.Error(got)
	}
}

func TestWhoIsAtAnotherComputer(t *testing.T) {
	defer func(was string) { goos = was }(goos)
	for name, c := range map[string]struct {
		system, ssh, display, wayland string
		want                          bool
	}{
		"over SSH": {"linux", "10.0.0.2 5000 10.0.0.1 22", ":0", "", true}, "no screen": {"linux", "", "", "", true},
		"X": {"linux", "", ":0", "", false}, "Wayland": {"linux", "", "", "wayland-0", false},
		"a Mac": {"darwin", "", "", "", false}, "a Mac over SSH": {"darwin", "10.0.0.2 5000 10.0.0.1 22", "", "", true},
	} {
		t.Setenv("SSH_CONNECTION", c.ssh)
		t.Setenv("DISPLAY", c.display)
		t.Setenv("WAYLAND_DISPLAY", c.wayland)
		goos = c.system
		if got := seatHere(); got.away != c.want || got.mac != (c.system == "darwin") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
