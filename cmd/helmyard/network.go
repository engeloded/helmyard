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

	"github.com/engeloded/helmyard/internal/client"
	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/install"
)

const (
	// networkCommandName is the command that asks how the user opens Helmyard, and tunnelName what gives
	// the script for a tunnel that stays.
	networkCommandName = "network"
	tunnelName         = "tunnel"

	// comesBack bounds the wait for the daemon after a restart, and isReached that for its new address.
	comesBack = 60 * time.Second
	isReached = 10 * time.Second
	lookEvery = 200 * time.Millisecond
)

// opening is one run of the question how the user opens Helmyard.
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
	own     func() ([]ownAddress, error)
	// answers is nil when Helmyard is reached at the address.
	answers              func(ctx context.Context, address string) error
	comesBack, isReached time.Duration
}

func networkCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == tunnelName {
		return tunnelCommand(args[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet(networkCommandName, flag.ContinueOnError)
	listen := flags.String("listen", "", "")
	return installer(flags, args, stdout, stderr, func(ctx context.Context, h *install.Host) error {
		o := openingOn(ctx, h, stdout)
		if *listen != "" {
			return o.at(*listen)
		}
		return o.ask()
	})
}

func openingOn(ctx context.Context, h *install.Host, stdout io.Writer) *opening {
	o := &opening{
		ctx: ctx, out: stdout, seat: seatHere(), home: h.Home, restart: h.RestartDaemon, own: ownAddresses, answers: reached,
		comesBack: comesBack, isReached: isReached,
		daemon: func() (install.API, error) {
			dataDir, err := install.DataDir(h.Home, h.Env)
			if err != nil {
				return nil, err
			}
			return client.Open(dataDir)
		},
	}
	if h.Terminal {
		o.line = h.Line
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
}

func (l listening) parts() (netip.Addr, string) {
	host, port, _ := net.SplitHostPort(l.Address)
	ip, _ := netip.ParseAddr(host)
	return ip, port
}

func (o *opening) now() (listening, error) {
	var got struct {
		Listen listening `json:"listen"`
	}
	err := o.do(http.MethodGet, "/api/setup", nil, &got)
	return got.Listen, err
}

func (l listening) isOpen() bool {
	ip, _ := l.parts()
	return ip.IsValid() && !ip.IsLoopback()
}

func (l listening) text() string {
	ip, port := l.parts()
	switch {
	case !l.isOpen():
		return "Helmyard answers only on this machine."
	case ip.IsUnspecified():
		return "Helmyard answers at every address of this machine, port " + port + ", over plain HTTP."
	}
	return "Helmyard answers at " + webAddress(l.Address) + ", over plain HTTP, and on this machine."
}

func webAddress(address string) string { return "http://" + address }

const question = `
How will you open Helmyard?
  1. Directly, over your network or VPN
  2. Through SSH only. Nothing is opened to the network
  3. From a Helmyard you already use on another computer
`

// ask shows how it is and changes what the user chooses. Without an answer nothing changes.
func (o *opening) ask() error {
	now, err := o.now()
	if err != nil {
		return err
	}
	o.say("%s", now.text())
	if o.line == nil {
		o.say("\nTo open it at one address of this machine, over plain HTTP:  %[1]s %[2]s --listen ADDRESS\n"+
			"To have it answer on this machine only:                       %[1]s %[2]s --listen 127.0.0.1\n"+
			"In a terminal, %[1]s %[2]s asks and explains.", o.seat.program, networkCommandName)
		return nil
	}
	fmt.Fprint(o.out, question)
	switch o.choose("Your choice (Enter changes nothing): ", 3, 0) {
	case 1:
		return o.directly(now)
	case 2:
		return o.throughSSH(now)
	case 3:
		o.say("%s", o.seat.fromAnother())
		return nil
	}
	o.say("\nNothing was changed.\n")
	return o.login()
}

// choose reads a number up to most. Enter, or an end of the input, is the fallback.
func (o *opening) choose(ask string, most, fallback int) int {
	for {
		fmt.Fprint(o.out, ask)
		line, err := o.line()
		if err != nil || line == "" {
			if err != nil {
				o.say("")
			}
			return fallback
		}
		if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= most {
			return n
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
	all = usable(all, o.seat.reach)
	if len(all) == 0 {
		return errors.New("this machine has no address on a network, only those of itself")
	}
	at := all[0]
	if len(all) > 1 {
		o.say("\nAt which address of this machine?")
		for i, one := range all {
			o.say("  %d. %s", i+1, one.text(o.seat.reach))
		}
		at = all[o.choose("Your choice [1]: ", len(all), 1)-1]
	}
	_, port := now.parts()
	target := net.JoinHostPort(at.ip.String(), port)
	if target != now.Address {
		o.say("\nHelmyard will answer at %s, besides this machine itself.\n%s", webAddress(target), risk(at.ip))
		if !o.agrees(at.ip) {
			o.say("\nNothing was changed.\n")
			return o.login()
		}
		if err := o.move(now.Address, target); err != nil {
			return err
		}
	}
	return o.opened(target)
}

// risk is said before an address is opened, whoever asked for it.
func risk(ip netip.Addr) string {
	text := `This is plain HTTP and not encrypted. Whoever can read the traffic can take over the login and run programs
as you. A VPN protects it only as far as its gateway. Do this only on a network that you trust.`
	if !isPrivate(ip) {
		text += "\n\nWARNING: " + ip.String() + " is not a private address. This may open Helmyard to the whole internet, where\n" +
			"nobody should put it with only its own login in front."
	}
	return text
}

// agrees wants a whole word for an address that may be on the internet.
func (o *opening) agrees(ip netip.Addr) bool {
	fmt.Fprint(o.out, map[bool]string{true: "Open it? [y/N] ", false: "Type yes to open it all the same: "}[isPrivate(ip)])
	line, err := o.line()
	if err != nil {
		o.say("")
		return false
	}
	return line == "yes" || line == "y" && isPrivate(ip)
}

var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

func isPrivate(ip netip.Addr) bool {
	return ip.IsPrivate() || sharedSpace.Contains(ip) || ip.IsLoopback()
}

// at opens the address that was given with the command, which is the user's yes.
func (o *opening) at(given string) error {
	ip, err := listenAddress(given)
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
		all, err := o.own()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(all, func(one ownAddress) bool { return one.ip == ip }) {
			return fmt.Errorf("this machine does not have the address %s%s", ip, listed(usable(all, o.seat.reach)))
		}
		o.say("Opening Helmyard at %s, besides this machine itself.\n%s", webAddress(target), risk(ip))
	}
	if target != now.Address && (now.isOpen() || !ip.IsLoopback()) {
		if err := o.move(now.Address, target); err != nil {
			return err
		}
	}
	if ip.IsLoopback() {
		o.say("Helmyard answers only on this machine now.\n")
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
		return ip, errors.New("that is every address of this machine: give the one that you will open Helmyard at")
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
		return err
	}
	_, port, _ := net.SplitHostPort(address)
	link := code.linkAt(address)
	o.say(`
Helmyard answers at %[1]s now. Open this and press "Log in":
  %[2]s
%[3]s

If the page does not open, a firewall may block port %[4]s. Helmyard changes no firewall.
Notifications in the browser and installing the app need HTTPS; alerts through ntfy do not. How to get HTTPS:
  %[5]s
To go back to this machine only: %[6]s %[7]s --listen 127.0.0.1`, webAddress(address), link, code.validity(o.seat), port, remoteDocs, o.seat.program, networkCommandName)
	return nil
}

func (c loginCode) linkAt(address string) string {
	return webAddress(address) + "/login#code=" + c.Code
}

// throughSSH leaves the network closed, or closes it, and says how to make a tunnel.
func (o *opening) throughSSH(now listening) error {
	if now.isOpen() && now.By == "" {
		ip, port := now.parts()
		fmt.Fprintf(o.out, "\nHelmyard is open to the network at %s. Close that? [y/N] ", ip)
		if line, err := o.line(); err == nil && (line == "y" || line == "yes") {
			if err := o.move(now.Address, net.JoinHostPort("127.0.0.1", port)); err != nil {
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
It needs an SSH login that works without typing. It ends with the link to open.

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

// fromAnother is the third way: a Helmyard of the user's own computer.
func (s seat) fromAnother() string {
	address, needs := s.target()
	return "\n" + needs + "On the computer whose Helmyard you use, run this there, not here. No login is needed here:\n  helmyard servers add " +
		address + "\n\n" + strings.TrimSpace(s.about())
}

// move has the daemon listen at another address, and goes back when it is not reached there.
func (o *opening) move(from, to string) error {
	var file struct {
		Path     string `json:"path"`
		Exists   bool   `json:"exists"`
		Revision string `json:"revision"`
		Text     string `json:"text"`
		Withheld string `json:"withheld"`
		Restart  struct {
			Available bool   `json:"available"`
			How       string `json:"how"`
		} `json:"restart"`
	}
	if err := o.do(http.MethodGet, "/api/config", nil, &file); err != nil {
		return err
	}
	byHand := func(why string) error {
		return fmt.Errorf("nothing was changed: %s\nTo do it by hand, write this in %s and start Helmyard again:\n  listen: %q", why, file.Path, to)
	}
	switch {
	case file.Withheld != "":
		return byHand(file.Withheld)
	case !file.Restart.Available:
		return byHand(cmp.Or(file.Restart.How, "the configuration is not valid: helmyard config check says why"))
	}
	text, err := config.SetListen([]byte(file.Text), to, file.Path, o.home)
	if err != nil {
		return byHand(err.Error())
	}
	var saved struct {
		Revision string `json:"revision"`
	}
	if err := o.do(http.MethodPut, "/api/config", map[string]string{"text": string(text), "revision": file.Revision}, &saved); err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	undo := func(why error) error {
		if err := putBack(file.Path, file.Exists, []byte(file.Text), saved.Revision); err != nil {
			return fmt.Errorf("%w. The configuration could not be put back: %w. Look at %s", why, err, file.Path)
		}
		return why
	}
	o.say("\nRestarting Helmyard. Your sessions keep running.")
	if err := o.do(http.MethodPost, "/api/config/apply", nil, nil); err != nil && isRefused(err) {
		return undo(fmt.Errorf("nothing was changed: %w", err))
	}
	if err = o.await(to); err == nil {
		return nil
	}
	if err := undo(err); err != nil && o.restart(o.ctx) == nil && o.await(from) == nil {
		return fmt.Errorf("%w. It is back at %s", err, from)
	}
	return fmt.Errorf("%w. It did not come back at %s either: %s doctor says what is wrong", err, from, o.seat.program)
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

// await waits until the daemon has the address and is reached there from this machine.
func (o *opening) await(address string) error {
	try := func(limit time.Duration, look func() error) error {
		ctx, cancel := context.WithTimeout(o.ctx, limit)
		defer cancel()
		for {
			err := look()
			if err == nil {
				return nil
			}
			select {
			case <-ctx.Done():
				return err
			case <-time.After(lookEvery):
			}
		}
	}
	if err := try(o.comesBack, func() error {
		now, err := o.now()
		if err == nil && now.Address != address {
			err = errors.New("it still has " + now.Address)
		}
		return err
	}); err != nil {
		return fmt.Errorf("Helmyard did not start at %s: %w", address, err)
	}
	if err := try(o.isReached, func() error { return o.answers(o.ctx, address) }); err != nil {
		return fmt.Errorf("Helmyard does not answer at %s: %w", address, err)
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

// ownAddress is one of this machine on a network.
type ownAddress struct {
	ip        netip.Addr
	inter     string // the network interface
	isVirtual bool
}

// virtual are the interfaces that programs make for containers and machines inside this one.
var virtual = regexp.MustCompile(`^(docker|br-|virbr|veth|vnet|cni|flannel|cali|cilium|kube|lxcbr|lxdbr|incusbr|podman|vmnet|vboxnet|bridge[0-9])`)

func ownAddresses() ([]ownAddress, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []ownAddress
	for _, one := range all {
		if one.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, err := one.Addrs()
		if err != nil {
			return nil, err
		}
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err != nil {
				continue
			}
			if ip := prefix.Addr().Unmap(); ip.IsGlobalUnicast() {
				out = append(out, ownAddress{ip, one.Name, virtual.MatchString(one.Name)})
			}
		}
	}
	return out, nil
}

// usable are the addresses to offer: the one that the user's SSH connection came in at first, then
// those of IPv4. An address of containers is offered only when it is that one.
func usable(all []ownAddress, from reach) []ownAddress {
	out := slices.DeleteFunc(slices.Clone(all), func(one ownAddress) bool { return one.isVirtual && !from.cameInAt(one.ip) })
	rank := func(one ownAddress) int {
		switch {
		case from.cameInAt(one.ip):
			return 0
		case one.ip.Is4():
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b ownAddress) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

func (r reach) cameInAt(ip netip.Addr) bool { return !r.guessed && r.host == ip.String() }

func (a ownAddress) text(from reach) string {
	out := a.ip.String() + " (" + a.inter + ")"
	if from.cameInAt(a.ip) {
		out += ", where your SSH connection came in"
	}
	if !isPrivate(a.ip) {
		out += ", which is not a private address"
	}
	return out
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
