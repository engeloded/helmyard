package main

import (
	"cmp"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/install"
)

const (
	remoteDocs = "https://github.com/engeloded/sessionbay/blob/develop/docs/remote-access.md"
	usualSSH   = 22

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
	// client is the address that the user's SSH connection came from, if it is known.
	client netip.Addr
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
	if client, err := netip.ParseAddr(fields[0]); err == nil {
		r.client = client.Unmap()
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

// address is what "sessionbay servers add" takes, "" when that needs an entry in the user's SSH setup.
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
	// program is what to type here for sessionbay.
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
	s := seat{away: connection != "" || screenless, mac: goos == "darwin", reach: reachOf(connection, name, host), program: "sessionbay"}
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
		case out.private == nil && strings.HasSuffix(host, ".sessionbay.localhost"):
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
	if c.WaitsFor != "" {
		fmt.Fprintln(&w, waits(c.WaitsFor))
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

// textAway is for a user whose browser is on another computer: the way that is open now, and where the
// others are.
func (c loginCode) textAway(s seat) string {
	var w strings.Builder
	all := sorted(c.Links)
	open := append(slices.Clone(all.secure), all.plain...)
	switch {
	case len(open) > 0:
		fmt.Fprintln(&w, "Open this and press \"Log in\":")
		for _, link := range open {
			fmt.Fprintln(&w, " ", link)
		}
		if len(all.plain) > 0 {
			fmt.Fprintln(&w, "With http:// it is not encrypted: whoever can read the traffic can run programs as you. Use it only\n"+
				"on a network that you trust.")
		}
	case all.private != nil:
		address, needs := s.target()
		where := onlyHere + " "
		if c.WaitsFor != "" {
			where = waits(c.WaitsFor) + "\n"
		}
		fmt.Fprint(&w, where, needs, "On your own computer, run this and leave it running:\n  ",
			tunnelLine(address, all.private), "\n", openThere, "\n  ", all.private, "\n", s.about())
	}
	fmt.Fprintf(&w, "\n%s\nOther ways, such as your network, a VPN or a tunnel that stays: %s %s\n", c.validity(s), s.program, networkCommandName)
	return w.String()
}

func (c loginCode) validity(s seat) string {
	return fmt.Sprintf("The code %s works for one browser, once, until %s. For a new one, run here: %s login", c.Code, c.until(), s.program)
}

const openThere = "Then open this there in Chrome or Firefox and press \"Log in\":"

// target is what ssh is given for this machine, and what has to be done before, if anything.
func (s seat) target() (address, needs string) {
	if address := s.address(); address != "" {
		return address, ""
	}
	return entryName, needsName + "on your own computer:\n" + hostEntry("  ", s.user, s.host, strconv.Itoa(s.port))
}

// tunnelLine leads a port of the user's computer here, while it runs.
func tunnelLine(address string, link *url.URL) string {
	port := cmp.Or(link.Port(), "80")
	return "ssh -N -o ExitOnForwardFailure=yes -L " + port + ":127.0.0.1:" + port + " " + address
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
	return replace + "If you connect in another way than to " + s.login() + ", such as by a name, use that.\n"
}
