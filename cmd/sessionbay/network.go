package main

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/install"
)

const (
	// networkCommandName is the command that asks how the user opens SessionBay, and tunnelName what gives
	// the script for a tunnel that stays.
	networkCommandName = "network"
	tunnelName         = "tunnel"

	// comesBack bounds the wait for the daemon after a restart, and isReached that for its new address.
	comesBack = 60 * time.Second
	isReached = 10 * time.Second
	lookEvery = 200 * time.Millisecond
	// isBack bounds the way back, which goes on after a Ctrl-C.
	isBack = 2 * time.Minute
	// isSaved bounds a request that changes something, which a Ctrl-C does not cut off either.
	isSaved = 30 * time.Second
)

// opening is one run of the question how the user opens SessionBay.
type opening struct {
	ctx context.Context
	out io.Writer
	// line reads an answer in lower case; nil means that there is nobody to ask.
	line func() (string, error)
	seat seat
	home string
	// daemon finds the running one, whose token is new after each start.
	daemon func() (install.API, error)
	// restart has the service manager start a daemon that may be down.
	restart func(context.Context) error
	// failed says why the service ended instead of starting, "" while that is not certain.
	failed func(context.Context) string
	// setupOpen records that the setup in the browser is still to come.
	setupOpen func() error
	own       func() ([]ownAddress, error)
	// answers is nil when SessionBay is reached at the address.
	answers              func(ctx context.Context, address string) error
	comesBack, isReached time.Duration
}

func networkCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == tunnelName {
		return tunnelCommand(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet(networkCommandName, flag.ContinueOnError)
	listen, public := flags.String("listen", "", ""), flags.Bool("public", false, "")
	return installer(flags, args, stdout, stderr, func(ctx context.Context, h *install.Host) error {
		o := openingOn(ctx, h, stdout)
		if *listen != "" {
			return o.at(*listen, *public)
		}
		if *public {
			return errPublicAlone
		}
		return o.ask()
	})
}

var errPublicAlone = errors.New("--public goes with --listen ADDRESS")

func openingOn(ctx context.Context, h *install.Host, stdout io.Writer) *opening {
	o := &opening{
		ctx: ctx, out: stdout, seat: seatHere(), home: h.Home, restart: h.RestartDaemon, failed: h.DaemonFailed, own: ownAddresses, answers: reached,
		comesBack: comesBack, isReached: isReached,
		daemon: func() (install.API, error) {
			dataDir, err := install.DataDir(h.Home, h.Env)
			if err != nil {
				return nil, err
			}
			return client.Open(dataDir)
		},
		setupOpen: func() error {
			dataDir, err := install.DataDir(h.Home, h.Env)
			if err != nil {
				return err
			}
			return appdir.WriteSetupOpen(dataDir, time.Now())
		},
	}
	if h.Terminal {
		o.line = func() (string, error) {
			line, err := h.Line()
			if ctx.Err() != nil {
				err = fmt.Errorf("nothing was changed: %w", errInterrupted)
			}
			return line, err
		}
	}
	return o
}

func (o *opening) say(format string, args ...any) { fmt.Fprintf(o.out, format+"\n", args...) }

func (o *opening) do(method, path string, in, into any) error {
	daemon, err := o.daemon()
	if err != nil {
		return err
	}
	raw, err := daemon.Do(o.ctx, method, path, in)
	if err != nil || into == nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// listening is where the daemon answers now.
type listening struct {
	Address string `json:"address"`
	By      string `json:"by"`
	// WaitsFor is Address while this machine does not have it, else "".
	WaitsFor string `json:"waits_for"`
	// isNew says that the user's first setup in the browser is still to come.
	isNew bool
}

func (l listening) parts() (netip.Addr, string) {
	host, port, _ := net.SplitHostPort(l.Address)
	ip, _ := netip.ParseAddr(host)
	return ip, port
}

func (o *opening) now() (listening, error) {
	var got struct {
		Listen  listening `json:"listen"`
		Pending bool      `json:"pending"`
	}
	err := o.do(http.MethodGet, "/api/setup", nil, &got)
	got.Listen.isNew = got.Pending
	return got.Listen, err
}

func (l listening) isOpen() bool {
	ip, _ := l.parts()
	return ip.IsValid() && !ip.IsLoopback()
}

func (l listening) text() string {
	ip, port := l.parts()
	switch {
	case l.WaitsFor != "":
		return waits(l.WaitsFor)
	case !l.isOpen():
		return onlyHere
	case ip.IsUnspecified():
		return "SessionBay answers at every address of this machine, port " + port + ", over plain HTTP."
	}
	return "SessionBay answers at " + webAddress(l.Address) + ", over plain HTTP, and on this machine."
}

const onlyHere = "SessionBay answers only on this machine."

// waits is for an address that is to be served and that this machine does not have.
func waits(address string) string {
	return "SessionBay waits for " + webAddress(address) + ", an address that this machine does not have now\n" +
		"(a VPN that is not up?), and will answer there once the address is there. Until then it is reached directly\nonly from this machine."
}

func webAddress(address string) string { return "http://" + address }

const question = `
How will you open SessionBay?
  1. Directly, over your network or VPN
  2. Through SSH only. Nothing is opened to the network
  3. From a SessionBay you already use on another computer
`

// ask shows how it is and changes what the user chooses. Without an answer nothing changes.
func (o *opening) ask() error {
	now, err := o.now()
	if err != nil {
		return err
	}
	o.say("%s", now.text())
	file, err := o.file()
	if err != nil {
		return err
	}
	later := file.later(now)
	if later != "" {
		o.say("After its next start it answers at %s too: that is saved in the configuration.", webAddress(later))
	}
	if o.line == nil {
		o.say("\nTo open it at one address of this machine, over plain HTTP:  %[1]s %[2]s --listen ADDRESS\n"+
			"To have it answer on this machine only:                       %[1]s %[2]s --listen 127.0.0.1\n"+
			"In a terminal, %[1]s %[2]s asks and explains.", o.seat.program, networkCommandName)
		return nil
	}
	fmt.Fprint(o.out, question)
	way, err := o.choose("Your choice (Enter changes nothing): ", 3, 0)
	if err != nil {
		return err
	}
	switch way {
	case 1:
		return o.directly(now)
	case 2:
		return o.throughSSH(now, later)
	case 3:
		o.say("%s", o.seat.fromAnother())
		return nil
	}
	o.say("\nNothing was changed.\n")
	return o.login()
}

// answer reads a line. The end of the input is an empty one, and only a Ctrl-C is an error.
func (o *opening) answer() (string, error) {
	line, err := o.line()
	if errors.Is(err, errInterrupted) {
		o.say("")
		return "", err
	}
	if err != nil {
		o.say("")
		return "", nil
	}
	return line, nil
}

// choose reads a number up to most. Enter, or an end of the input, is the fallback.
func (o *opening) choose(ask string, most, fallback int) (int, error) {
	for {
		fmt.Fprint(o.out, ask)
		line, err := o.answer()
		if err != nil || line == "" {
			return fallback, err
		}
		if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= most {
			return n, nil
		}
		o.say("Type a number from 1 to %d.", most)
	}
}

func (o *opening) code() (loginCode, error) {
	var code loginCode
	err := o.do(http.MethodPost, "/api/login/code", nil, &code)
	return code, err
}

func (o *opening) login() error {
	code, err := o.code()
	if err != nil {
		return err
	}
	fmt.Fprint(o.out, code.text(o.seat))
	return nil
}

// directly opens one address of this machine.
func (o *opening) directly(now listening) error {
	if now.By != "" {
		return fmt.Errorf("the address is set by %s, over the configuration: change it there", now.By)
	}
	all, err := o.own()
	if err != nil {
		return err
	}
	found := len(all)
	all = usable(all, o.seat.reach)
	others := ""
	if len(all) < found {
		others = fmt.Sprintf("Addresses of containers and virtual machines are left out. To take one: %s %s --listen ADDRESS", o.seat.program, networkCommandName)
	}
	if len(all) == 0 {
		return errors.New(strings.TrimSpace("this machine has no address on a network. " + others))
	}
	at := all[0]
	if len(all) > 1 {
		o.say("\nAt which address of this machine?")
		for i, one := range all {
			o.say("  %d. %s", i+1, one.text(o.seat.reach))
		}
		if others != "" {
			o.say("%s", others)
		}
		n, err := o.choose("Your choice [1]: ", len(all), 1)
		if err != nil {
			return err
		}
		at = all[n-1]
	} else if others != "" {
		o.say("\n%s", others)
	}
	_, port := now.parts()
	target := net.JoinHostPort(at.ip.String(), port)
	if target != now.Address {
		o.say("\nSessionBay will answer at %s, besides this machine itself.\n%s", webAddress(target), o.said(at.ip))
		warning := o.warning(at.ip)
		if warning != "" {
			o.say("\nWARNING: %s", warning)
		}
		agreed, err := o.agrees(warning != "")
		if err != nil {
			return err
		}
		if !agreed {
			o.say("\nNothing was changed.\n")
			return o.login()
		}
	}
	if err := o.settle(now, target); err != nil {
		return err
	}
	return o.opened(target)
}

// plainHTTP is said before an address is opened, whoever asked for it.
const plainHTTP = `This is plain HTTP and not encrypted. Whoever can read the traffic can take over the login and run programs
as you. A VPN protects it only as far as its gateway. Do this only on a network that you trust.`

// warning says why an address may be open to the internet, "" when nothing speaks for that. A provider
// can lead a public address to a private one, which shows only in where the user comes from.
func (o *opening) warning(ip netip.Addr) string {
	from := o.seat.client
	switch {
	case !isPrivate(ip):
		return ip.String() + " is not a private address. This may open SessionBay to the whole internet, where\n" +
			"nobody should put it with only its own login in front."
	case !ip.IsLoopback() && from.IsValid() && from.IsGlobalUnicast() && !isPrivate(from):
		return "you came in from the internet, from " + from.String() + ". So this port may be reachable from there too,\n" +
			"if the firewall lets it, where nobody should put SessionBay with only its own login in front.\n" +
			"And a link with " + ip.String() + " may not open from your computer. Then use way 2, through SSH only."
	}
	return ""
}

// said is what comes before an address is opened: the risk of plain HTTP, and more where the user's own
// address, which shows whether the internet leads here, is not known.
func (o *opening) said(ip netip.Addr) string {
	if o.seat.client.IsValid() || !isPrivate(ip) {
		return plainHTTP
	}
	return plainHTTP + "\nOn a rented or cloud machine this port may be reachable from the internet, if its firewall lets it."
}

// agrees wants a whole word for an address that may be on the internet.
func (o *opening) agrees(isRisky bool) (bool, error) {
	fmt.Fprint(o.out, map[bool]string{false: "Open it? [y/N] ", true: "Type yes to open it all the same: "}[isRisky])
	line, err := o.answer()
	return line == "yes" || line == "y" && !isRisky, err
}

var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

func isPrivate(ip netip.Addr) bool {
	return ip.IsPrivate() || sharedSpace.Contains(ip) || ip.IsLoopback()
}

// mayOpen reads an address that was given with the command, which is the user's yes to plain HTTP. One that
// may be on the internet needs the yes of --public too.
func (o *opening) mayOpen(given string, public bool) (netip.Addr, error) {
	ip, err := listenAddress(given)
	if err != nil || ip.IsLoopback() {
		return ip, err
	}
	all, err := o.own()
	if err != nil {
		return ip, err
	}
	if !slices.ContainsFunc(all, func(one ownAddress) bool { return one.ip == ip }) {
		return ip, fmt.Errorf("this machine does not have the address %s%s", ip, listed(usable(all, o.seat.reach)))
	}
	if warning := o.warning(ip); warning != "" && !public {
		return ip, fmt.Errorf("%s was not opened: %s\n%s\nTo open it all the same, give --public besides --listen", ip, warning, plainHTTP)
	}
	return ip, nil
}

// at opens the address that was given with the command.
func (o *opening) at(given string, public bool) error {
	ip, err := o.mayOpen(given, public)
	if err != nil {
		return err
	}
	now, err := o.now()
	if err != nil {
		return err
	}
	if now.By != "" {
		return fmt.Errorf("the address is set by %s, over the configuration: change it there", now.By)
	}
	_, port := now.parts()
	target := net.JoinHostPort(ip.String(), port)
	if !ip.IsLoopback() {
		o.say("Opening SessionBay at %s, besides this machine itself.\n%s", webAddress(target), o.said(ip))
		if warning := o.warning(ip); warning != "" {
			o.say("\nWARNING: %s", warning)
		}
	}
	if err := o.settle(now, target); err != nil {
		return err
	}
	if ip.IsLoopback() {
		o.say("SessionBay answers only on this machine now.\n")
		return o.login()
	}
	return o.opened(target)
}

// listenAddress reads an address that was given by hand. It is one of this machine, without a port.
func listenAddress(given string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(strings.Trim(given, "[]"))
	switch ip = ip.Unmap(); {
	case err != nil:
		return ip, fmt.Errorf("%q is no IP address: give one of this machine, without a port", given)
	case ip.IsUnspecified():
		return ip, errors.New("that is every address of this machine: give the one that you will open SessionBay at")
	case ip.IsLoopback() && ip.Is4():
		return netip.MustParseAddr("127.0.0.1"), nil
	case !ip.IsLoopback() && (!ip.IsGlobalUnicast() || ip.Zone() != ""):
		return ip, fmt.Errorf("%s cannot be opened: give another address of this machine", ip)
	}
	return ip, nil
}

func listed(all []ownAddress) string {
	var out []string
	for _, one := range all {
		out = append(out, one.ip.String())
	}
	if len(out) == 0 {
		return ""
	}
	return ". It has: " + strings.Join(out, ", ")
}

// opened is the end of the first way.
func (o *opening) opened(address string) error {
	code, err := o.code()
	if err != nil {
		return fmt.Errorf("SessionBay answers at %s now, but gave no code to log in with: %w. To get one: %s login", webAddress(address), err, o.seat.program)
	}
	_, port, _ := net.SplitHostPort(address)
	link := code.linkAt(address)
	o.say(`
SessionBay answers at %[1]s now. Open this and press "Log in":
  %[2]s
%[3]s

If the page does not open, a firewall may block port %[4]s. SessionBay changes no firewall.
Notifications in the browser and installing the app need HTTPS; alerts through ntfy do not. How to get HTTPS:
  %[5]s
To go back to this machine only: %[6]s %[7]s --listen 127.0.0.1`, webAddress(address), link, code.validity(o.seat), port, remoteDocs, o.seat.program, networkCommandName)
	return nil
}

func (c loginCode) linkAt(address string) string {
	return webAddress(address) + "/login#code=" + c.Code
}

// throughSSH leaves the network closed, or closes it, and says how to make a tunnel.
func (o *opening) throughSSH(now listening, later string) error {
	if (now.isOpen() || later != "") && now.By == "" {
		is, when := "is", ""
		switch {
		case later == "" && now.WaitsFor != "":
			is, when = "will be", " once this machine has that address"
		case !now.isOpen() || now.WaitsFor != "":
			when = " after its next start"
		}
		fmt.Fprintf(o.out, "\nSessionBay %s open to the network at %s%s. Close that? [y/N] ", is, webAddress(cmp.Or(later, now.Address)), when)
		line, err := o.answer()
		if err != nil {
			return err
		}
		if line == "y" || line == "yes" {
			_, port := now.parts()
			if err := o.settle(now, net.JoinHostPort("127.0.0.1", port)); err != nil {
				return err
			}
		}
	}
	code, err := o.code()
	if err != nil {
		return err
	}
	link := sorted(code.Links).private
	if link == nil {
		return errors.New("the daemon named no link for this machine")
	}
	address, needs := o.seat.target()
	if needs != "" {
		needs = "\n" + needs
	}
	o.say(`%[1]s
On your own computer, run ONE of these there, not here.

For a tunnel that stays, on a Mac or Linux. It comes back after a drop, a sleep and each login:
  ssh %[2]s %[3]s | sh -s -- %[2]s
It ends with the link to open. If it ends without one, ssh could not log in.
It needs an SSH login without typing. If yours wants a password or a code each time, only the one below works.
Your computer runs what this account sends: whoever controls the account at that moment, its agents included, can
run programs on your computer. To read the script first, leave out everything from the | on.

For a tunnel only while the command runs:
  %[4]s
%[5]s
  %[6]s
If ssh says that the address is in use, write another number for the first %[7]s, and in the link too.

%[8]s
%[9]s`, needs, address, onServerLine(networkCommandName+" "+tunnelName), tunnelLine(address, link), openThere, link, cmp.Or(link.Port(), "80"),
		strings.TrimSpace(o.seat.about()), code.validity(o.seat))
	return nil
}

// fromAnother is the third way: a SessionBay of the user's own computer.
func (s seat) fromAnother() string {
	address, needs := s.target()
	return "\n" + needs + "On the computer whose SessionBay you use, run this there, not here. No login is needed here:\n  sessionbay servers add " +
		address + "\n\n" + strings.TrimSpace(s.about())
}

// configured is the configuration as the daemon tells of it.
type configured struct {
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	Revision string `json:"revision"`
	Text     string `json:"text"`
	Withheld string `json:"withheld"`
	Restart  struct {
		Available bool   `json:"available"`
		How       string `json:"how"`
	} `json:"restart"`
	// listen is the address in it, "" when it cannot be read.
	listen string
}

func (o *opening) file() (configured, error) {
	var file configured
	if err := o.do(http.MethodGet, "/api/config", nil, &file); err != nil {
		return file, err
	}
	if file.Withheld == "" {
		if read, err := config.Parse([]byte(file.Text), file.Path, o.home); err == nil {
			file.listen = read.Listen
		}
	}
	return file, nil
}

// later is the address on the network that is saved but not in force yet, "" for none.
func (f configured) later(now listening) string {
	if now.By != "" || f.listen == now.Address || !(listening{Address: f.listen}).isOpen() {
		return ""
	}
	return f.listen
}

// isAt says that one address does as well as the other: every loopback stands for both.
func isAt(address, target string) bool {
	return address == target || address != "" && !(listening{Address: address}).isOpen() && !(listening{Address: target}).isOpen()
}

// settle has the daemon listen at target now and after each start.
func (o *opening) settle(now listening, target string) error {
	file, err := o.file()
	if err != nil {
		return err
	}
	isNow := isAt(now.Address, target)
	arrive := func() error {
		if now.WaitsFor == "" {
			return nil
		}
		o.say("\nWaiting for SessionBay to answer at %s.", webAddress(target))
		return o.await(target, false)
	}
	if isNow && isAt(file.listen, target) {
		return arrive()
	}
	byHand := func(why string) error {
		return fmt.Errorf("nothing was changed: %s\nTo do it by hand, write this in %s and start SessionBay again:\n  listen: %q", why, file.Path, target)
	}
	switch {
	case file.Withheld != "":
		return byHand(file.Withheld)
	case !isNow && !file.Restart.Available:
		return byHand(cmp.Or(file.Restart.How, "the configuration is not valid: sessionbay config check says why"))
	}
	text, err := config.SetListen([]byte(file.Text), target, file.Path, o.home)
	if err != nil {
		return byHand(err.Error())
	}
	if o.ctx.Err() != nil {
		return fmt.Errorf("nothing was changed: %w", errInterrupted)
	}
	if now.isNew { // else the file that comes now would keep the setup from opening
		if err := o.setupOpen(); err != nil {
			return fmt.Errorf("nothing was changed: %w", err)
		}
	}
	var saved struct {
		Revision string `json:"revision"`
	}
	// From here on a Ctrl-C is looked at only between the steps, so that it is known what was done.
	surely, done := o.despite(isSaved)
	defer done()
	if err := surely.do(http.MethodPut, "/api/config", map[string]string{"text": string(text), "revision": file.Revision}, &saved); err != nil {
		if isRefused(err) {
			return fmt.Errorf("nothing was changed: %w", err)
		}
		return fmt.Errorf("the configuration may not be saved: %w. Look at %s", err, file.Path)
	}
	if isNow {
		return arrive()
	}
	return o.move(file, saved.Revision, now, target)
}

// despite is the same without the user's Ctrl-C, for a limited time.
func (o *opening) despite(limit time.Duration) (*opening, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(o.ctx), limit)
	out := *o
	out.ctx = ctx
	return &out, cancel
}

// move restarts the daemon with the configuration that was saved, and goes back when it is not reached at
// the new address, or the user does not wait for that.
func (o *opening) move(old configured, revision string, from listening, to string) error {
	o.say("\nRestarting SessionBay. Your sessions keep running.")
	surely, done := o.despite(isSaved)
	defer done()
	err := surely.do(http.MethodPost, "/api/config/apply", nil, nil)
	isRestarted := err == nil || !isRefused(err)
	if isRestarted {
		o.say("Waiting for it at %s, for about a minute at most.", webAddress(to))
		if err = o.await(to, false); err == nil {
			return nil
		}
	}
	if o.ctx.Err() != nil {
		err = errInterrupted
	}
	o.say("Going back to %s%s, which can take a minute too.", map[bool]string{true: "waiting for "}[from.WaitsFor != ""], webAddress(from.Address))
	back, done := o.despite(isBack)
	defer done()
	if undo := putBack(old.Path, old.Exists, []byte(old.Text), revision); undo != nil {
		return fmt.Errorf("%w\nThe configuration could not be put back: %w. Look at %s\n%s", err, undo, old.Path, back.truth())
	}
	if isRestarted {
		if undo := back.restart(back.ctx); undo != nil {
			return fmt.Errorf("%w\nThe configuration is as before, but SessionBay could not be started again: %w\n%s", err, undo, back.truth())
		}
		if undo := back.await(from.Address, from.WaitsFor != ""); undo != nil {
			return fmt.Errorf("%w\nThe configuration is as before, but %w\n%s", err, undo, back.truth())
		}
	}
	return fmt.Errorf("%w\nAll is as before. %s", err, back.truth())
}

// truth is what the daemon itself says of where it answers.
func (o *opening) truth() string {
	now, err := o.now()
	if err != nil {
		return "SessionBay does not answer now: " + o.seat.program + " doctor says what is wrong"
	}
	return now.text()
}

// isRefused tells an answer of the daemon from one that the restart cut off.
func isRefused(err error) bool {
	var refusal *client.Refusal
	return errors.As(err, &refusal)
}

func putBack(path string, existed bool, text []byte, revision string) error {
	if existed {
		_, err := config.Save(path, text, revision)
		return err
	}
	now, err := config.ReadFile(path)
	if err != nil {
		return err
	}
	if now.Revision != revision {
		return config.ErrChanged
	}
	return os.Remove(path)
}

// errServiceFailed ends the wait at once.
var errServiceFailed = errors.New("the service failed")

var errStillWaits = errors.New("it still waits for that address")

// await waits until the daemon has the address and is reached there from this machine. With mayWait it is
// enough that the daemon waits for the address, as it did before.
func (o *opening) await(address string, mayWait bool) error {
	try := func(limit time.Duration, look func() error) error {
		ctx, cancel := context.WithTimeout(o.ctx, limit)
		defer cancel()
		for {
			err := look()
			if err == nil || errors.Is(err, errServiceFailed) {
				return err
			}
			select {
			case <-ctx.Done():
				if o.ctx.Err() != nil {
					return o.ctx.Err()
				}
				return err
			case <-time.After(lookEvery):
			}
		}
	}
	isWaiting := false
	if err := try(o.comesBack, func() error {
		now, err := o.now()
		isWaiting = now.WaitsFor != ""
		if err == nil && now.Address != address {
			err = errors.New("it still has " + now.Address)
		} else if err == nil && isWaiting && !mayWait {
			err = errStillWaits
		} else if err != nil {
			if why := o.failed(o.ctx); why != "" {
				err = fmt.Errorf("%w: %s", errServiceFailed, why)
			}
		}
		return err
	}); errors.Is(err, errStillWaits) {
		return fmt.Errorf("SessionBay does not answer at %s: %w", address, err)
	} else if err != nil {
		return fmt.Errorf("SessionBay did not start at %s: %w", address, err)
	}
	if isWaiting {
		return nil
	}
	if err := try(o.isReached, func() error { return o.answers(o.ctx, address) }); err != nil {
		return fmt.Errorf("SessionBay does not answer at %s: %w", address, err)
	}
	return nil
}

// reached asks the address as a browser would, with no login and through no proxy.
func reached(ctx context.Context, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, webAddress(address)+"/api/healthz", nil)
	if err != nil {
		return err
	}
	response, err := (&http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var got struct{ Status string }
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&got); err != nil || response.StatusCode != http.StatusOK || got.Status != "ok" {
		return errors.New("something else answers there")
	}
	return nil
}

//go:embed tunnel.sh
var tunnelScript string

var (
	plainPort = regexp.MustCompile(`^[0-9]{1,5}$`)
	plainCode = regexp.MustCompile(`^[0-9A-Za-z]+$`)
)

// tunnelCommand prints the script that keeps a tunnel to this machine open on the user's computer. It
// comes with a login code, and that is why it is not for a log.
func tunnelCommand(args []string, stdout, stderr io.Writer) int {
	return sessionCommand(networkCommandName+" "+tunnelName, nil, func(c *call) error {
		if len(c.args)+len(c.tail) > 0 || *c.json {
			return errUsage
		}
		var code loginCode
		if err := c.do(http.MethodPost, "/api/login/code", nil, &code); err != nil {
			return err
		}
		script, err := code.tunnelScript()
		if err != nil {
			return err
		}
		_, err = io.WriteString(c.stdout, script)
		return err
	})(args, stdout, stderr)
}

func (c loginCode) tunnelScript() (string, error) {
	link := sorted(c.Links).private
	if link == nil {
		link = &url.URL{}
	}
	port := cmp.Or(link.Port(), "80")
	if !plainHost.MatchString(link.Hostname()) || !plainPort.MatchString(port) || !plainCode.MatchString(c.Code) {
		return "", errors.New("the daemon named no link for this machine")
	}
	return strings.NewReplacer("'@PORT@'", "'"+port+"'", "'@HOST@'", "'"+link.Hostname()+"'", "'@CODE@'", "'"+c.Code+"'").Replace(tunnelScript), nil
}
