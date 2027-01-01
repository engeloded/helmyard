// Package browser owns the native browsing session and its network scope.
package browser

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	errAddress = errors.New("Enter an HTTP or HTTPS address without credentials")
	errNetwork = errors.New("This destination is outside the Browser network scope")
	errLookup  = errors.New("The daemon could not resolve this address")
)

type endpoint struct {
	scheme, host, port string
}

func (e endpoint) origin() string {
	if (e.scheme == "http" && e.port == "80") || (e.scheme == "https" && e.port == "443") {
		if strings.Contains(e.host, ":") {
			return e.scheme + "://[" + e.host + "]"
		}
		return e.scheme + "://" + e.host
	}
	return e.scheme + "://" + net.JoinHostPort(e.host, e.port)
}

func parseAddress(raw string) (endpoint, error) {
	u, err := url.Parse(raw)
	if len(raw) > 8192 || err != nil || u.User != nil || u.Opaque != "" ||
		(u.Scheme != "http" && u.Scheme != "https") || strings.HasSuffix(u.Host, ":") {
		return endpoint{}, errAddress
	}
	return makeEndpoint(u.Scheme, u.Hostname(), u.Port())
}

func makeEndpoint(scheme, host, port string) (endpoint, error) {
	host = normalizeHost(host)
	if a, err := netip.ParseAddr(host); err == nil && a.Zone() == "" {
		host = a.Unmap().String()
	} else if !dnsName(host) {
		return endpoint{}, errAddress
	}
	if port == "" {
		port = "80"
		if scheme == "https" {
			port = "443"
		}
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 {
		return endpoint{}, errAddress
	}
	return endpoint{scheme: scheme, host: host, port: strconv.FormatUint(p, 10)}, nil
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func dnsName(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	// An IPv4 spelling accepted by browsers but not by netip has no DNS authority.
	last := labels[len(labels)-1]
	_, decimal := strconv.ParseUint(last, 10, 64)
	_, hexadecimal := strconv.ParseUint(strings.TrimPrefix(last, "0x"), 16, 64)
	return decimal != nil && (!strings.HasPrefix(last, "0x") || hexadecimal != nil)
}

// Denied describes the addresses at which SessionBay accepts connections.
type Denied struct {
	Hosts []string
	Ports []string
	Local []netip.Addr
}

func (d Denied) blocksName(host string) bool {
	return strings.HasSuffix(host, ".sessionbay.localhost") || slices.Contains(d.Hosts, host)
}

func (d Denied) blocksAddress(a netip.Addr, port string) bool {
	return slices.Contains(d.Local, a) && (!developmentAddress(a) || slices.Contains(d.Ports, port)) ||
		a.IsLoopback() && slices.Contains(d.Ports, port)
}

type lookupIP func(context.Context, string, string) ([]netip.Addr, error)

type scope struct {
	denied   Denied
	lookup   lookupIP
	approved map[endpoint][]netip.Addr
}

func (s scope) classify(ctx context.Context, e endpoint) (bool, []netip.Addr, error) {
	if s.denied.blocksName(e.host) {
		return false, nil, errNetwork
	}
	ips, err := s.lookupEndpoint(ctx, e.host)
	if err != nil {
		return false, nil, err
	}
	dev := developmentAddress(ips[0])
	for _, ip := range ips {
		if s.denied.blocksAddress(ip, e.port) || !publicAddress(ip) && !developmentAddress(ip) ||
			dev != developmentAddress(ip) {
			return false, nil, errNetwork
		}
	}
	return dev, ips, nil
}

func (s scope) resolve(ctx context.Context, e endpoint) ([]netip.Addr, error) {
	if s.denied.blocksName(e.host) {
		return nil, errNetwork
	}
	if s.approved != nil {
		if approved := s.approved[e]; len(approved) != 0 &&
			!slices.ContainsFunc(approved, func(ip netip.Addr) bool { return s.denied.blocksAddress(ip, e.port) }) {
			return approved, nil
		}
		return nil, errNetwork
	}
	dev, ips, err := s.classify(ctx, e)
	if dev {
		return nil, errNetwork
	}
	return ips, err
}

func (s scope) lookupEndpoint(ctx context.Context, host string) ([]netip.Addr, error) {
	if addr, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{addr.Unmap()}, nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1}), netip.IPv6Loopback()}, nil
	}
	ips := s.lookupDNS(ctx, host)
	if len(ips) == 0 || len(ips) > 64 {
		return nil, errLookup
	}
	result := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		result = append(result, ip.Unmap())
	}
	slices.SortFunc(result, netip.Addr.Compare)
	return slices.Compact(result), nil
}

const dnsRetryDelay = 750 * time.Millisecond

// Go coalesces simultaneous lookups per resolver. Share work across page
// resources, but keep the retry independent of a stalled primary lookup.
// StrictErrors prevents temporary failures from hiding one address family
// when Go handles DNS directly.
var (
	primaryDNS = &net.Resolver{StrictErrors: true}
	retryDNS   = &net.Resolver{StrictErrors: true}
)

func (s scope) lookupDNS(ctx context.Context, host string) []netip.Addr {
	if ctx.Err() != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type answer struct {
		ips []netip.Addr
		err error
	}
	results := make(chan answer, 2)
	start := func(resolver *net.Resolver) {
		go func() {
			lookup := s.lookup
			if lookup == nil {
				lookup = resolver.LookupNetIP
			}
			ips, err := lookup(ctx, "ip", host)
			results <- answer{ips, err}
		}()
	}
	start(primaryDNS)
	timer := time.NewTimer(dnsRetryDelay)
	defer timer.Stop()
	retry := timer.C
	for pending := 1; pending > 0; {
		select {
		case <-ctx.Done():
			return nil
		case <-retry:
		case result := <-results:
			pending--
			if result.err == nil && ctx.Err() == nil {
				return result.ips
			}
			dnsErr, ok := errors.AsType[*net.DNSError](result.err)
			if retry == nil || !ok || !(dnsErr.IsTimeout || dnsErr.IsTemporary) {
				continue
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		retry = nil
		start(retryDNS)
		pending++
	}
	return nil
}

var (
	publicIPv6       = netip.MustParsePrefix("2000::/3")
	specialAddresses = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("168.63.129.16/32"), // Azure platform address
		netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

func developmentAddress(a netip.Addr) bool { return a.IsLoopback() || a.IsPrivate() }

func publicAddress(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsPrivate() && (!a.Is6() || publicIPv6.Contains(a)) &&
		!slices.ContainsFunc(specialAddresses, func(p netip.Prefix) bool { return p.Contains(a) })
}
