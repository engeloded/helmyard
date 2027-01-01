package api

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/servers"
	"github.com/engeloded/sessionbay/internal/store"
)

// Servers is what the API needs of servers.Hub.
type Servers interface {
	Status() []servers.Status
	Add(store.Server) error
	EnrollInteractive(ctx context.Context, opts servers.EnrollmentOptions) (servers.Status, error)
	Remove(ctx context.Context, key string) (left bool, err error)
	Reconnect(key string) error
	Open(key string, anyLevel bool) (http.RoundTripper, error)
}

const (
	serversPath = "/api/servers"
	maxLabel    = 60
)

// serverTable has the servers, and each route that is passed on to one, by itself. So no address
// that a page makes up reaches a server.
func (s *Server) serverTable() map[string]http.HandlerFunc {
	if s.cfg.Servers == nil {
		return nil
	}
	table := map[string]http.HandlerFunc{
		"GET " + serversPath:                          s.listServers,
		"POST " + serversPath:                         tokenOnly(s.addServer),
		"GET " + serversPath + "/enroll/ws":           s.enrollServerWS,
		"DELETE " + serversPath + "/{server}":         s.removeServer,
		"POST " + serversPath + "/{server}/reconnect": s.reconnectServer,
	}
	for _, route := range peer.Forwarded() {
		method, path, _ := strings.Cut(route, " ")
		table[method+" "+serversPath+"/{server}"+path] = s.forward
	}
	return table
}

func (s *Server) listServers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"self": s.hello(), "items": s.cfg.Servers.Status()})
}

// addServer is the last step of "sessionbay servers add", which has tried the connection.
func (s *Server) addServer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key        string `json:"key"`
		ServerID   string `json:"server_id"`
		Name       string `json:"name"`
		Address    string `json:"address"`
		Credential string `json:"credential"`
	}
	if !readBody(w, r, &in) {
		return
	}
	switch {
	case !servers.ValidKey(in.Key), !peer.ServerIDPattern.MatchString(in.ServerID), !servers.ValidAddress(in.Address),
		in.Credential != store.CredentialOwnKey && in.Credential != store.CredentialUserSSH:
		writeError(w, r, invalidRequest("this is no server"))
		return
	case in.Name == "" || in.Name != peer.Plain(in.Name, maxLabel):
		writeError(w, r, invalidRequest("the name has to be one line of up to 60 characters"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	err := s.cfg.Servers.Add(store.Server{Key: in.Key, ServerID: in.ServerID, Name: in.Name, Transport: store.TransportSSH, Address: in.Address, Credential: in.Credential})
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// removeServer says whether the other machine was told too.
func (s *Server) removeServer(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	left, err := s.cfg.Servers.Remove(ctx, r.PathValue("server"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"left": left})
}

func (s *Server) reconnectServer(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.Servers.Reconnect(r.PathValue("server")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// forward passes a request on to a server, and its answer back. The answer arrives at the address
// of this SessionBay, whose login gives a shell. So what another machine says is data and nothing
// else: it can set no cookie, lead nowhere, and be no page.
func (s *Server) forward(w http.ResponseWriter, r *http.Request) {
	prefix := serversPath + "/" + r.PathValue("server")
	through, err := s.cfg.Servers.Open(r.PathValue("server"), peer.ForAnyLevel(strings.TrimPrefix(r.URL.Path, prefix)))
	if err != nil {
		writeError(w, r, err)
		return
	}
	socket := websocket.IsWebSocketUpgrade(r)
	if socket {
		done, ok := s.gate.begin()
		if !ok {
			writeError(w, r, errDaemonStopping)
			return
		}
		defer done()
		held := &heldWriter{ResponseWriter: w, hold: func(c net.Conn) func() { return s.hold(r, c) }}
		defer held.release()
		w = held
	} else if !reads(r) {
		// Its body can still be on its way when the login ends.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer s.hold(r, &canceler{cancel})()
		if s.hasEnded(r) { // before anything was sent
			writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
			return
		}
		r = r.WithContext(ctx)
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			// The escaped path too: an id could hold an escaped slash.
			p.Out.URL = &url.URL{Scheme: "http", Host: "server", RawQuery: p.In.URL.RawQuery,
				Path: strings.TrimPrefix(p.In.URL.Path, prefix), RawPath: strings.TrimPrefix(p.In.URL.RawPath, prefix)}
			p.Out.Host = "server"
			peer.CleanRequest(p.Out.Header, tokenHeader)
		},
		Transport:      finalAnswers{through},
		FlushInterval:  -1,
		ModifyResponse: func(res *http.Response) error { return onlyData(res, socket) },
		ErrorLog:       log.New(io.Discard, "", 0), // it would hold addresses of requests
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			switch {
			case errors.Is(err, errLoginEnded), s.wasCutOff(r):
				// The other side did not get all of it, so nothing was done.
				writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
			case errors.Is(err, errNotData):
				writeJSON(w, http.StatusBadGateway, apiError{Error: "the server gave an answer that is not passed on", Reason: "server_answer"})
			case reads(r):
				writeJSON(w, http.StatusBadGateway, apiError{Error: "the connection to the server was lost", Reason: "server_lost"})
			default:
				writeJSON(w, http.StatusBadGateway, apiError{Error: "the connection to the server was lost. It may have been done", Reason: "server_unclear"})
			}
		},
	}
	proxy.ServeHTTP(w, r)
}

// wasCutOff reports that the login ended before the whole body had come.
func (s *Server) wasCutOff(r *http.Request) bool {
	body, ok := r.Body.(*browserBody)
	return ok && !body.whole.Load() && s.hasEnded(r)
}

// errNotData refuses an answer that a browser could take for more than data.
var errNotData = errors.New("api: a server's answer is not data")

// dataTypes are what an answer of another server can be, and what it is then called here.
var dataTypes = map[string]string{
	"application/json": "application/json", "text/plain": "text/plain; charset=utf-8",
	"image/png": "image/png", "image/jpeg": "image/jpeg", "image/gif": "image/gif", "image/webp": "image/webp",
}

// finalAnswers leaves of what a server says the answer alone. The proxy would pass on the headers of
// a 1xx before it, and of the trailers after it, and nobody looks at those.
type finalAnswers struct{ http.RoundTripper }

func (f finalAnswers) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := f.RoundTripper.RoundTrip(r.WithContext(untraced{r.Context()}))
	if err != nil {
		return nil, err
	}
	// A copy, since the trailers are written into the original once its body has ended.
	alone := *res
	alone.Trailer = nil
	return &alone, nil
}

// untraced hides the trace through which the proxy hears of a 1xx.
type untraced struct{ context.Context }

func (untraced) Value(any) any { return nil }

func onlyData(res *http.Response, socket bool) error {
	if res.StatusCode == http.StatusSwitchingProtocols {
		if !socket || !strings.EqualFold(res.Header.Get("Upgrade"), "websocket") {
			return errNotData
		}
		keep(res, "Connection", "Upgrade", "Sec-Websocket-Accept", "Sec-Websocket-Protocol")
		return nil
	}
	// A redirect leads elsewhere, and "not logged in" would be taken for this SessionBay's word.
	if res.StatusCode >= 300 && res.StatusCode < 400 || res.StatusCode == http.StatusUnauthorized {
		return errNotData
	}
	kind := ""
	if res.ContentLength != 0 {
		// Of several types a browser takes the last, so there must be one.
		types := res.Header.Values("Content-Type")
		if len(types) != 1 {
			return errNotData
		}
		said, _, err := mime.ParseMediaType(types[0])
		if err != nil || dataTypes[said] == "" {
			return errNotData
		}
		kind = dataTypes[said]
	}
	keep(res, "Content-Length", "Retry-After")
	if kind != "" {
		res.Header.Set("Content-Type", kind)
	}
	res.Header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	return nil
}

// keep drops all other headers, and all but the first of the same name. Those of the guard are set already.
func keep(res *http.Response, names ...string) {
	kept := http.Header{}
	for _, name := range names {
		if value := res.Header.Get(name); value != "" {
			kept.Set(name, value)
		}
	}
	res.Header, res.Trailer = kept, nil
}

// heldWriter has the connection of a WebSocket that is passed on closed with the others: at the end
// of the daemon, and when its browser logs out.
type heldWriter struct {
	http.ResponseWriter
	hold func(net.Conn) func()

	mu  sync.Mutex
	let func()
}

func (h *heldWriter) Unwrap() http.ResponseWriter { return h.ResponseWriter }

func (h *heldWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(h.ResponseWriter).Hijack()
	if err == nil {
		h.mu.Lock()
		h.let = h.hold(conn)
		h.mu.Unlock()
	}
	return conn, rw, err
}

func (h *heldWriter) release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.let != nil {
		h.let()
	}
}
