package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// retryEvery is how often a missing address is tried again.
var retryEvery = 10 * time.Second

type opener func(network, address string) (net.Listener, error)

// networkOf keeps 0.0.0.0 to IPv4, which "tcp" would not.
func networkOf(ip net.IP) string {
	if ip != nil && ip.To4() != nil {
		return "tcp4"
	}
	return "tcp"
}

// listen takes the address, and the same port of both loopbacks, IPv4 and IPv6. The command line
// always comes over a loopback. Browsers try both for the private name, [::1] first, so a foreign
// program on one of them would be given the name and the login. The first listener is the one that
// was asked for. open is net.Listen.
func listen(addr string, open opener) ([]net.Listener, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrAddress
	}
	asked := net.ParseIP(host)
	first, err := open(networkOf(asked), addr)
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	// A name such as localhost can be made to stand for anything.
	tcp, ok := first.Addr().(*net.TCPAddr)
	if !ok || asked == nil && !tcp.IP.IsLoopback() {
		return nil, errors.Join(ErrAddress, first.Close())
	}
	out := []net.Listener{first}
	for _, host := range missingLoopbacks(runtime.GOOS, tcp.IP) {
		network := "tcp6"
		if host == "127.0.0.1" {
			network = "tcp4"
		}
		other := net.JoinHostPort(host, strconv.Itoa(tcp.Port))
		next, err := open(network, other)
		switch {
		case err == nil:
			out = append(out, next)
			continue
		case errors.Is(err, syscall.EADDRNOTAVAIL), errors.Is(err, syscall.EAFNOSUPPORT):
			continue // this host has no such loopback, so nobody can be there
		case errors.Is(err, syscall.EADDRINUSE):
			err = fmt.Errorf("daemon: another program has %s and could take browser logins; end it or choose another port: %w", other, err)
		default:
			err = fmt.Errorf("daemon: %s is needed too, since browsers try it: %w", other, err)
		}
		return nil, errors.Join(err, closeAll(out))
	}
	return out, nil
}

// listenOrWait is listen, but goes without an address that this machine does not have: one of a VPN
// can come after the daemon, which must be there for the command line and the browsers here. missing
// is that address, "" when it was taken.
func listenOrWait(addr string, open opener) (out []net.Listener, missing string, err error) {
	out, err = listen(addr, open)
	host, port, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	if !errors.Is(err, syscall.EADDRNOTAVAIL) || ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return out, "", err
	}
	// The loopback of the same kind may be missing too, on a machine with only the other.
	for _, loopback := range []string{"127.0.0.1", "::1"} {
		out, err = listen(net.JoinHostPort(loopback, port), open)
		if !errors.Is(err, syscall.EADDRNOTAVAIL) {
			break
		}
	}
	if err != nil {
		return nil, "", err
	}
	_, port, _ = net.SplitHostPort(out[0].Addr().String())
	return out, net.JoinHostPort(host, port), nil
}

// hasAddress looks whether this machine has the address now, by taking a port there for a moment that
// nobody can connect to. Only a plain no counts: a look that fails for another reason is no news.
func hasAddress(ip net.IP) bool {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: ip})
	if err != nil {
		return !errors.Is(err, syscall.EADDRNOTAVAIL)
	}
	_ = conn.Close()
	return true
}

// awaitAddress tries the missing address until it is there, and serves it then.
func (d *Daemon) awaitAddress(ctx context.Context, serve func(net.Listener)) {
	host, _, _ := net.SplitHostPort(d.missing)
	tick := time.NewTicker(retryEvery)
	defer tick.Stop()
	said := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		l, err := d.open(networkOf(net.ParseIP(host)), d.missing)
		if err == nil {
			log.Printf("daemon: %s is there now, and served", d.missing)
			d.came.Store(true)
			serve(l)
			return
		}
		if now := err.Error(); !errors.Is(err, syscall.EADDRNOTAVAIL) && now != said {
			log.Printf("daemon: %s is not served yet: %v", d.missing, err)
			said = now
		}
	}
}

// missingLoopbacks are those that a listener on ip does not serve for sure. macOS lets another program
// take a loopback beside one that listens everywhere, and hands it what comes there.
func missingLoopbacks(goos string, ip net.IP) []string {
	isV4 := ip.To4() != nil
	if goos == "darwin" && ip.IsUnspecified() {
		return []string{"127.0.0.1", "::1"}
	}
	switch {
	case ip.IsUnspecified() && !isV4:
		return nil // it takes IPv4 too
	case (ip.IsUnspecified() || ip.IsLoopback()) && isV4:
		return []string{"::1"}
	case ip.IsLoopback():
		return []string{"127.0.0.1"}
	}
	return []string{"127.0.0.1", "::1"}
}

func closeAll(listeners []net.Listener) error {
	var errs []error
	for _, l := range listeners {
		errs = append(errs, l.Close())
	}
	return errors.Join(errs...)
}

// localAddr is where programs of this machine reach the daemon.
func localAddr(listeners []net.Listener) string {
	for _, l := range listeners {
		if tcp, ok := l.Addr().(*net.TCPAddr); ok && tcp.IP.IsLoopback() {
			return tcp.String()
		}
	}
	_, port, _ := net.SplitHostPort(listeners[0].Addr().String())
	return net.JoinHostPort("127.0.0.1", port) // it listens everywhere
}

// canListen says why a daemon that now listens at current could not start at next. Else a restart
// would leave no daemon at all.
func canListen(current, next string) error {
	host, port, err := net.SplitHostPort(next)
	if err != nil {
		return ErrAddress
	}
	currentHost, currentPort, err := net.SplitHostPort(current)
	if err != nil {
		return ErrAddress
	}
	if port != currentPort {
		listeners, err := listen(next, net.Listen)
		return errors.Join(err, closeAll(listeners))
	}
	// The port is the daemon's own, on the loopbacks at least.
	old, ip := net.ParseIP(currentHost), net.ParseIP(host)
	try := []net.IP{ip}
	if ip == nil || ip.IsLoopback() || ip.Equal(old) {
		return nil
	}
	if ip.IsUnspecified() {
		if try, err = networkIPs(ip.To4() == nil); err != nil {
			return err
		}
	}
	for _, one := range try {
		if one.Equal(old) {
			continue
		}
		if old != nil && old.IsUnspecified() {
			port = "0" // it has the port of this address already, if this machine has the address
		}
		l, err := net.Listen(networkOf(one), net.JoinHostPort(one.String(), port))
		if err != nil {
			return fmt.Errorf("daemon: %w", err)
		}
		if err := l.Close(); err != nil {
			return fmt.Errorf("daemon: %w", err)
		}
	}
	return nil
}

// networkIPs are the addresses of this machine that others can reach.
func networkIPs(v6 bool) ([]net.IP, error) {
	all, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	var out []net.IP
	for _, addr := range all {
		one, ok := addr.(*net.IPNet)
		if ok && one.IP.IsGlobalUnicast() && (v6 || one.IP.To4() != nil) && !slices.ContainsFunc(out, one.IP.Equal) {
			out = append(out, one.IP)
		}
	}
	return out, nil
}
