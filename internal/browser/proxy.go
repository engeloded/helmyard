package browser

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"strings"
	"time"
)

type childProxy struct {
	address   string
	password  string
	server    *http.Server
	transport *http.Transport
	cancel    context.CancelFunc
	policy    scope
}

func newChildProxy(policy scope) (*childProxy, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &childProxy{address: listener.Addr().String(), password: randomSecret(), cancel: cancel, policy: policy}
	p.transport = &http.Transport{
		DialContext: p.dialHTTP, ResponseHeaderTimeout: 30 * time.Second,
		MaxConnsPerHost: 24, MaxIdleConns: 32, IdleConnTimeout: 30 * time.Second,
		DisableCompression: true,
	}
	forward := &httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.Out.Header.Del("Proxy-Authorization") },
		Transport: p.transport, ErrorLog: log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Browser destination did not answer", http.StatusBadGateway)
		},
	}
	p.server = &http.Server{
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10,
		ErrorLog: log.New(io.Discard, "", 0),
		Handler:  http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { p.serve(forward, w, r) }),
	}
	go func() { _ = p.server.Serve(listener) }()
	return p, nil
}

func (p *childProxy) close() {
	p.cancel()
	p.transport.CloseIdleConnections()
	_ = p.server.Close()
}

func (p *childProxy) serve(forward http.Handler, w http.ResponseWriter, r *http.Request) {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("browser:"+p.password))
	if subtle.ConstantTimeCompare([]byte(auth), []byte(r.Header.Get("Proxy-Authorization"))) != 1 {
		w.Header().Set("Proxy-Authenticate", `Basic realm="SessionBay Browser"`)
		w.WriteHeader(http.StatusProxyAuthRequired)
		return
	}
	if r.Method == http.MethodConnect {
		p.connect(w, r)
		return
	}
	ep, err := parseAddress(r.URL.String())
	if err != nil || r.URL.Scheme != "http" || r.Host != r.URL.Host {
		http.Error(w, "Invalid proxy request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	ips, err := p.policy.resolve(ctx, ep)
	cancel()
	if err != nil {
		http.Error(w, errNetwork.Error(), http.StatusForbidden)
		return
	}
	forward.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), checkedRouteKey{}, checkedRoute{ep, ips})))
}

type checkedRouteKey struct{}

type checkedRoute struct {
	endpoint endpoint
	ips      []netip.Addr
}

func (p *childProxy) dialHTTP(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	approved, ok := ctx.Value(checkedRouteKey{}).(checkedRoute)
	if err != nil || !ok {
		return nil, errNetwork
	}
	ep, err := makeEndpoint("http", host, port)
	if err != nil || approved.endpoint != ep {
		return nil, errNetwork
	}
	return dialChecked(ctx, network, ep.port, approved.ips)
}

func dialChecked(ctx context.Context, network, port string, addresses []netip.Addr) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var dialer net.Dialer
	for _, ip := range addresses {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errors.New("Browser destination did not answer")
}

func (p *childProxy) connect(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || r.URL.Host != r.Host {
		http.Error(w, "Invalid tunnel authority", http.StatusBadRequest)
		return
	}
	tlsTarget, err := makeEndpoint("https", host, port)
	if err != nil {
		http.Error(w, "Invalid tunnel authority", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tlsIPs, tlsErr := p.policy.resolve(ctx, tlsTarget)
	plainTarget := tlsTarget
	plainTarget.scheme = "http"
	plainIPs := tlsIPs
	if p.policy.approved != nil {
		plainIPs, _ = p.policy.resolve(ctx, plainTarget)
	}
	if tlsErr != nil && len(plainIPs) == 0 {
		http.Error(w, errNetwork.Error(), http.StatusForbidden)
		return
	}
	conn, wire, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(r.Context(), func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := wire.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	if wire.Flush() != nil {
		return
	}
	kind, err := wire.Peek(1)
	if err != nil {
		return
	}
	ips := tlsIPs
	if kind[0] != 0x16 { // TLS ClientHello record
		prefix, err := wire.Peek(4)
		if err != nil || string(prefix) != "GET " {
			return
		}
		ips = plainIPs // Chromium tunnels cleartext WebSocket handshakes using CONNECT.
	}
	server, err := dialChecked(ctx, "tcp", tlsTarget.port, ips)
	if err != nil {
		return
	}
	defer server.Close()
	_ = conn.SetDeadline(time.Time{})
	go func() { _, _ = io.Copy(conn, server); _ = conn.Close() }()
	_, _ = io.Copy(server, wire)
}

func localAddresses() []netip.Addr {
	addrs, _ := net.InterfaceAddrs()
	var ips []netip.Addr
	for _, addr := range addrs {
		host, _, _ := strings.Cut(addr.String(), "/")
		if ip, err := netip.ParseAddr(host); err == nil {
			ips = append(ips, ip.WithZone("").Unmap())
		}
	}
	return ips
}
