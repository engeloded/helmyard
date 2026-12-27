package notifier

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

// A push endpoint is an address that a browser names and the daemon then calls. These rules
// keep it from being one of this machine or of its networks.

// ErrPrivateAddress refuses an address that is not a public one.
var ErrPrivateAddress = errors.New("notifier: not a public address")

const maxEndpoint = 2048

// notPublic are ranges that the standard library does not tell apart: shared address space
// (also used by VPNs), protocol and benchmark ranges, reserved ones, and the IPv6 ranges
// that carry an IPv4 address.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("fec0::/10"),
}

func public(address netip.Addr) bool {
	address = address.Unmap()
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.Zone() != "" {
		return false
	}
	for _, prefix := range notPublic {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

// CheckPushEndpoint refuses an endpoint that is plainly not a push service's. A name is
// checked again when it is called, against the addresses it then stands for.
func CheckPushEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > maxEndpoint || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("notifier: the endpoint must be an https address")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if address, err := netip.ParseAddr(host); err == nil {
		if !public(address) {
			return ErrPrivateAddress
		}
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ErrPrivateAddress
	}
	return nil
}

// publicOnly is a dialer's last look, after the name was resolved and before it connects.
func publicOnly(_, address string, _ syscall.RawConn) error {
	to, err := netip.ParseAddrPort(address)
	if err != nil || !public(to.Addr()) {
		return ErrPrivateAddress
	}
	return nil
}

// publicClient calls public addresses only, follows no redirect and uses no proxy, which
// would resolve the name itself.
func publicClient() *http.Client {
	dialer := &net.Dialer{Timeout: pushTimeout, Control: publicOnly}
	return &http.Client{
		Transport:     &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true, TLSHandshakeTimeout: pushTimeout},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       pushTimeout,
	}
}
