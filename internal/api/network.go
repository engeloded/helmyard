package api

import (
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
)

// The daemon can be told to listen at an address that others on the network reach. A browser is
// then let in at that address too, with a login as everywhere.

// ownIP is this machine's address on the network that the request was sent to and also names, nil
// for any other request. A page whose name was made to point here names itself, not the address.
func ownIP(r *http.Request) net.IP {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || local.IP.IsLoopback() {
		return nil
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = strings.Trim(r.Host, "[]"), "80" // a browser leaves out the usual port
	}
	if number, err := net.LookupPort("tcp", port); err != nil || number != local.Port || !local.IP.Equal(net.ParseIP(host)) {
		return nil
	}
	return local.IP
}

// networkIPs are the addresses on the network at which browsers reach a daemon that listens at
// listen: none for a loopback.
func networkIPs(listen string) []string {
	out := []string{}
	host, _, err := net.SplitHostPort(listen)
	ip := net.ParseIP(host)
	switch {
	case err != nil || ip == nil || ip.IsLoopback():
		return out
	case !ip.IsUnspecified():
		return append(out, ip.String())
	}
	all, err := net.InterfaceAddrs()
	if err != nil {
		log.Printf("api: %v", err)
	}
	for _, addr := range all {
		one, ok := addr.(*net.IPNet)
		if ok && one.IP.IsGlobalUnicast() && (ip.To4() == nil || one.IP.To4() != nil) && !slices.Contains(out, one.IP.String()) {
			out = append(out, one.IP.String())
		}
	}
	return out
}

// waitsFor is the address that will be served once this machine has it, "" for none.
func (s *Server) waitsFor() string {
	if s.cfg.WaitsFor == nil {
		return ""
	}
	return s.cfg.WaitsFor()
}

// loginOrigins are those at which a browser can log in, the private name first.
func (s *Server) loginOrigins() []string {
	out := []string{"http://" + s.cfg.BrowserHost + ":" + s.cfg.Port}
	if s.waitsFor() == "" {
		for _, ip := range networkIPs(s.cfg.Listen) {
			out = append(out, "http://"+net.JoinHostPort(ip, s.cfg.Port))
		}
	}
	return append(out, s.origins()...)
}

// refuseListen refuses a configuration whose address the next start could not take, or at which
// the page that asks would no longer be reached.
func (s *Server) refuseListen(w http.ResponseWriter, r *http.Request, check configCheck) bool {
	next := check.Settings.Listen
	if s.cfg.ListenBy != "" || next == s.cfg.Config.Listen {
		return false // the configuration has no say, or says nothing new
	}
	if why := s.outOfReach(r, next); why != "" {
		writeJSON(w, http.StatusConflict, apiError{Error: why, Reason: "listen_not_reached"})
		return true
	}
	if s.cfg.CanListen == nil {
		return false
	}
	if err := s.cfg.CanListen(next); err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: "SessionBay could not start at " + next + ": " + err.Error(), Reason: "listen_not_free"})
		return true
	}
	return false
}

// outOfReach says why the page that asks would no longer be reached with the daemon at next, "" when
// it would. A page that came through a tunnel or a proxy looks like one of this machine, but what
// leads it here goes on to the old port. The command line is on the machine itself.
func (s *Server) outOfReach(r *http.Request, next string) string {
	if loginOf(r) == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(next)
	if err != nil {
		return "the address has no port"
	}
	origin := r.Header.Get("Origin")
	direct := ownIP(r) != nil || strings.EqualFold(origin, "http://"+net.JoinHostPort(s.cfg.BrowserHost, s.cfg.Port))
	if !direct && port != s.cfg.Port {
		return "this page comes through a tunnel or a proxy, " + origin + ", which leads to port " + s.cfg.Port +
			": with port " + port + " it would not be reached any more. Change listen on the machine itself, and the tunnel or proxy with it"
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	// Of the loopbacks only these two are served whatever the address is. A proxy can come by another one of
	// 127/8, which 0.0.0.0 answers too: Debian gives the machine's own name 127.0.1.1.
	if !ok || local.IP.Equal(net.IPv4(127, 0, 0, 1)) || local.IP.Equal(net.IPv6loopback) || serves(net.ParseIP(host), local.IP) {
		return ""
	}
	return "with this address the page you are on would not be reached any more: change it on the machine itself"
}

// openListen is the address on the network that the daemon listens at, for a page that can do without it:
// one that came by the https address in force, and would still be reached with the daemon on this computer
// only. "" for every other. A proxy on another computer comes by the network, so it is not offered. The
// caller has found that the record in force is the saved one, which the next start reads.
func (s *Server) openListen(r *http.Request) string {
	host, _, err := net.SplitHostPort(s.cfg.Listen)
	ip := net.ParseIP(host)
	if s.cfg.ListenBy != "" || err != nil || ip == nil || ip.IsLoopback() ||
		s.cfg.Remote == nil || !strings.EqualFold(r.Host, hostOf(s.cfg.Remote.Origin)) ||
		s.outOfReach(r, net.JoinHostPort("127.0.0.1", s.cfg.Port)) != "" {
		return ""
	}
	return s.cfg.Listen
}

// serves reports that a daemon that listens at ip is reached at local.
func serves(ip, local net.IP) bool {
	if ip == nil || !ip.IsUnspecified() {
		return ip.Equal(local)
	}
	return ip.To4() == nil || local.To4() != nil // 0.0.0.0 is IPv4 only
}
