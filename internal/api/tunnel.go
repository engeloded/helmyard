package api

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/remote"
)

// A tunnel of Cloudflare is open to the whole internet. It leads to a socket of its own, never to the daemon's
// port, so that what came through it is known for certain. On this socket every request needs a valid
// token of Cloudflare Access before anything else is looked at, and then a login as everywhere.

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
	life := tokenLife{until: until, now: d.now, end: time.Now().Add(until.Sub(d.now()))}
	ctx, cancel := context.WithDeadline(r.Context(), life.end)
	defer cancel()
	// A body that comes slowly is not read to its end after that, and what it asks for is not done.
	_ = http.NewResponseController(w).SetReadDeadline(life.end)
	r = r.Clone(ctx)
	access.Strip(r.Header)
	d.next.ServeHTTP(&endingWriter{w, life}, r)
}

// tokenLife is how long a token still counts. end is on the clock that nobody sets, which can stand still while
// the machine sleeps, and until on the clock of the wall: whichever comes first.
type tokenLife struct {
	until, end time.Time
	now        func() time.Time
}

func (t tokenLife) left() time.Duration { return min(time.Until(t.end), t.until.Sub(t.now())) }

func refuseTunnel(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusForbidden, apiError{Error: refusedTunnel})
}

// endingWriter closes a connection that was taken over, as a WebSocket is, when its time is over.
type endingWriter struct {
	http.ResponseWriter
	life tokenLife
}

func (e *endingWriter) Unwrap() http.ResponseWriter { return e.ResponseWriter }

func (e *endingWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(e.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	ending := &endingConn{Conn: conn, closed: make(chan struct{})}
	go ending.endWith(e.life)
	return ending, rw, nil
}

type endingConn struct {
	net.Conn
	once   sync.Once
	closed chan struct{}
}

// lifeEvery is how soon after a sleep of the machine an old connection ends.
const lifeEvery = 30 * time.Second

func (c *endingConn) endWith(life tokenLife) {
	for left := life.left(); left > 0; left = life.left() {
		select {
		case <-c.closed:
			return
		case <-time.After(min(left, lifeEvery)):
		}
	}
	_ = c.Close()
}

func (c *endingConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// TunnelHandler serves what comes through the tunnel, nil when the record has none.
func (s *Server) TunnelHandler() http.Handler { return s.tunnel }

// newTunnel is the door with a guard of its own behind it. The guard knows no credential but a browser's login:
// neither the command line, an agent's hook nor another SessionBay comes through a tunnel.
func (s *Server) newTunnel(record *remote.Record, cookie cookieCredential, api, editor, pages http.Handler) http.Handler {
	if record == nil || record.Cloudflare == nil {
		return nil
	}
	now := func() time.Time { return s.now().Round(0) } // the clock of the wall, which goes on while the machine sleeps
	guard := newGuard("", cookie, "", []string{record.Origin}, api, editor, pages)
	guard.peers, guard.adopt = &peers{}, s.adoptLogin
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
// there that names this address came another way than through the tunnel that SessionBay made.
func direct(origins []string, record *remote.Record) []string {
	if record == nil || record.Cloudflare == nil {
		return origins
	}
	return slices.DeleteFunc(slices.Clone(origins), func(one string) bool { return hostOf(one) == hostOf(record.Origin) })
}
