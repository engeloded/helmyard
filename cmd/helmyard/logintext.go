package main

import (
	"cmp"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"os/user"
	"regexp"
	"strconv"
	"strings"

	"github.com/engeloded/helmyard/internal/install"
)

const (
	remoteDocs = "https://github.com/engeloded/helmyard/blob/develop/docs/remote-access.md"
	usualSSH   = 22
	// otherPort is offered when the port of the tunnel is taken on the user's computer, and
	// thirdPort when that is Helmyard's own.
	otherPort, thirdPort = "7272", "7373"

	// noUser stands where the user's name cannot be shown.
	noUser = "USER"
	// entryName is the name that a hostEntry gives.
	entryName = "my-server"
	needsName = "An IPv6 address with a port needs a name of its own. Add this to ~/.ssh/config "

	plainRisk = "the traffic is not encrypted. Whoever can read it can take over the login,\n" +
		"and with it run programs as you. Use it only inside a VPN or a network you trust.\n"
)

// reach is how this machine is reached over SSH.
type reach struct {
	user, host string
	port       int
	// guessed says that the host is only the machine's own name, which need not lead here.
	guessed bool
}

var (
	plainUser = regexp.MustCompile(`^[0-9A-Za-z_][0-9A-Za-z_.@+-]*$`)
	plainHost = regexp.MustCompile(`^[0-9A-Za-z]([0-9A-Za-z.-]*[0-9A-Za-z])?$`)
)

// reachOf reads SSH_CONNECTION, which is the address and port of the client and then those of the
// server. What it does not tell is guessed from the machine's own name. All of it is shown as part of
// a command, so what a shell could misread is left out.
func reachOf(connection, username, hostname string) reach {
	r := reach{user: noUser, host: "THIS-MACHINE", port: usualSSH, guessed: true}
	if plainUser.MatchString(username) {
		r.user = username
	}
	if plainHost.MatchString(hostname) {
		r.host = hostname
	}
	fields := strings.Fields(connection)
	if len(fields) != 4 {
		return r
	}
	ip, err := netip.ParseAddr(fields[2])
	port, bad := strconv.ParseUint(fields[3], 10, 16)
	if err != nil || bad != nil || port == 0 {
		return r
	}
	r.port = int(port)
	if ip = ip.Unmap(); ip.Zone() == "" && ip.IsGlobalUnicast() {
		r.host, r.guessed = ip.String(), false
	}
	return r
}

func (r reach) login() string { return r.user + "@" + r.host }

// address is what "helmyard servers add" takes, "" when that needs an entry in the user's SSH setup.
func (r reach) address() string {
	if r.port == usualSSH {
		return r.login()
	}
	if strings.Contains(r.host, ":") {
		return ""
	}
	return sshURL(r.user, r.host, strconv.Itoa(r.port))
}

// sshURL is an address with a port. ssh takes no IPv6 address in one: that needs a hostEntry.
func sshURL(user, host, port string) string {
	if user != "" {
		user = strings.ReplaceAll(user, "@", "%40") + "@"
	}
	return "ssh://" + user + host + ":" + port
}

// hostEntry is what gives an address the name entryName in ~/.ssh/config. Without a user it leaves
// that to ssh.
func hostEntry(indent, user, host, port string) string {
	lines := []string{"Host " + entryName, "  HostName " + strings.ReplaceAll(host, "%", "%%"), "  Port " + port}
	if user != "" {
		lines = append(lines, "  User "+user)
	}
	return indent + strings.Join(lines, "\n"+indent) + "\n"
}

// seat is where the user is, and what the text for them depends on.
type seat struct {
	// away says that the user's browser is on another computer.
	away bool
	mac  bool
	reach
	// program is what to type here for helmyard.
	program string
}

func seatHere() seat {
	connection := os.Getenv("SSH_CONNECTION")
	screenless := goos == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
	name := ""
	if who, err := user.Current(); err == nil {
		name = who.Username
	}
	host, _ := os.Hostname() // without one the text has a word in its place
	s := seat{away: connection != "" || screenless, mac: goos == "darwin", reach: reachOf(connection, name, host), program: "helmyard"}
	if home, err := os.UserHomeDir(); err == nil {
		s.program = install.Command(home, os.Getenv("PATH"))
	}
	return s
}

// links are those of a login, by where they open.
type links struct {
	private       *url.URL // the name that opens on this machine only
	secure, plain []string // https, and http over a network
	here          []string // others that open on this machine only
}

func sorted(all []string) (out links) {
	for _, link := range all {
		at, err := url.Parse(link)
		if err != nil {
			continue
		}
		host := at.Hostname()
		ip, err := netip.ParseAddr(host)
		switch {
		case at.Scheme == "https":
			out.secure = append(out.secure, link)
		case out.private == nil && strings.HasSuffix(host, ".helmyard.localhost"):
			out.private = at
		case host == "localhost" || strings.HasSuffix(host, ".localhost") || err == nil && ip.IsLoopback():
			out.here = append(out.here, link)
		default:
			out.plain = append(out.plain, link)
		}
	}
	return out
}

func (c loginCode) text(s seat) string {
	if s.away {
		return c.textAway(s)
	}
	return c.textHere(s)
}

func (c loginCode) until() string { return c.ExpiresAt.Local().Format("15:04") }

// textHere is for a user at this machine's own screen.
func (c loginCode) textHere(s seat) string {
	var w strings.Builder
	fmt.Fprintf(&w, "Code: %s\nIt logs in one browser, once, until %s. Open one of these and press \"Log in\":\n", c.Code, c.until())
	for _, link := range c.Links {
		fmt.Fprintln(&w, " ", link)
	}
	all := sorted(c.Links)
	if len(all.plain) > 0 {
		var at []string
		for _, link := range all.plain {
			address, _, _ := strings.Cut(link, "/login")
			at = append(at, address)
		}
		fmt.Fprintf(&w, "At %s %s", strings.Join(at, " and "), plainRisk)
	}
	if s.mac && all.private != nil {
		fmt.Fprintf(&w, "Safari before macOS 26 may not find the name in this link.\n"+
			"Use Chrome or Firefox, or add this line to /etc/hosts, which every user of this Mac can read:\n  127.0.0.1 %s\n", all.private.Hostname())
	}
	return w.String()
}

// textAway is for a user whose browser is on another computer.
func (c loginCode) textAway(s seat) string {
	var w strings.Builder
	all := sorted(c.Links)
	list := func(links []string) {
		for _, link := range links {
			fmt.Fprintln(&w, " ", link)
		}
		fmt.Fprintln(&w)
	}
	if len(all.secure) > 0 {
		fmt.Fprintln(&w, "Open this on any device that reaches the address, and press \"Log in\":")
		list(all.secure)
	}
	if all.private != nil {
		switch {
		case len(all.secure) > 0:
			fmt.Fprint(&w, "Or, on your own computer, run ONE of these there, not here:\n\n")
		case len(all.plain) > 0:
			fmt.Fprint(&w, "To use Helmyard from your own computer, run ONE of these there, not here:\n\n")
		default:
			fmt.Fprint(&w, "Helmyard answers only on this machine. To use it from your own computer, run ONE of these there, not here:\n\n")
		}
		w.WriteString(s.tunnel(all.private))
		fmt.Fprintf(&w, "%s\n%s\n", s.adding(), s.about())
	}
	if len(all.here) > 0 {
		fmt.Fprintln(&w, "Your configuration also has these, which open only on this machine or through a tunnel to it:")
		list(all.here)
	}
	if len(all.plain) > 0 {
		fmt.Fprintf(&w, "This opens without a tunnel, but %s", plainRisk)
		list(all.plain)
	}
	fmt.Fprintf(&w, "The code %s works for one browser, once, until %s. For a new one, run here: %s login\n", c.Code, c.until(), s.program)
	if len(all.secure) == 0 {
		fmt.Fprintf(&w, "For a phone, or an address with HTTPS: %s\n", remoteDocs)
	}
	return w.String()
}

// tunnel is the first way: a port of the user's computer that leads here.
func (s seat) tunnel(link *url.URL) string {
	port, other, option := cmp.Or(link.Port(), "80"), otherPort, ""
	if port == other {
		other = thirdPort
	}
	if s.port != usualSSH {
		option = "-p " + strconv.Itoa(s.port) + " "
	}
	return fmt.Sprintf("1. In a browser, through an SSH tunnel:\n"+
		"     ssh %[1]s-o ExitOnForwardFailure=yes -L %[2]s:127.0.0.1:%[2]s %[3]s\n"+
		"   Leave it running, open this link in Chrome or Firefox on that computer and press \"Log in\":\n"+
		"     %[4]s\n"+
		"   If ssh says that the address is in use, write %[5]s:127.0.0.1:%[2]s there and %[5]s for %[2]s in the link.\n\n",
		option, port, s.login(), link, other)
}

// adding is the second way: the Helmyard of the user's computer.
func (s seat) adding() string {
	const ask = "2. You already use Helmyard on that computer? Add this machine to it. No login is needed here"
	if address := s.address(); address != "" {
		return ask + ":\n     helmyard servers add " + address + "\n"
	}
	return ask + ".\n   " + needsName + "on that computer:\n" + hostEntry("     ", s.user, s.host, strconv.Itoa(s.port)) +
		"   Then run there:\n     helmyard servers add " + entryName + "\n"
}

// about says where the address in the commands comes from.
func (s seat) about() string {
	replace := ""
	if s.user == noUser {
		replace = "Write your user name on this machine in place of " + noUser + ".\n"
	}
	if s.guessed {
		return replace + "Instead of " + s.login() + ", use the name or address that you give to ssh.\n"
	}
	return replace + s.login() + " is where your SSH connection came in. If you connect in another way, such as by a name or\nthrough a jump host, use that.\n"
}
