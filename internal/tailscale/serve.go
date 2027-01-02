package tailscale

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Entry is what tailscale does at a port of this machine's name.
type Entry string

const (
	// None is a port that nothing is served at.
	None Entry = "none"
	// Ours leads to this SessionBay and does nothing else.
	Ours Entry = "ours"
	// Foreign is anything else. It is never changed.
	Foreign Entry = "foreign"
	// Public is a port that Funnel opens to the whole internet, whatever it leads to.
	Public Entry = "public"
)

var (
	// ErrTaken says that something else is served at the port.
	ErrTaken = errors.New("tailscale serves something else at this port")
	// ErrChanged is an entry that is no longer what Serve made, and still leads to this SessionBay.
	ErrChanged = errors.New("the entry of tailscale was changed by hand and still leads to SessionBay, so it stays")
	// ErrOtherName says that the entry is of a name that this machine had before, or has in another account. It
	// cannot be taken away then, and nobody gets to it.
	ErrOtherName = errors.New("the entry of tailscale is of another name of this machine")
)

// Place is an address of this machine and what it is to lead to.
type Place struct {
	Name string `json:"name"` // of the machine
	Port int    `json:"port"`
	// To is the port of SessionBay at 127.0.0.1.
	To string `json:"to"`
}

// IsValid reports that the place can be named to the program.
func (at Place) IsValid() bool {
	to, err := strconv.Atoi(at.To)
	return isMachineName(at.Name) && isPort(at.Port) && err == nil && isPort(to) && strconv.Itoa(to) == at.To
}

func isPort(n int) bool { return n >= 1 && n <= 65535 }

func (at Place) key() string    { return net.JoinHostPort(at.Name, strconv.Itoa(at.Port)) }
func (at Place) target() string { return "http://" + net.JoinHostPort("127.0.0.1", at.To) }

// Origin is the address as a browser names it.
func (at Place) Origin() string {
	if at.Port == 443 {
		return "https://" + at.Name
	}
	return "https://" + at.key()
}

type serveConfig struct {
	TCP         map[string]json.RawMessage
	Web         map[string]json.RawMessage
	AllowFunnel map[string]bool
	Foreground  map[string]*serveConfig
	// Services have names and addresses of their own in the network.
	Services map[string]*serveConfig

	isService bool
}

// Look says what is at the place now.
func (p *Program) Look(ctx context.Context, at Place) (Entry, error) {
	config, err := p.served(ctx)
	if err != nil {
		return "", err
	}
	return config.at(at), nil
}

// View is an entry and whatever else decides whether its address is safe to use.
type View struct {
	Entry Entry
	// Reaches says that who opens the address gets SessionBay, by what Serve made or by an entry of the user's.
	Reaches bool
	// LeadsHere says that anything at the port hands requests to SessionBay, be it only at some path.
	LeadsHere bool
	// OpenAt are the other ports at which Funnel opens SessionBay to the internet, the lowest first.
	OpenAt []int
}

// View looks at the place, and at whatever else leads to the same port of this machine.
func (p *Program) View(ctx context.Context, at Place) (View, error) {
	config, err := p.served(ctx)
	if err != nil {
		return View{}, err
	}
	out := View{Entry: config.at(at)}
	if config == nil {
		return out, nil
	}
	out.Reaches, out.LeadsHere = config.leadsHere(at)
	for _, one := range config.all() {
		for key, on := range one.AllowFunnel {
			port, err := strconv.Atoi(portOf(key))
			// Nobody gets to an entry of a former name, and Funnel cannot be turned off for one.
			if !on || err != nil || !strings.EqualFold(key, net.JoinHostPort(at.Name, portOf(key))) || port == at.Port || slices.Contains(out.OpenAt, port) {
				continue
			}
			if _, here := config.leadsHere(Place{Name: at.Name, Port: port, To: at.To}); here {
				out.OpenAt = append(out.OpenAt, port)
			}
		}
	}
	slices.Sort(out.OpenAt)
	return out, nil
}

// LeadingTo are the ports of this machine in the network at which anything hands requests to a local port.
func (p *Program) LeadingTo(ctx context.Context, port string) ([]int, error) {
	config, err := p.served(ctx)
	if err != nil || config == nil {
		return nil, err
	}
	machine, err := p.Machine(ctx)
	if err != nil {
		machine.Name = "" // then every name counts
	}
	var found []string
	for _, one := range append(config.all(), config.services()...) {
		for at, raw := range one.TCP {
			if forwardsTo(raw, port) {
				found = append(found, at)
			}
		}
		for key, raw := range one.Web {
			at := portOf(key)
			// Nobody gets to an entry of a name that the machine had before.
			mine := machine.Name == "" || one.isService || strings.EqualFold(key, net.JoinHostPort(machine.Name, at))
			if _, anything := handsTo(raw, port); anything && mine {
				found = append(found, at)
			}
		}
	}
	var out []int
	for _, one := range found {
		if at, err := strconv.Atoi(one); err == nil {
			out = append(out, at)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func (p *Program) served(ctx context.Context) (*serveConfig, error) {
	raw, err := p.run(ctx, readTimeout, "serve", "status", "--json")
	if err != nil {
		return nil, err
	}
	var config *serveConfig
	if json.Unmarshal(raw, &config) != nil {
		return nil, ErrUnclear
	}
	return config, nil
}

func (c *serveConfig) at(at Place) Entry {
	if c == nil {
		return None
	}
	port := strconv.Itoa(at.Port)
	found := None
	// Funnel first, and for every name of this machine: it was asked for by port.
	for _, one := range c.all() {
		for key, on := range one.AllowFunnel {
			if on && portOf(key) == port {
				return Public
			}
		}
		if _, there := one.TCP[port]; there {
			found = Foreign
		}
		for key := range one.Web {
			if portOf(key) == port {
				found = Foreign
			}
		}
	}
	if found == Foreign && c.isOurs(at, port) {
		return Ours
	}
	return found
}

// leadsHere reports whether the address itself hands requests to SessionBay, and whether anything at its port does.
func (c *serveConfig) leadsHere(at Place) (address, anything bool) {
	port := strconv.Itoa(at.Port)
	for _, one := range c.all() {
		if forwardsTo(one.TCP[port], at.To) {
			return true, true
		}
		for key, raw := range one.Web {
			if portOf(key) != port {
				continue
			}
			root, any := handsTo(raw, at.To)
			anything = anything || any
			address = address || root && strings.EqualFold(key, at.key())
		}
	}
	return address, anything
}

func forwardsTo(raw json.RawMessage, port string) bool {
	var tcp struct{ TCPForward string }
	return json.Unmarshal(raw, &tcp) == nil && isLocal(tcp.TCPForward, port)
}

// handsTo reports whether the first page of a web entry comes from the port, and whether anything there does.
func handsTo(raw json.RawMessage, port string) (root, anything bool) {
	var web struct {
		Handlers map[string]struct{ Proxy string }
	}
	if json.Unmarshal(raw, &web) != nil {
		return false, false
	}
	for path, handler := range web.Handlers {
		if isLocal(localTarget(handler.Proxy), port) {
			root, anything = root || path == "/", true
		}
	}
	return root, anything
}

func (c *serveConfig) anyLeadsHere(at Place) bool {
	_, anything := c.leadsHere(at)
	return anything
}

func (c *serveConfig) services() (out []*serveConfig) {
	for _, one := range c.all() {
		for _, service := range one.Services {
			if service != nil {
				service.isService = true
				out = append(out, service)
			}
		}
	}
	return out
}

// localTarget is the address in a proxy target, which Tailscale also takes as a port or without a scheme.
func localTarget(proxy string) string {
	if _, err := strconv.Atoi(proxy); err == nil {
		return "127.0.0.1:" + proxy
	}
	if !strings.Contains(proxy, "://") {
		proxy = "http://" + proxy
	}
	to, err := url.Parse(proxy)
	if err != nil {
		return ""
	}
	return to.Host
}

func isLocal(address, port string) bool {
	host, to, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	return err == nil && to == port && (host == "" || host == "localhost" || ip != nil && ip.IsLoopback())
}

// all are the lasting entries and those of a serve that runs in a terminal.
func (c *serveConfig) all() []*serveConfig {
	out := []*serveConfig{c}
	for _, one := range c.Foreground {
		if one != nil {
			out = append(out, one)
		}
	}
	return out
}

// isOurs compares with exactly what Serve makes. One more path, name or setting makes it the user's own.
func (c *serveConfig) isOurs(at Place, port string) bool {
	for _, one := range c.all()[1:] {
		if _, there := one.TCP[port]; there {
			return false
		}
		for key := range one.Web {
			if portOf(key) == port {
				return false
			}
		}
	}
	for key := range c.Web {
		if portOf(key) == port && !strings.EqualFold(key, at.key()) {
			return false
		}
	}
	var tcp map[string]any
	if json.Unmarshal(c.TCP[port], &tcp) != nil || len(tcp) != 1 || tcp["HTTPS"] != true {
		return false
	}
	var web struct{ Handlers map[string]map[string]any }
	for key, raw := range c.Web {
		if strings.EqualFold(key, at.key()) && json.Unmarshal(raw, &web) != nil {
			return false
		}
	}
	root := web.Handlers["/"]
	return len(web.Handlers) == 1 && len(root) == 1 && root["Proxy"] == at.target()
}

func portOf(key string) string {
	_, port, err := net.SplitHostPort(key)
	if err != nil {
		return ""
	}
	return port
}

// Serve has the place lead to SessionBay, also after a reboot. made is false when it did already. It changes
// nothing at a port where something else is.
func (p *Program) Serve(ctx context.Context, at Place) (made bool, err error) {
	if !at.IsValid() {
		return false, ErrUnclear
	}
	entry, err := p.Look(ctx, at)
	switch {
	case err != nil:
		return false, err
	case entry == Ours:
		return false, nil
	case entry != None:
		return false, ErrTaken
	}
	// It asks nothing, and where the network has no certificates it can wait for the user: the time is bounded.
	if _, err := p.run(ctx, writeTimeout, "serve", "--bg", "--yes", "--https="+strconv.Itoa(at.Port), at.target()); err != nil {
		return false, err
	}
	// It also ends without an error when it did nothing.
	entry, err = p.Look(ctx, at)
	if err == nil && entry != Ours {
		err = ErrUnclear
	}
	return err == nil, err
}

// OffCommand is what the user runs to take an entry away by hand. On Linux only root may always do it.
func (at Place) OffCommand() string { return at.offCommand(runtime.GOOS) }

func (at Place) offCommand(goos string) string {
	command := "tailscale serve --https=" + strconv.Itoa(at.Port) + " off"
	if goos == "linux" {
		return "sudo " + command
	}
	return command
}

// Unserve takes the entry away if it is still the one that Serve made, also when Funnel opens it. left says that
// something else is there now, which stays. If that leads to SessionBay, it is ErrChanged.
func (p *Program) Unserve(ctx context.Context, at Place) (left bool, err error) {
	if !at.IsValid() {
		return false, ErrUnclear
	}
	// The program takes entries away under the name that the machine has now, and says nothing of those of another
	// account, whose name is another one as well.
	if machine, err := p.Machine(ctx); err == nil && machine.Name != "" && !strings.EqualFold(machine.Name, at.Name) {
		return false, ErrOtherName
	}
	config, err := p.served(ctx)
	if err != nil || config == nil {
		return false, err
	}
	switch {
	case config.isOurs(at, strconv.Itoa(at.Port)):
	case config.anyLeadsHere(at):
		return true, ErrChanged
	default:
		return config.at(at) != None, nil
	}
	if _, err := p.run(ctx, writeTimeout, "serve", "--yes", "--https="+strconv.Itoa(at.Port), "off"); err != nil {
		return false, err
	}
	config, err = p.served(ctx)
	if err == nil && config != nil && config.anyLeadsHere(at) {
		err = ErrUnclear
	}
	return false, err
}
