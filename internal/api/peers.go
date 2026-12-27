package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"sync"

	"github.com/engeloded/helmyard/internal/peer"
)

// peerPattern is what a bridge says of who may use it.
var peerPattern = regexp.MustCompile(`^[0-9A-Za-z_-]{0,64}$`)

// peers are the Helmyards that are connected to this one now. Each has a secret for as long as its
// bridge holds the connection, which is in no file.
type peers struct {
	mu   sync.Mutex
	open map[[sha256.Size]byte]string // by the hash of the secret, so that no time tells of it
}

func (p *peers) add(name string) (secret string, remove func()) {
	raw := make([]byte, secretBytes)
	_, _ = rand.Read(raw) // never fails
	secret = base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(secret))
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open == nil {
		p.open = map[[sha256.Size]byte]string{}
	}
	p.open[hash] = name
	return secret, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.open, hash)
	}
}

func (p *peers) who(secret string) (name string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	name, ok = p.open[sha256.Sum256([]byte(secret))]
	return name, ok
}

// peerRoutes are those that another Helmyard may use.
func peerRoutes() map[string]bool {
	open := map[string]bool{}
	for _, route := range peer.Routes() {
		open[route] = true
	}
	return open
}

// notForPeers closes a route to other Helmyards unless it is open to them. A new route is closed.
func notForPeers(open bool, next http.HandlerFunc) http.HandlerFunc {
	if open {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if isPeer(r) {
			writeJSON(w, http.StatusForbidden, apiError{Error: "this is not open to another Helmyard", Reason: "not_forwarded"})
			return
		}
		next(w, r)
	}
}

func (s *Server) peerTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{"GET " + peer.ConnectPath: tokenOnly(s.connectPeer)}
}

// connectPeer registers a bridge. The answer stays open, and when it ends, whoever ended it, the
// secret is worth nothing any more.
func (s *Server) connectPeer(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("peer")
	if !peerPattern.MatchString(name) {
		writeError(w, r, invalidRequest("peer is not a name of a connection"))
		return
	}
	done, ok := s.gate.begin()
	if !ok {
		writeError(w, r, errDaemonStopping)
		return
	}
	defer done()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer s.gate.hold(&onClose{cancel}, false)()
	secret, remove := s.peers.add(name)
	defer remove()
	w.Header().Set("Content-Type", "application/json")
	registration := peer.Registration{Secret: secret, Hello: peer.Hello{
		Level: peer.APILevel, ServerID: s.cfg.ServerID, Name: s.cfg.ServerName, Version: s.cfg.Version, Alerts: s.cfg.Config.Alerts.Browser,
	}}
	if json.NewEncoder(w).Encode(registration) != nil || http.NewResponseController(w).Flush() != nil {
		return // the bridge has left
	}
	<-ctx.Done()
}

// onClose makes something that can be closed of what ends a context.
type onClose struct{ do func() }

func (c *onClose) Close() error { c.do(); return nil }
