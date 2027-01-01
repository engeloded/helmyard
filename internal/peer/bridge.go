package peer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/yamux"
)

const (
	// SecretHeader carries what the daemon gave the bridge for this one connection. The hub never
	// learns it.
	SecretHeader = "X-SessionBay-Peer"
	// ConnectPath is where the bridge registers with its daemon. The answer lasts as long as the
	// connection, and so does the secret in it.
	ConnectPath = "/api/peer/connect"
	// LeavePath is where a hub gives up the right to connect.
	LeavePath = "/api/peer"

	registerTimeout = 10 * time.Second
	headerTimeout   = 10 * time.Second
)

var (
	errRevoked     = errors.New("the right to connect was taken away")
	errLineChanged = errors.New("the line in authorized_keys was changed")
)

// Registration is the first line of the daemon's answer.
type Registration struct {
	Secret string `json:"secret"`
	Hello  Hello  `json:"hello"`
}

// Daemon is the one that a bridge serves.
type Daemon struct {
	// Address is its loopback address.
	Address string
	// Token is the command line's. It registers the bridge and is used for nothing else.
	Token       string
	TokenHeader string
}

// Refuse tells the hub why there is no bridge.
func Refuse(out io.Writer, reason, problem string) error {
	return writeHello(out, Hello{Level: APILevel, Refused: reason, Problem: problem})
}

// Serve is the bridge: it registers with the daemon as peer, greets the hub and carries its
// requests until either side ends. It closes the stream.
func Serve(ctx context.Context, stream Stream, daemon Daemon, peer string) error {
	shared := &once{Stream: stream}
	defer shared.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	transport := &http.Transport{Proxy: nil, DisableCompression: true}
	defer transport.CloseIdleConnections()
	registration, ended, err := register(ctx, transport, daemon, peer)
	if err != nil {
		if errors.Is(err, errRevoked) {
			return errors.Join(err, Refuse(shared, Revoked, "this SessionBay may no longer connect"))
		}
		if errors.Is(err, errLineChanged) {
			return errors.Join(err, Refuse(shared, LineChanged, "its line in authorized_keys was changed"))
		}
		return errors.Join(err, Refuse(shared, Failed, "its daemon did not let this connection in. Its log may say why"))
	}
	if err := writeHello(shared, registration.Hello); err != nil {
		return fmt.Errorf("peer: %w", err)
	}
	mux, err := yamux.Server(shared, muxConfig())
	if err != nil {
		return fmt.Errorf("peer: %w", err)
	}
	server := &http.Server{Handler: carry(transport, daemon, registration.Secret), ReadHeaderTimeout: headerTimeout, ErrorLog: log.New(io.Discard, "", 0)}
	go func() {
		select {
		case <-ended: // the daemon stopped, or the user took the right to connect away
		case <-ctx.Done():
		}
		_ = shared.Close()
		_ = mux.Close() // waits for the reader, which the closed stream ends
	}()
	_ = server.Serve(mux) // returns when the link ended, which is how each ends
	return server.Close()
}

// register asks the daemon for a secret. ended is closed when the daemon ends the registration.
func register(ctx context.Context, transport http.RoundTripper, daemon Daemon, peer string) (Registration, <-chan struct{}, error) {
	var out Registration
	ctx, cancel := context.WithCancel(ctx)
	late := time.AfterFunc(registerTimeout, cancel)
	fail := func(err error) (Registration, <-chan struct{}, error) {
		cancel()
		return Registration{}, nil, fmt.Errorf("peer: register: %w", err)
	}
	to := "http://" + daemon.Address + ConnectPath + "?" + url.Values{"peer": {peer}}.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, to, nil)
	if err != nil {
		return fail(err)
	}
	request.Header.Set(daemon.TokenHeader, daemon.Token)
	response, err := transport.RoundTrip(request)
	if err != nil {
		return fail(err)
	}
	if response.StatusCode != http.StatusOK {
		var said struct{ Reason string }
		why := errors.New(response.Status)
		if json.NewDecoder(io.LimitReader(response.Body, maxHello)).Decode(&said) == nil {
			switch said.Reason {
			case Revoked:
				why = errRevoked
			case LineChanged:
				why = errLineChanged
			}
		}
		return fail(errors.Join(why, response.Body.Close()))
	}
	decoder := json.NewDecoder(response.Body)
	if err := decoder.Decode(&out); err != nil || out.Secret == "" {
		return fail(errors.Join(errors.New("no registration"), err, response.Body.Close()))
	}
	if !late.Stop() {
		return fail(errors.Join(context.DeadlineExceeded, response.Body.Close()))
	}
	ended := make(chan struct{})
	go func() {
		defer cancel()
		defer close(ended)
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
	}()
	return out, ended, nil
}

// carry passes the hub's requests to the daemon, those that are open to it. Whatever credential
// they bring is dropped, and the secret takes its place.
func carry(transport http.RoundTripper, daemon Daemon, secret string) http.Handler {
	return Only(Routes(), &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(&url.URL{Scheme: "http", Host: daemon.Address})
			p.Out.Host = daemon.Address
			CleanRequest(p.Out.Header, daemon.TokenHeader)
			p.Out.Header.Set(SecretHeader, secret)
		},
		Transport:     transport,
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0), // it would hold addresses of requests
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			refuse(w, http.StatusBadGateway, NotRunning, "SessionBay there does not answer")
		},
	})
}

// protocols are the WebSocket subprotocols that a request may name on its way. A browser can also
// send a token as one.
var protocols = map[string]bool{"sessionbay": true, "terminal": true}

// CleanRequest drops what a request must not carry from one machine to another: credentials, and
// what tells where a browser's page is from, which only the hub can judge.
func CleanRequest(h http.Header, credentials ...string) {
	for _, name := range append([]string{SecretHeader, "Authorization", "Cookie", "Origin", "Referer", "Forwarded", "X-Real-Ip", "Cf-Connecting-Ip"}, credentials...) {
		h.Del(name)
	}
	for name := range h {
		if strings.HasPrefix(name, "Sec-Fetch-") || strings.HasPrefix(name, "X-Forwarded-") {
			h.Del(name)
		}
	}
	const protocol = "Sec-Websocket-Protocol"
	var kept []string
	for one := range strings.SplitSeq(strings.Join(h.Values(protocol), ","), ",") {
		if one = strings.TrimSpace(one); protocols[one] {
			kept = append(kept, one)
		}
	}
	h.Del(protocol)
	if len(kept) > 0 {
		h.Set(protocol, strings.Join(kept, ", "))
	}
}
