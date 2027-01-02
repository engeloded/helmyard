package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	tokenHeader = "X-SessionBay-Token"
	// A browser cannot set a header on a WebSocket, so the token comes as a second
	// subprotocol there. It is never echoed: the server answers with the first one only.
	tokenProtocol = "sessionbay-token."
)

// tokenCredential is the command line's. It never reaches a browser.
type tokenCredential string

func (t tokenCredential) Check(r *http.Request) bool {
	got := r.Header.Get(tokenHeader)
	if got == "" && websocket.IsWebSocketUpgrade(r) {
		for _, protocol := range websocket.Subprotocols(r) {
			if value, ok := strings.CutPrefix(protocol, tokenProtocol); ok {
				got = value
				break
			}
		}
	}
	return got != "" && t != "" && subtle.ConstantTimeCompare([]byte(got), []byte(t)) == 1
}

// cookieCredential is a logged-in browser's.
type cookieCredential struct {
	name string
	here func(*http.Request) bool // browsers log in at the host it names
	own  func(*http.Request) bool // the Origin is the app's own
	use  func(hash string) (login string, err error)
	over func(login string) bool // it has ended since
}

// login is the login that the request proves, "" without one.
//
// A browser sends the cookie along whichever page asks, and does not tell the ports of one
// host apart. So a request that changes something, and a WebSocket, which no rule of the
// browser keeps from other sites, must also say that it comes from the app's own page.
//
// At a name that others know the cookie counts for nothing: the browser would also send it to
// a page of another port. Only the user can lift that, with allowed_origins or with an address
// on the network to listen at.
func (c cookieCredential) login(r *http.Request) string {
	if !c.here(r) {
		return ""
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return ""
	}
	if (!reads(r) || websocket.IsWebSocketUpgrade(r)) && !c.own(r) {
		return ""
	}
	// Another port of this host can have set one of the same name.
	for _, hash := range loginHashes(r, c.name) {
		login, err := c.use(hash)
		if err == nil {
			return login
		}
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("api: %v", err)
		}
	}
	return ""
}

// loginHashes are those of the logins that the request's cookies name, valid or not.
func loginHashes(r *http.Request, cookieName string) []string {
	var hashes []string
	for _, cookie := range r.CookiesNamed(cookieName) {
		if len(cookie.Value) == secretLength {
			hashes = append(hashes, hashSecret(cookie.Value))
		}
	}
	return hashes
}

func reads(r *http.Request) bool { return r.Method == http.MethodGet || r.Method == http.MethodHead }

type loginKey struct{}

func withLogin(r *http.Request, login string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), loginKey{}, login))
}

// loginOf is the login that let the request in, "" when it was the token.
func loginOf(r *http.Request) string {
	login, _ := r.Context().Value(loginKey{}).(string)
	return login
}

var errLoginEnded = errors.New("api: the login ended before the request had come in")

// asBrowser is the request of a logged-in browser. Its body can come long after its head, from which the
// login was read. When the login has ended by then the body fails at its end, for every route: so nobody
// who was logged out goes on with what was begun.
func (c cookieCredential) asBrowser(r *http.Request, login string) *http.Request {
	r = withLogin(r, login)
	if r.Body != nil && r.Body != http.NoBody {
		r.Body = &browserBody{ReadCloser: r.Body, isOver: func() bool { return c.over(login) }}
	}
	return r
}

type browserBody struct {
	io.ReadCloser
	isOver func() bool
	whole  atomic.Bool // it came to its end while the login was good
}

func (b *browserBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if !errors.Is(err, io.EOF) {
		return n, err
	}
	if b.isOver() {
		return 0, errLoginEnded
	}
	b.whole.Store(true)
	return n, err
}

type peerKey struct{}

func withPeer(r *http.Request, peer string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), peerKey{}, peer))
}

// isPeer reports that another SessionBay asks. It has no login, as the command line has none, but is
// not the command line.
func isPeer(r *http.Request) bool { return r.Context().Value(peerKey{}) != nil }

// draftRoute is where an agent's hook reports what it writes. The hook
// holds no token, but the secret of its session.
var draftRoute = regexp.MustCompile("^" + chat.DraftPath("([0-9a-zA-Z-]+)") + "$")

// reportRoute is where the plugin in an agent says what it runs with, with a secret of its own.
var reportRoute = regexp.MustCompile("^" + claudemod.Path("([0-9a-zA-Z-]+)") + "$")

// guard admits a request that names this machine or an allowed origin, comes from no other
// site, and carries a credential. It keeps a page of another site from driving the daemon,
// also one whose name was made to point here.
type guard struct {
	token   tokenCredential
	cookie  cookieCredential
	drafts  chat.DraftKey
	peers   *peers
	private string          // this machine's name for browsers, which nobody else knows
	origins map[string]bool // whole origins, lower case
	hosts   map[string]bool // their hosts
	// check is the check of an address that runs now, nil at any other time.
	check *atomic.Pointer[remote.Check]
	// shut reports that a request comes by an address that is closed for now, nil without such a one.
	shut func(*http.Request) bool
	// They are apart, so that what is open for the pages cannot open a route of the API or the
	// editor.
	api, editor, pages http.Handler
}

func newGuard(token string, cookie cookieCredential, private string, allowed []string, api, editor, pages http.Handler) *guard {
	g := &guard{token: tokenCredential(token), cookie: cookie, private: private, origins: map[string]bool{}, hosts: map[string]bool{}, api: api, editor: editor, pages: pages}
	g.cookie.own = g.own
	g.cookie.here = func(r *http.Request) bool { return g.here(r.Host) || ownIP(r) != nil }
	for _, origin := range allowed {
		if u, err := url.Parse(strings.ToLower(origin)); err == nil && u.Host != "" {
			g.origins[u.Scheme+"://"+u.Host] = true
			g.hosts[u.Host] = true
		}
	}
	return g
}

func (g *guard) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The request is sorted here, once, by the path that a cleaning would give.
	clean := path.Clean("/" + r.URL.Path)
	next := g.pages
	isAPI, isEditor := within(clean, "/api"), within(clean, editor.BasePath)
	if isAPI {
		next = g.api
		w.Header().Set("Cache-Control", "no-store")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// A link to elsewhere must not tell the private name.
	w.Header().Set("Referrer-Policy", "no-referrer")
	// The address that is checked is not allowed yet. Nothing but the answer to the check goes out.
	if check := g.checking(); check != nil && isAPI {
		if answer := check.Answer(r); answer != "" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, answer)
			return
		}
	}
	if g.shut != nil && g.shut(r) {
		writeJSON(w, http.StatusForbidden, apiError{Error: remote.RefusedHost})
		return
	}
	onNetwork := ownIP(r) != nil
	if !onNetwork && !g.host(r.Host) || !g.origin(r.Header.Get("Origin")) && !(onNetwork && g.own(r)) {
		if !isAPI && !isEditor && reads(r) {
			refusePage(w)
			return
		}
		writeJSON(w, http.StatusForbidden, apiError{Error: remote.RefusedHost})
		return
	}
	// Who says to be another SessionBay is that or nobody, whatever else the request brings.
	if secret := r.Header.Get(peer.SecretHeader); secret != "" {
		name, ok := g.peers.who(secret)
		if !ok || !isAPI {
			writeJSON(w, http.StatusUnauthorized, apiError{Error: "not a connected SessionBay"})
			return
		}
		next.ServeHTTP(w, withPeer(r, name))
		return
	}
	if isEditor {
		g.serveEditor(w, r, clean)
		return
	}
	// What is open without a credential is this list and nothing else.
	switch {
	case r.Method == http.MethodPost && (isOwnDraft(g.drafts, r) || isOwnReport(g.drafts, r)): // an agent's hook
		next.ServeHTTP(w, r)
		return
	case !isAPI && reads(r): // files that are the same for everybody
		next.ServeHTTP(w, r)
		return
	case r.URL.Path == loginPath && r.Method == http.MethodPost:
		if !g.cookie.here(r) {
			writeJSON(w, http.StatusForbidden, apiError{Error: `browsers cannot log in at this address: open the link that "sessionbay login" prints`})
			return
		}
		// Also with a credential: no other page may log a browser in.
		if !g.own(r) {
			writeJSON(w, http.StatusForbidden, apiError{Error: "log in from the app's own page"})
			return
		}
		next.ServeHTTP(w, r)
		return
	}
	if g.token.Check(r) {
		next.ServeHTTP(w, r)
		return
	}
	if login := g.cookie.login(r); login != "" {
		next.ServeHTTP(w, g.cookie.asBrowser(r, login))
		return
	}
	// That it is there is all that anybody learns.
	if r.URL.Path == "/api/healthz" && reads(r) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	writeJSON(w, http.StatusUnauthorized, apiError{Error: remote.RefusedLogin})
}

func (g *guard) checking() *remote.Check {
	if g.check == nil {
		return nil
	}
	return g.check.Load()
}

func within(clean, root string) bool { return clean == root || strings.HasPrefix(clean, root+"/") }

// serveEditor lets in browsers that are logged in, for every method. The command line's token
// does not count: it has no business there.
func (g *guard) serveEditor(w http.ResponseWriter, r *http.Request, clean string) {
	if r.URL.Path != clean && r.URL.Path != clean+"/" {
		http.NotFound(w, r)
		return
	}
	login := g.cookie.login(r)
	if login == "" {
		refuseEditor(w)
		return
	}
	g.editor.ServeHTTP(w, g.cookie.asBrowser(r, login))
}

// own reports that the request comes from a page of the app itself: of an allowed origin, or
// of the very address it was sent to. Any other port of this machine is somebody else's.
func (g *guard) own(r *http.Request) bool {
	origin := strings.ToLower(r.Header.Get("Origin"))
	return origin != "" && (g.origins[origin] || origin == "http://"+strings.ToLower(r.Host))
}

// here reports that browsers log in at this host: the private name, on any port since a tunnel
// can have another one, or the host of an allowed origin.
func (g *guard) here(value string) bool {
	value = strings.ToLower(value)
	return g.hosts[value] || g.private != "" && hostname(value) == g.private
}

func hostname(value string) string {
	host, _, err := net.SplitHostPort(value)
	if err != nil {
		return strings.Trim(value, "[]")
	}
	return host
}

// loopback knows the names of this machine that everybody knows. The command line uses them.
func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || host == "sessionbay.localhost" || ip != nil && ip.IsLoopback()
}

func (g *guard) host(value string) bool {
	return g.here(value) || loopback(hostname(strings.ToLower(value)))
}

// isOwnDraft reports whether the agent of the session that the path names asks.
func isOwnDraft(key chat.DraftKey, r *http.Request) bool {
	path := draftRoute.FindStringSubmatch(r.URL.Path)
	return path != nil && isLocalProcess(r) && key.Proves(path[1], r.Header.Get(chat.DraftHeader))
}

// isOwnReport is isOwnDraft for what the agent runs with.
func isOwnReport(key chat.DraftKey, r *http.Request) bool {
	path := reportRoute.FindStringSubmatch(r.URL.Path)
	return path != nil && isLocalProcess(r) && key.ProvesSettings(path[1], r.Header.Get(claudemod.Header))
}

// isLocalProcess reports whether a program on this computer asks. A browser names an Origin or
// a site, and most tunnels say for whom they ask. One that does not looks like a local program, so
// this is no proof.
func isLocalProcess(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	peer := net.ParseIP(host)
	if err != nil || peer == nil || !peer.IsLoopback() || !loopback(hostname(strings.ToLower(r.Host))) {
		return false
	}
	for _, name := range []string{"Origin", "Sec-Fetch-Site", "X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded", "Cf-Connecting-Ip"} {
		if r.Header.Get(name) != "" {
			return false
		}
	}
	return true
}

// origin accepts none, which is what clients other than browsers send.
func (g *guard) origin(value string) bool {
	if value == "" || g.origins[strings.ToLower(value)] {
		return true
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return loopback(host) || g.private != "" && host == g.private
}
