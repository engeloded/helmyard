package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/peer"
)

// peerPattern is what a bridge says of who may use it.
var peerPattern = regexp.MustCompile(`^[0-9A-Za-z_-]{0,64}$`)

// lookAgainEvery is how long a connection can outlive a line that was deleted or changed by hand.
const lookAgainEvery = 10 * time.Second

// peers are the SessionBays that are connected to this one now. Each has a secret for as long as its
// bridge holds the connection, which is in no file.
type peers struct {
	mu   sync.Mutex
	open map[[sha256.Size]byte]connected // by the hash of the secret, so that no time tells of it
}

type connected struct {
	name string // the id of its line in authorized_keys, or empty
	end  func()
}

func (p *peers) add(name string, end func()) (secret string, remove func()) {
	raw := make([]byte, secretBytes)
	_, _ = rand.Read(raw) // never fails
	secret = base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(secret))
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open == nil {
		p.open = map[[sha256.Size]byte]connected{}
	}
	p.open[hash] = connected{name, end}
	return secret, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.open, hash)
	}
}

func (p *peers) who(secret string) (name string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	one, ok := p.open[sha256.Sum256([]byte(secret))]
	return one.name, ok
}

// names are those that are connected now, each once. nameless counts the connections through the
// user's own SSH setup, which have no line.
func (p *peers) names() (out []string, nameless int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out = []string{}
	for _, one := range p.open {
		if one.name == "" {
			nameless++
		} else if !slices.Contains(out, one.name) {
			out = append(out, one.name)
		}
	}
	slices.Sort(out)
	return out, nameless
}

// end ends the connections of a name, whose secrets are worth nothing from now on.
func (p *peers) end(name string) (ended int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for hash, one := range p.open {
		if one.name == name {
			delete(p.open, hash)
			one.end()
			ended++
		}
	}
	return ended
}

// peerRoutes are those that another SessionBay may use.
func peerRoutes() map[string]bool {
	open := map[string]bool{}
	for _, route := range peer.Routes() {
		open[route] = true
	}
	return open
}

// notForPeers closes a route to other SessionBays unless it is open to them. A new route is closed.
func notForPeers(open bool, next http.HandlerFunc) http.HandlerFunc {
	if open {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if isPeer(r) {
			writeJSON(w, http.StatusForbidden, apiError{Error: "this is not open to another SessionBay", Reason: "not_forwarded"})
			return
		}
		next(w, r)
	}
}

func (s *Server) peerTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET " + peer.ConnectPath:  tokenOnly(s.connectPeer),
		"DELETE " + peer.LeavePath: s.leavePeer,
		"GET /api/peers":           tokenOnly(s.listPeers),
		"DELETE /api/peers/{id}":   tokenOnly(s.endPeer),
	}
}

// listPeers names the SessionBays that are connected now.
func (s *Server) listPeers(w http.ResponseWriter, _ *http.Request) {
	names, nameless := s.peers.names()
	writeJSON(w, http.StatusOK, map[string]any{"connected": names, "own_ssh": nameless})
}

// endPeer ends the connections of one. The command line takes its line out of authorized_keys first,
// and without that connectPeer lets nobody in.
func (s *Server) endPeer(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]int{"ended": s.peers.end(r.PathValue("id"))})
}

// leavePeer gives up the right of the SessionBay that asks to connect, and of no other. It ends the
// connection itself.
func (s *Server) leavePeer(w http.ResponseWriter, r *http.Request) {
	name, ok := r.Context().Value(peerKey{}).(string)
	if !ok {
		writeJSON(w, http.StatusForbidden, apiError{Error: "this is for a connected SessionBay"})
		return
	}
	if name != "" {
		// It let itself in with a line that is as it should be. Another one with its id may be a login key.
		file := authkeys.Path(s.cfg.Home)
		_, err := authkeys.RemoveWhere(file, func(e authkeys.Entry) bool { return e.ID == name && e.Problem == "" })
		if err != nil {
			writeError(w, r, err)
			return
		}
		left, err := authkeys.List(file)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if slices.ContainsFunc(left, func(e authkeys.Entry) bool { return e.ID == name }) {
			writeJSON(w, http.StatusConflict, apiError{Error: "a line with this id was changed by hand and stays: sessionbay peers there says how to remove it"})
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// allowed says why this peer may not connect, nil when it may: it needs its line in authorized_keys,
// and the line must allow nothing but the bridge. That SSH started the bridge proves neither, since a
// login that was let in before can go on to start more.
func (s *Server) allowed(name string) error {
	if name == "" { // the user's own SSH setup, which opens a shell anyway
		return nil
	}
	return authkeys.Allows(authkeys.Path(s.cfg.Home), name)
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
	defer s.gate.hold(&onClose{cancel}, "")()
	secret, remove := s.peers.add(name, cancel)
	defer remove()
	// Only after it is registered. Who takes the right away removes the line first and then ends what is
	// registered, so one of the two always sees the other.
	switch err := s.allowed(name); {
	case errors.Is(err, authkeys.ErrNone):
		writeJSON(w, http.StatusForbidden, apiError{Error: "this SessionBay may no longer connect", Reason: peer.Revoked})
		return
	case errors.Is(err, authkeys.ErrChanged):
		writeJSON(w, http.StatusForbidden, apiError{Error: "the line of this SessionBay in authorized_keys was changed", Reason: peer.LineChanged})
		return
	case err != nil:
		writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	registration := peer.Registration{Secret: secret, Hello: s.hello()}
	if json.NewEncoder(w).Encode(registration) != nil || http.NewResponseController(w).Flush() != nil {
		return // the bridge has left
	}
	// The line can also be deleted or changed by hand.
	look := time.NewTicker(s.lookAgain)
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
			if s.allowed(name) != nil {
				return
			}
		}
	}
}

// hello is what this SessionBay says of itself to another.
func (s *Server) hello() peer.Hello {
	return peer.Hello{Level: peer.APILevel, ServerID: s.cfg.ServerID, Name: s.cfg.ServerName, Version: s.cfg.Version,
		Alerts: s.cfg.Config.Alerts.Browser, MissingHooks: s.missingHooks()}
}

// onClose makes something that can be closed of what ends a context.
type onClose struct{ do func() }

func (c *onClose) Close() error { c.do(); return nil }
