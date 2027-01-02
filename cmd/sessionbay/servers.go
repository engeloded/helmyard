package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/servers"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	addressForms = "ADDRESS is what you would give to ssh: my-server, me@my-server, or ssh://me@my-server:2222 for another port."
	installLine  = "curl -fsSL https://github.com/engeloded/sessionbay/releases/latest/download/install.sh | sh"
	// askHooksWithin bounds what the list of servers waits for them.
	askHooksWithin = 5 * time.Second
)

var (
	// withPort is a host with a port, as ssh does not take it. An IPv6 address alone has more colons.
	withPort = regexp.MustCompile(`^(?:([0-9A-Za-z_][0-9A-Za-z_.@+-]*)@)?([0-9A-Za-z_][0-9A-Za-z_.-]*):([0-9]{1,5})$`)
	// inBrackets is an IPv6 address as it is written elsewhere, also with a port. ssh takes no brackets.
	inBrackets = regexp.MustCompile(`^(ssh://)?(?:([0-9A-Za-z_][0-9A-Za-z_.@%+-]*)@)?\[([0-9A-Fa-f:.]+(?:%[0-9A-Za-z_.-]+)?)\](?::([0-9]{1,5}))?$`)
)

// asSSHTakesIt says how to write an address that ssh would misread, "" for any other.
func asSSHTakesIt(address string) string {
	const write = "ssh does not take a port that way. Write: sessionbay servers add "
	if parts := withPort.FindStringSubmatch(address); parts != nil {
		return write + sshURL(parts[1], parts[2], parts[3])
	}
	parts := inBrackets.FindStringSubmatch(address)
	if parts == nil {
		return ""
	}
	user, host, port := parts[2], parts[3], parts[4]
	if plain, err := url.PathUnescape(user); parts[1] != "" && err == nil && plainUser.MatchString(plain) {
		user = plain
	}
	if port == "" || port == strconv.Itoa(usualSSH) {
		if user != "" {
			host = user + "@" + host
		}
		return "ssh takes no brackets. Write: sessionbay servers add " + host
	}
	return needsName + "on this computer:\n" + hostEntry("  ", user, host, port) + "Then run: sessionbay servers add " + entryName
}

// errUnchanged ends an add to which the user did not agree.
var errUnchanged = errors.New("nothing was changed")

type serverList struct {
	Self  peer.Hello       `json:"self"`
	Items []servers.Status `json:"items"`
}

func (l serverList) named(name string) (servers.Status, bool) {
	for _, one := range l.Items {
		if strings.EqualFold(one.Name, name) || one.Key == name {
			return one, true
		}
	}
	return servers.Status{}, false
}

func serversCommand() func([]string, io.Writer, io.Writer) int {
	var name *string
	var useMine *bool
	return sessionCommand("servers", func(f *flag.FlagSet) {
		name = f.String("name", "", "what to call it here; by default what it calls itself")
		useMine = f.Bool("use-my-ssh", false, "make no key, and use your own SSH setup")
	}, func(c *call) error {
		if len(c.tail) > 0 {
			return errUsage
		}
		switch {
		case len(c.args) == 0, len(c.args) == 1 && c.args[0] == "list":
			return c.listServers()
		case len(c.args) == 2 && c.args[0] == "add":
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return (&adding{ctx: ctx, out: c.stdout, address: c.args[1], name: *name, useMine: *useMine}).run()
		case len(c.args) == 2 && c.args[0] == "remove":
			return c.removeServer(c.args[1])
		}
		return errUsage
	})
}

func (c *call) listServers() error {
	var got serverList
	if err := c.do("GET", "/api/servers", nil, &got); err != nil {
		return err
	}
	if len(got.Items) == 0 {
		fmt.Fprintln(c.stdout, "No servers. Add one with: sessionbay servers add ADDRESS\n"+addressForms)
		return nil
	}
	table := tabwriter.NewWriter(c.stdout, 0, 8, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tADDRESS\tSTATE\tLAST SEEN\t")
	for _, one := range got.Items {
		seen, problem := "now", one.Problem
		if one.State != servers.Online {
			seen = "never"
			if one.SeenAt != nil {
				seen = one.SeenAt.Local().Format("2006-01-02 15:04")
			}
		}
		switch one.Update {
		case "there":
			problem = "SessionBay there is older: update it"
		case "here":
			problem = "SessionBay here is older: update it"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", one.Name, one.Address, one.State, seen, problem)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	for i, missing := range missingNow(got.Items) {
		if text := hookAdvice(got.Items[i].Name, got.Items[i].Address, missing); text != "" {
			fmt.Fprint(c.stdout, "\n", text)
		}
	}
	return nil
}

// missingNow asks the servers that are online which hooks they lack: they may have been installed since
// the connection was made. One that does not answer soon keeps what it said then.
func missingNow(all []servers.Status) [][]string {
	ctx, cancel := context.WithTimeout(context.Background(), askHooksWithin)
	defer cancel()
	out := make([][]string, len(all))
	daemon, err := toDaemon()
	var asking sync.WaitGroup
	for i, one := range all {
		if one.State != servers.Online || one.MissingHooks == nil {
			continue
		}
		out[i] = one.MissingHooks
		if err != nil {
			continue
		}
		asking.Go(func() {
			var now struct {
				MissingHooks []string `json:"missing_hooks"`
			}
			if get(ctx, daemon, "/api/servers/"+url.PathEscape(one.Key)+"/api/healthz", &now) == nil && now.MissingHooks != nil {
				out[i] = peer.AgentNames(now.MissingHooks)
			}
		})
	}
	asking.Wait()
	return out
}

// onServer runs SessionBay on another machine, whatever the login shell there is. It finds the program as
// the connection does: where an install puts it, or else in the PATH. "sessionbay hooks" itself asks for
// what a profile sets.
func onServer(address, what string) string {
	return "  ssh -t " + address + " " + onServerLine(what) + "\n"
}

func onServerLine(what string) string {
	return `"sh -c 'PATH=~/.local/bin:\$PATH sessionbay ` + what + `'"`
}

// hookAdvice says what a server without hooks cannot do and how to install them, "" when none lacks.
func hookAdvice(name, address string, missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	var agents []string
	for _, one := range missing {
		agents = append(agents, map[string]string{"claude": "Claude Code", "codex": "Codex"}[one])
	}
	text := fmt.Sprintf("Sessions of %[1]s on %[2]s cannot say \"needs you\" yet: SessionBay's hooks are not installed there.\n"+
		"To install them, run this here, on this computer:\n", strings.Join(agents, " and "), name) + onServer(address, "hooks install")
	if slices.Contains(missing, "codex") {
		text += "Codex also has to approve them:\n" + onServer(address, "hooks approve")
	}
	return text
}

func (c *call) removeServer(name string) error {
	var all serverList
	if _, err := c.ask("GET", "/api/servers", nil, &all); err != nil {
		return err
	}
	one, ok := all.named(name)
	if !ok {
		return fmt.Errorf("there is no server %q", name)
	}
	var got struct {
		Left bool `json:"left"`
	}
	if err := c.do("DELETE", "/api/servers/"+url.PathEscape(one.Key), nil, &got); err != nil {
		return err
	}
	if one.OwnSSH {
		fmt.Fprintf(c.stdout, "%s was removed. It used your own SSH setup, which stays as it is. Its sessions keep running.\n", one.Name)
		return nil
	}
	fmt.Fprintf(c.stdout, "%s was removed, and its key here deleted. Its sessions keep running.\n", one.Name)
	if !got.Left {
		fmt.Fprintf(c.stdout, "It could not be told. The line in ~/.ssh/authorized_keys there is of no use without the key, and this removes it, run there:\n  sessionbay peers remove %s\n",
			peerName(all.Self.Name))
	}
	return nil
}

// adding is one "sessionbay servers add".
type adding struct {
	ctx           context.Context
	out           io.Writer
	address, name string
	useMine       bool

	self    peer.Hello
	key, id string
	pair    servers.Pair
	program string // ssh
	dataDir string
}

func (a *adding) run() error {
	if better := asSSHTakesIt(a.address); better != "" {
		return errors.New(better)
	}
	if !servers.ValidAddress(a.address) {
		return fmt.Errorf("%q is no address for SSH: give what you would give to ssh, such as my-server or me@my-server", a.address)
	}
	if !a.useMine && !isTerminal(os.Stdin.Fd()) {
		return errors.New("this asks before it changes anything on the other machine, so run it in a terminal")
	}
	var known serverList
	if _, err := (&call{}).ask("GET", "/api/servers", nil, &known); err != nil {
		return err
	}
	var err error
	if a.dataDir, err = appdir.DataDir(); err != nil {
		return err
	}
	if a.program, err = exec.LookPath("ssh"); err != nil {
		return errors.New("the program ssh is not found")
	}
	a.self, a.key, a.id = known.Self, servers.NewKey(), servers.NewPeerID()
	if !a.useMine {
		if a.pair, err = servers.NewPair(); err != nil {
			return err
		}
	}
	fmt.Fprintf(a.out, "Asking %s over SSH. Nothing is changed yet.\n", a.address)
	offer, err := servers.Ask(a.program, a.address, a.out, a.id, peerName(a.self.Name), a.pair.Public)
	if err != nil {
		var problem *servers.Problem
		if errors.As(err, &problem) && problem.Reason == servers.ReasonNotInstalled {
			return fmt.Errorf("%w. To install it, run this on %s, then try again here:\n  %s", err, a.address, installLine)
		}
		return err
	}
	defer offer.Close()
	if err := a.fits(offer.Hello, known); err != nil {
		return err
	}
	if err := a.agree(offer); err != nil {
		return err
	}
	return a.connect(offer)
}

// fits refuses a server that is no use to add, before the user is asked anything.
func (a *adding) fits(there peer.Hello, known serverList) error {
	a.name = cmp.Or(a.name, there.Name, a.address)
	switch {
	case there.ServerID == a.self.ServerID:
		return errors.New("that is this SessionBay itself")
	case there.Level < peer.APILevel:
		return errors.New("SessionBay there is too old for this one. Update it there, then try again: sessionbay update")
	case there.Level > peer.APILevel:
		return errors.New("SessionBay here is too old for that one. Update it here, then try again: sessionbay update")
	case a.name != peer.Plain(a.name, 60):
		return errors.New("the name has to be one line of up to 60 characters")
	}
	if one, taken := known.named(a.name); taken {
		return fmt.Errorf("there is a server %q already (%s). Choose another name with --name, or remove that one first", one.Name, one.Address)
	}
	return nil
}

// agree shows what would be changed, where, and how to take it back. Only a yes goes on.
func (a *adding) agree(offer *servers.Offer) error {
	const means = "What it means: this SessionBay can use the SessionBay on %s. It can start sessions there and type into\n" +
		"them, so it can run programs as you. Whoever is logged in to this SessionBay can do that too, and the text of\n" +
		"those sessions passes through this machine.\n"
	if a.useMine {
		fmt.Fprintf(a.out, "\nNothing is changed on %s: your own SSH setup is used.\n\n"+means+"\nTo take it back: sessionbay servers remove %s\n\n", a.address, a.address, quoted(a.name))
		return nil
	}
	file := offer.File
	if offer.NewFile {
		file += "   (it is not there yet and will be made)"
	}
	fmt.Fprintf(a.out, `
To connect, SessionBay needs to change one file on %s:

  File:  %s
  Adds:  %s

`+means+`The key opens no shell of its own, no terminal and no port forwarding: it only starts "sessionbay bridge".
The private key stays on this machine, in
  %s

To take it back, any one of these:
  sessionbay servers remove %s   on this machine
  sessionbay peers remove %s   on %s
  or delete that line from the file by hand

`, a.address, file, offer.Line, a.address, servers.KeyFolder(a.dataDir, a.key), quoted(a.name), peerName(a.self.Name), a.address)
	fmt.Fprint(a.out, "Change it? [y/N] ")
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n') // no answer is a no
		answer <- strings.ToLower(strings.TrimSpace(line))
	}()
	select {
	case <-a.ctx.Done():
		fmt.Fprintln(a.out)
	case said := <-answer:
		if said == "y" || said == "yes" {
			return nil
		}
	}
	return errUnchanged
}

// connect has the line written, tries the key and hands the server to the daemon. What fails on the
// way is undone: here by itself, and there when the offer is closed without a Keep.
func (a *adding) connect(offer *servers.Offer) (err error) {
	through := servers.SSH{Program: a.program, Address: a.address}
	credential := store.CredentialUserSSH
	if !a.useMine {
		credential = store.CredentialOwnKey
		if err := a.pair.Save(a.dataDir, a.key); err != nil {
			return err
		}
		defer func() {
			if err != nil {
				err = errors.Join(err, servers.Forget(a.dataDir, a.key))
			}
		}()
		if err := offer.Write(); err != nil {
			return err
		}
		through.KeyFile = servers.KeyFile(a.dataDir, a.key)
	}
	fmt.Fprintln(a.out, "Trying the connection.")
	link, err := servers.Connect(a.ctx, through)
	if err != nil {
		var problem *servers.Problem
		if errors.As(err, &problem) && problem.Reason == servers.ReasonKeyRefused && !a.useMine {
			err = fmt.Errorf("SSH on %s does not take the new key. It may read its keys from another place, or allow no new ones. "+
				"If ssh %s works without typing anything, try --use-my-ssh", a.address, a.address)
		}
		return fmt.Errorf("%w\n%s", err, a.undo(offer))
	}
	same := link.Hello.ServerID == offer.Hello.ServerID
	_ = link.Close() // the daemon makes its own
	if !same {
		return fmt.Errorf("another SessionBay answered than the one that was asked\n%s", a.undo(offer))
	}
	row := map[string]string{"key": a.key, "server_id": offer.Hello.ServerID, "name": a.name, "address": a.address, "credential": credential}
	if _, err := ask("POST", "/api/servers", row); err != nil {
		return fmt.Errorf("%w\n%s", err, a.undo(offer))
	}
	if !a.useMine {
		if err := offer.Keep(); err != nil {
			// The server is told to forget the key when the link just made is still there, else its line is
			// already gone.
			_, removed := ask("DELETE", "/api/servers/"+a.key, nil)
			return errors.Join(err, removed)
		}
	}
	fmt.Fprintf(a.out, "%s is connected.\n", a.name)
	if !offer.Hello.Alerts {
		fmt.Fprintln(a.out, "Its alerts are off, so you will not hear of its questions here. Turn on alerts.browser in its configuration.")
	}
	if text := hookAdvice(a.name, a.address, offer.Hello.MissingHooks); text != "" {
		fmt.Fprint(a.out, "\n", text)
	}
	return nil
}

// undo has the line taken out again, and says so only when it is certain.
func (a *adding) undo(offer *servers.Offer) string {
	if a.useMine {
		return "The server was not added."
	}
	if err := offer.Undo(); err != nil {
		return "The server was not added. Whether the line is out of the file again is not known: look at " + offer.File + " on " + a.address +
			" for one that ends with \"" + a.id + " " + peerName(a.self.Name) + "\". Its key is deleted here, so it is of no use to anybody."
	}
	return "The server was not added, and the line is out of the file again."
}

var notInPeerName = regexp.MustCompile(`[^0-9A-Za-z._-]+`)

// peerName is what the other machine calls this one.
func peerName(name string) string {
	name = strings.Trim(notInPeerName.ReplaceAllString(name, "-"), "-")
	return cmp.Or(name[:min(len(name), 60)], "sessionbay")
}

// quoted is a name as the user has to type it in a shell.
func quoted(name string) string {
	if !notInPeerName.MatchString(name) {
		return name
	}
	return "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
}

// peersCommand is about the other direction: who may use this SessionBay.
func peersCommand() func([]string, io.Writer, io.Writer) int {
	return sessionCommand("peers", nil, func(c *call) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		file := authkeys.Path(home)
		switch {
		case len(c.tail) > 0:
			return errUsage
		case len(c.args) == 0, len(c.args) == 1 && c.args[0] == "list":
			return c.listPeers(file)
		case len(c.args) == 1 && c.args[0] == "accept":
			return acceptPeer(file, c.stdout)
		case len(c.args) == 2 && c.args[0] == "remove":
			return c.removePeer(file, c.args[1])
		}
		return errUsage
	})
}

func (c *call) listPeers(file string) error {
	all, err := authkeys.List(file)
	if err != nil {
		return err
	}
	var now struct {
		Connected []string `json:"connected"`
		OwnSSH    int      `json:"own_ssh"`
	}
	if _, err := c.ask("GET", "/api/peers", nil, &now); err != nil && !errors.Is(err, client.ErrNoDaemon) {
		return err
	}
	if n := now.OwnSSH; n > 0 {
		word := "connections"
		if n == 1 {
			word = "connection"
		}
		defer fmt.Fprintf(c.stdout, "\n%d %s through an SSH login of your own (--use-my-ssh). SessionBay has no key here to remove for that:\n"+
			"end it with sessionbay servers remove on the other machine, or take that login's own key away.\n", n, word)
	}
	if len(all) == 0 {
		fmt.Fprintln(c.stdout, "No other SessionBay has a key for this one.")
		return nil
	}
	table := tabwriter.NewWriter(c.stdout, 0, 8, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tID\tCONNECTED")
	for _, one := range all {
		connected := "no"
		for _, id := range now.Connected {
			if id == one.ID {
				connected = "yes"
			}
		}
		fmt.Fprintf(table, "%s\t%s\t%s\n", one.Name, one.ID, connected)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	for _, one := range all {
		if one.Login {
			fmt.Fprintf(c.stdout, "\nWarning: the line of %s in %s forces no command of SessionBay: %s.\n"+
				"Its key can log in here, and it may be your own login. Look at the line first. To remove it all the same:\n  sessionbay peers remove %s\n", one.Name, file, one.Problem, one.ID)
		} else if one.Problem != "" {
			fmt.Fprintf(c.stdout, "\nWarning: the line of %s in %s is not as SessionBay made it: %s.\n"+
				"Its bridge is refused, but SSH may still let its key in for something else. To remove it:\n  sessionbay peers remove %s\n", one.Name, file, one.Problem, one.ID)
		}
	}
	return nil
}

func (c *call) removePeer(file, name string) error {
	all, err := authkeys.List(file)
	if err != nil {
		return err
	}
	var found []authkeys.Entry
	for _, one := range all {
		// An id that is there twice is still one: all its lines go together.
		if (one.Name == name || one.ID == name) && !slices.ContainsFunc(found, func(e authkeys.Entry) bool { return e.ID == one.ID }) {
			found = append(found, one)
		}
	}
	switch {
	case len(found) == 0:
		return fmt.Errorf("no other SessionBay is called %q here: see sessionbay peers", name)
	case len(found) > 1:
		return fmt.Errorf("more than one is called %q: give the id that sessionbay peers shows", name)
	}
	id := found[0].ID
	isLogin := slices.ContainsFunc(all, func(e authkeys.Entry) bool { return e.ID == id && e.Login })
	if isLogin && name != id {
		return fmt.Errorf("nothing was removed: a line of %s in %s forces no command of SessionBay, so its key can log in here, and it may be your own login. "+
			"Look at the line first. To remove it all the same: sessionbay peers remove %s", name, file, id)
	}
	if err := authkeys.Remove(file, id); err != nil {
		return err
	}
	if _, err := ask("DELETE", "/api/peers/"+found[0].ID, nil); err != nil && !errors.Is(err, client.ErrNoDaemon) {
		return fmt.Errorf("its key is removed, but a connection that is open could not be ended: %w", err)
	}
	if isLogin {
		fmt.Fprintf(c.stdout, "A login key was removed from %s: that of %s (%s). Whoever logged in here with it needs another one now.\n", file, found[0].Name, id)
	}
	fmt.Fprintf(c.stdout, "%s can no longer use this SessionBay. Your sessions keep running.\n", found[0].Name)
	return nil
}

// acceptPeer is the other end of "sessionbay servers add", which starts it here over SSH.
func acceptPeer(file string, out io.Writer) error {
	if isTerminal(os.Stdin.Fd()) {
		return errUsage
	}
	// The hub can be gone at any moment. Then the line has to be taken out again, and not this program
	// ended by the first word that nobody reads.
	signal.Ignore(syscall.SIGPIPE, syscall.SIGHUP)
	program, err := os.Executable()
	if err != nil {
		return err
	}
	return servers.Acceptor{File: file, Program: program, Hello: func() (peer.Hello, error) {
		var got serverList
		_, err := (&call{}).ask("GET", "/api/servers", nil, &got)
		return got.Self, err
	}}.Accept(os.Stdin, out)
}
