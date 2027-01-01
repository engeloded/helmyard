package remote

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// CheckPath is where a check asks, with its challenge behind it.
	CheckPath = "/api/remote/check/"

	maxAnswer  = 1 << 10
	maxHeaders = 32 << 10
)

// checkTimeout bounds one check. Tests make it short.
var checkTimeout = 10 * time.Second

// Outcome is what stands at an address.
type Outcome string

// The first is the only one that proves the address. Those after OutcomeHostChanged say nothing against it.
const (
	OutcomeHere        Outcome = "here"
	OutcomeOther       Outcome = "something_else"
	OutcomeHostChanged Outcome = "host_changed"
	OutcomeSignIn      Outcome = "sign_in"
	OutcomeUnreachable Outcome = "unreachable"
	OutcomeUntrusted   Outcome = "untrusted_certificate"
	// OutcomeOpen is an address of a tunnel before which no Access asks who comes. That is never right.
	OutcomeOpen Outcome = "no_access_rule"
)

// MayBeRight reports that the address can work all the same, so that the user decides: a sign-in stands
// in front, or it is not reached or not trusted from this machine.
func (o Outcome) MayBeRight() bool {
	return o == OutcomeSignIn || o == OutcomeUnreachable || o == OutcomeUntrusted
}

// Check finds out whether an address leads to this very daemon, with the name of the host unchanged. It
// sends a random challenge there, and the daemon answers it only while the check runs. The key never
// leaves the process: a server that repeats what it gets cannot answer.
type Check struct {
	origin, host, challenge string
	key                     []byte
	// hostChanged is set when the challenge came in with another host.
	hostChanged atomic.Bool
}

// NewCheck is good for one address, which ParseOrigin gave.
func NewCheck(origin string) *Check {
	raw := make([]byte, 64)
	_, _ = rand.Read(raw) // never fails
	return &Check{origin: origin, host: strings.TrimPrefix(origin, "https://"), challenge: hex.EncodeToString(raw[:32]), key: raw[32:]}
}

func (c *Check) proof(host string) string {
	mac := hmac.New(sha256.New, c.key)
	mac.Write([]byte("sessionbay remote check\n" + c.challenge + "\n" + host))
	return hex.EncodeToString(mac.Sum(nil))
}

// Answer is what the daemon says to a request, "" to one that it is to treat like every other. Only this
// check's own path is let through, and only for its own host.
func (c *Check) Answer(r *http.Request) string {
	challenge, ok := strings.CutPrefix(r.URL.Path, CheckPath)
	if !ok || r.Method != http.MethodGet || !hmac.Equal([]byte(challenge), []byte(c.challenge)) {
		return ""
	}
	host := strings.ToLower(r.Host)
	if host != c.host {
		c.hostChanged.Store(true)
		return ""
	}
	return c.proof(host)
}

// Run asks at the address. No body is shown or logged, whatever comes. via is nil but in tests, which
// have no real address.
func (c *Check) Run(ctx context.Context, via func(*http.Transport)) Outcome {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	outcome := c.ask(ctx, via)
	if outcome != OutcomeHere && c.hostChanged.Load() {
		return OutcomeHostChanged
	}
	return outcome
}

// get asks once and follows nowhere. done ends the connection.
func get(ctx context.Context, address string, via func(*http.Transport)) (res *http.Response, done func(), err error) {
	transport := &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:      true,
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: maxHeaders,
	}
	if via != nil {
		via(transport)
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	if res, err = client.Do(req); err != nil {
		transport.CloseIdleConnections()
		return nil, nil, err
	}
	return res, func() { _ = res.Body.Close(); transport.CloseIdleConnections() }, nil
}

func (c *Check) ask(ctx context.Context, via func(*http.Transport)) Outcome {
	res, done, err := get(ctx, c.origin+CheckPath+c.challenge, via)
	if err != nil {
		var untrusted *tls.CertificateVerificationError
		if errors.As(err, &untrusted) {
			return OutcomeUntrusted
		}
		return OutcomeUnreachable
	}
	defer done()
	body, _ := io.ReadAll(io.LimitReader(res.Body, maxAnswer)) // cut off is no proof
	switch {
	case res.StatusCode == http.StatusOK && hmac.Equal([]byte(strings.TrimSpace(string(body))), []byte(c.proof(c.host))):
		return OutcomeHere
	case isSessionBay(body):
		return OutcomeOther // another one: this one would have answered, or noted the host
	// 400 is what nginx says to who comes without the certificate that it wants.
	case res.StatusCode >= 300 && res.StatusCode < 400, res.StatusCode == http.StatusBadRequest,
		res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden:
		return OutcomeSignIn
	}
	return OutcomeOther
}

// Refusals are what the guard of a SessionBay says to a stranger.
const (
	RefusedHost  = "this host or origin is not allowed"
	RefusedLogin = "not logged in"
)

func isSessionBay(body []byte) bool {
	var said struct {
		Error string `json:"error"`
	}
	return json.Unmarshal(body, &said) == nil && (said.Error == RefusedHost || said.Error == RefusedLogin)
}
