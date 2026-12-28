package api

import (
	"bufio"
	"context"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/helmyard/internal/access"
	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/remote"
)

// A tunnel of Cloudflare is open to the whole internet. It leads to a socket of its own, never to the daemon's
// port, so that what came through it is known for certain. On this socket every request needs a valid
// token of Cloudflare Access before anything else is looked at, and then a login as everywhere.

// bareFor is how long the user is warned of a request that came without Access.
const bareFor = 24 * time.Hour

const refusedTunnel = "not allowed here"

type tokenChecker interface {
	Check(r *http.Request) (until time.Time, err error)
}

// door is all that the tunnel reaches.
type door struct {
	host, origin string // the tunnel's own, lower case
	access       tokenChecker
	next         http.Handler
	now          func() time.Time
	// bare is told that a request had no token at all. Access puts one on each that it lets through, so no
	// rule of it stands before the address.
	bare func()
}

func (d *door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	until, err := d.access.Check(r)
	if err != nil {
		if len(r.Header.Values(access.Header)) == 0 {
			d.bare()
		}
		refuseTunnel(w)
		return
	}
	// Neither a name of this machine nor any other address of it is one of the tunnel's.
	from := r.Header.Values("Origin")
	if !strings.EqualFold(r.Host, d.host) || len(from) > 1 || len(from) == 1 && !strings.EqualFold(from[0], d.origin) {
		refuseTunnel(w)
		return
	}
	// Nothing goes on for longer than the token that it came with.
	left := until.Sub(d.now())
	ctx, cancel := context.WithTimeout(r.Context(), left)
	defer cancel()
	r = r.Clone(ctx)
	access.Strip(r.Header)
	d.next.ServeHTTP(&endingWriter{w, left}, r)
}

func refuseTunnel(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusForbidden, apiError{Error: refusedTunnel})
}

// endingWriter closes a connection that was taken over, as a WebSocket is, when its time is over.
type endingWriter struct {
	http.ResponseWriter
	left time.Duration
}

func (e *endingWriter) Unwrap() http.ResponseWriter { return e.ResponseWriter }

func (e *endingWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(e.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	return &endingConn{conn, time.AfterFunc(e.left, func() { _ = conn.Close() })}, rw, nil
}

type endingConn struct {
	net.Conn
	end *time.Timer
}

func (c *endingConn) Close() error {
	c.end.Stop()
	return c.Conn.Close()
}

// TunnelHandler serves what comes through the tunnel, nil when the record has none.
func (s *Server) TunnelHandler() http.Handler { return s.tunnel }

// newTunnel is the door with a guard of its own behind it. The guard knows no credential but a browser's login:
// neither the command line, an agent's hook nor another Helmyard comes through a tunnel.
func (s *Server) newTunnel(record *remote.Record, cookie cookieCredential, api, editor, pages http.Handler) http.Handler {
	if record == nil || record.Cloudflare == nil {
		return nil
	}
	now := func() time.Time { return s.now() }
	guard := newGuard("", cookie, "", []string{record.Origin}, api, editor, pages)
	guard.peers = &peers{}
	return &door{
		host: hostOf(record.Origin), origin: strings.ToLower(record.Origin), next: guard, now: now, bare: s.tunnelWatch.bare(s),
		access: access.New(record.Cloudflare.Rule, s.cfg.AccessTransport, now),
	}
}

func hostOf(origin string) string {
	u, err := url.Parse(strings.ToLower(origin))
	if err != nil {
		return ""
	}
	return u.Host
}

// direct leaves out the address of the tunnel. At the daemon's port nobody checks a token, so a request
// there that names this address came another way than through the tunnel that Helmyard made.
func direct(origins []string, record *remote.Record) []string {
	if record == nil || record.Cloudflare == nil {
		return origins
	}
	return slices.DeleteFunc(slices.Clone(origins), func(one string) bool { return hostOf(one) == hostOf(record.Origin) })
}

// tunnelWatch remembers when a request last came without Access.
type tunnelWatch struct {
	mu   sync.Mutex
	last time.Time
}

func (t *tunnelWatch) bare(s *Server) func() {
	return func() {
		now := s.now()
		t.mu.Lock()
		known := t.isRecent(now)
		t.last = now
		t.mu.Unlock()
		if known {
			return
		}
		log.Print("api: a request came through the tunnel without a token of Cloudflare Access and was turned away")
		if s.cfg.Tell != nil {
			s.cfg.Tell(notifier.AddressEvent("Cloudflare does not guard your remote address",
				"A request came through without Cloudflare Access, and Helmyard turned it away. Look at the Access application of this address."))
		}
	}
}

func (t *tunnelWatch) isRecent(now time.Time) bool {
	return !t.last.IsZero() && now.Sub(t.last) < bareFor
}

func (t *tunnelWatch) warning(now time.Time) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.isRecent(now) {
		return ""
	}
	return "in the last 24 hours a request came through the tunnel without Cloudflare Access, and Helmyard turned it away: " +
		"look at the Access application of this address"
}
