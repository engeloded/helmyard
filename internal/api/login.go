package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/legacy"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	loginPath = "/api/login"

	// A code is short, since a person may type it, and so lives shortly.
	codeLifetime = 10 * time.Minute
	codeLength   = 12 // of 5 bits each
	maxCodes     = 5
	// maxWrong is how many wrong codes a minute may bring before the next ones are answered
	// with 429. The right one is always let in, or anybody could keep the user out. What
	// makes guessing hopeless is the code's length.
	maxWrong    = 10
	wrongWindow = time.Minute

	secretBytes  = 32
	secretLength = 43 // of the bytes above in base64

	// cookieAge is the longest that browsers allow. The ledger ends a login that is not
	// used, and much earlier; the cookie need not be sent anew for each use.
	cookieAge = 400 * 24 * time.Hour
)

// crockford has no letter that looks like a digit.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

type loginCode struct {
	text string
	ends time.Time
	by   string // the login that made it, "" for the command line
}

// loginCodes are the codes that are open. They are kept in memory only.
type loginCodes struct {
	// mu is also held while a login is added or all are ended, so that no code from before a
	// logout makes a login after it.
	mu    sync.Mutex
	now   func() time.Time
	open  []loginCode // oldest first
	wrong []time.Time
}

// add makes a code. The oldest of the same maker goes when there are too many: the user wants the new one.
// Nobody pushes out the code of another, or a stolen login could keep the user from logging in a device.
func (c *loginCodes) add(by string) loginCode {
	raw := make([]byte, codeLength)
	_, _ = rand.Read(raw) // never fails
	for i, b := range raw {
		raw[i] = crockford[int(b)%len(crockford)]
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropOld()
	code := loginCode{string(raw), c.now().Add(codeLifetime).UTC(), by}
	c.open = append(c.open, code)
	same := func(one loginCode) bool { return one.by == by }
	made := 0
	for _, one := range c.open {
		if same(one) {
			made++
		}
	}
	if made > maxCodes {
		oldest := slices.IndexFunc(c.open, same)
		c.open = slices.Delete(c.open, oldest, oldest+1)
	}
	return code
}

func (c *loginCodes) dropOld() {
	now := c.now()
	c.open = slices.DeleteFunc(c.open, func(code loginCode) bool { return !now.Before(code.ends) })
}

// take uses a code up. wait is above zero when there were too many wrong ones. The caller holds mu.
func (c *loginCodes) take(text string) (by string, ok bool, wait time.Duration) {
	now := c.now()
	c.dropOld()
	text = typed(text)
	for i, code := range c.open {
		if subtle.ConstantTimeCompare([]byte(code.text), []byte(text)) == 1 {
			c.open = slices.Delete(c.open, i, i+1)
			return code.by, true, 0
		}
	}
	c.wrong = slices.DeleteFunc(c.wrong, func(at time.Time) bool { return now.Sub(at) >= wrongWindow })
	if len(c.wrong) >= maxWrong {
		return "", false, c.wrong[0].Add(wrongWindow).Sub(now)
	}
	c.wrong = append(c.wrong, now)
	return "", false, 0
}

// typed is the code that a person meant.
func typed(text string) string {
	return strings.NewReplacer(" ", "", "-", "", "O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(text))
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// cookieName has the port, since browsers share a host's cookies between its ports.
func (s *Server) cookieName() string { return "sessionbay-" + s.cfg.Port }

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, value string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: value, Path: "/", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		// The daemon itself speaks http; https is a tunnel in front of it.
		Secure: strings.HasPrefix(strings.ToLower(r.Header.Get("Origin")), "https://"),
	})
}

func (s *Server) adopting(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.adoptLogin(w, r)
		next.ServeHTTP(w, r)
	})
}

// adoptLogin takes the login that a browser holds under the earlier name, once: the browser gets it
// under today's name and loses the earlier one.
func (s *Server) adoptLogin(w http.ResponseWriter, r *http.Request) {
	name, earlier := s.cookieName(), legacy.CookieName(s.cfg.Port)
	old, err := r.Cookie(earlier)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: earlier, Path: "/", MaxAge: -1})
	if _, err := r.Cookie(name); err == nil {
		return
	}
	lines := r.Header["Cookie"]
	for i := range lines {
		lines[i] = strings.Replace(lines[i], earlier+"=", name+"=", 1)
	}
	s.setCookie(w, r, old.Value, int(cookieAge/time.Second))
}

// StripCookie removes the login from a request that goes on to another program, and leaves
// every other cookie as it was sent.
func (s *Server) StripCookie(r *http.Request) {
	var kept []string
	for _, line := range r.Header["Cookie"] {
		parts := slices.DeleteFunc(strings.Split(line, ";"), func(part string) bool {
			name, _, _ := strings.Cut(part, "=")
			return strings.TrimSpace(name) == s.cookieName()
		})
		if line = strings.TrimSpace(strings.Join(parts, ";")); line != "" {
			kept = append(kept, line)
		}
	}
	if len(kept) == 0 {
		r.Header.Del("Cookie")
		return
	}
	r.Header["Cookie"] = kept
}

// commandLine refuses a browser and another SessionBay what only the holder of the token may do.
func commandLine(w http.ResponseWriter, r *http.Request) bool {
	if loginOf(r) == "" && !isPeer(r) {
		return true
	}
	writeJSON(w, http.StatusForbidden, apiError{Error: "only the command line may do this"})
	return false
}

// loginCode makes a code and the links that carry it. It stands behind the #, which a
// browser sends to no server. With an origin there is one link, and the squares of its QR code.
//
// A logged-in browser gets one too, for an address that a phone can open. That gives it no new power,
// since a login is a shell, but it could stay when its own login is ended: so a code ends with the
// login that made it, and each login is told to the others.
func (s *Server) loginCode(w http.ResponseWriter, r *http.Request) {
	if isPeer(r) {
		commandLine(w, r)
		return
	}
	var body struct {
		Origin string `json:"origin"`
	}
	if !readBody(w, r, &body) {
		return
	}
	by, origin := loginOf(r), strings.ToLower(body.Origin)
	if by != "" && origin == "" {
		commandLine(w, r)
		return
	}
	s.firstLook(r.Context())
	if origin != "" && !slices.Contains(remote.HTTPS(s.origins()), origin) {
		writeError(w, r, invalidRequest("SessionBay is not reached at this address over https"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	code := s.codes.add(by)
	if origin != "" {
		link := loginLink(origin, code)
		squares, err := remote.Squares(link)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": code.text, "expires_at": code.ends, "links": []string{link}, "squares": squares})
		return
	}
	links := []string{}
	for _, origin := range s.loginOrigins() {
		links = append(links, loginLink(origin, code))
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code.text, "expires_at": code.ends, "links": links, "waits_for": s.waitsFor()})
}

func loginLink(origin string, code loginCode) string {
	return strings.ToLower(origin) + "/login#code=" + code.text
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
		// Name is what the browser calls itself, for the list of devices.
		Name string `json:"name"`
	}
	if !readBody(w, r, &body) {
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.codes.mu.Lock()
	defer s.codes.mu.Unlock()
	by, ok, wait := s.codes.take(body.Code)
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait/time.Second)+1))
		writeJSON(w, http.StatusTooManyRequests, apiError{Error: "too many wrong codes: wait a minute", Reason: "too_many_codes"})
		return
	}
	if !ok || by != "" && !s.stillIn(by) {
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "this code is wrong, used or too old", Reason: "bad_code"})
		return
	}
	raw := make([]byte, secretBytes)
	_, _ = rand.Read(raw) // never fails
	secret := base64.RawURLEncoding.EncodeToString(raw)
	// The browser forgets the cookie it had, and nobody could end that login by hand.
	id, name := uuid.NewString(), deviceName(body.Name)
	replaced, err := s.cfg.Store.AddLogin(id, name, hashSecret(secret), loginHashes(r, s.cookieName())...)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// Also of one that replaces its own login: whoever has a stolen cookie could send that, and be unseen.
	if s.cfg.Tell != nil {
		s.cfg.Tell(notifier.DeviceEvent(id, name, len(replaced) > 0))
	}
	s.setCookie(w, r, secret, int(cookieAge/time.Second))
	w.WriteHeader(http.StatusNoContent)
	if len(replaced) > 0 {
		// The browser has the new cookie first, with which its other pages connect again.
		_ = http.NewResponseController(w).Flush() // it has left when this fails
		s.closeLogins(replaced...)
	}
}

// checkLogin says whether this browser is logged in; the token is no browser's.
func (s *Server) checkLogin(w http.ResponseWriter, r *http.Request) {
	if loginOf(r) == "" {
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// logout ends this browser's login and closes its WebSockets.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	login := loginOf(r)
	if login == "" {
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	// One that was ended since the guard looked is what was asked for.
	if err := s.deleteLogin(login); err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, r, err)
		return
	}
	s.closeLogins(login)
	s.setCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// deleteLogin waits for a login that is being made, so that none is made with a code of this one after it.
func (s *Server) deleteLogin(id string) error {
	s.codes.mu.Lock()
	defer s.codes.mu.Unlock()
	return s.cfg.Store.DeleteLogin(id)
}

// logoutAll ends every browser's login and every open code.
func (s *Server) logoutAll(w http.ResponseWriter, r *http.Request) {
	if !commandLine(w, r) {
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.codes.mu.Lock()
	defer s.codes.mu.Unlock()
	s.codes.open = nil
	ended, err := s.cfg.Store.DeleteLogins()
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.gate.closeBrowsers()
	if s.browser != nil {
		s.browser.CloseLogins()
	}
	writeJSON(w, http.StatusOK, map[string]int64{"ended": ended})
}

// hold has a WebSocket closed when the server stops or, if it is a browser's, when its login ends.
// One that was let in just before a logout, or before its address was closed, is held only after it, so both are
// looked at once more.
func (s *Server) hold(r *http.Request, c io.Closer) (release func()) {
	login := loginOf(r)
	release = s.gate.hold(c, login)
	if login != "" && !s.stillIn(login) || s.isShut(r) {
		_ = c.Close()
	}
	return release
}

// stillIn says no as well when the ledger cannot tell.
func (s *Server) stillIn(login string) bool {
	there, err := s.cfg.Store.HasLogin(login)
	if err != nil {
		log.Printf("api: %v", err)
	}
	return there
}

// hasEnded reports that the browser that asks was logged out since the request came in.
func (s *Server) hasEnded(r *http.Request) bool {
	login := loginOf(r)
	return login != "" && !s.stillIn(login)
}

// CloseOldLogins closes what a login still holds open that was over in the meantime. An open connection is
// no use of a login, and the list of devices does not have one that is over.
func (s *Server) CloseOldLogins() {
	for login := range s.gate.active() {
		if !s.stillIn(login) {
			s.closeLogins(login)
		}
	}
}

func (s *Server) closeLogins(ids ...string) {
	s.gate.closeLogins(ids...)
	if s.browser != nil {
		s.browser.CloseLogins(ids...)
	}
}
