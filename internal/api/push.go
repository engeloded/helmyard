package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/store"
)

// Push is what the API needs of notifier.WebPush.
type Push interface {
	PublicKey() string
	// Test sends a test alert to the device that subscribed with endpoint.
	Test(ctx context.Context, endpoint string) error
	// LastError says why the last alert to that device did not arrive, "" when it did.
	LastError(endpoint string) string
}

// pushLogin admits a logged-in browser when push is on: a subscription belongs to a login,
// which the command line does not have.
func (s *Server) pushLogin(w http.ResponseWriter, r *http.Request) (login string, ok bool) {
	switch login = loginOf(r); {
	case login == "":
		writeJSON(w, http.StatusForbidden, apiError{Error: "only a logged-in browser may do this"})
	case s.cfg.Push == nil:
		writeJSON(w, http.StatusConflict, apiError{Error: "push is off", Reason: "push_off"})
	default:
		return login, true
	}
	return "", false
}

func (s *Server) pushKey(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.pushLogin(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]string{"public_key": s.cfg.Push.PublicKey()})
	}
}

type pushSubscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// keyOf reports that text is base64 of so many bytes.
func keyOf(text string, size int) bool {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(text, "="))
	return err == nil && len(raw) == size
}

func (s *Server) subscribe(w http.ResponseWriter, r *http.Request) {
	login, ok := s.pushLogin(w, r)
	if !ok {
		return
	}
	var body pushSubscription
	if !readBody(w, r, &body) {
		return
	}
	// The answers never repeat the endpoint.
	if notifier.CheckPushEndpoint(body.Endpoint) != nil {
		writeError(w, r, invalidRequest("the endpoint is not the https address of a push service"))
		return
	}
	// An uncompressed P-256 point and a secret of 16 bytes (RFC 8291).
	if !keyOf(body.Keys.P256dh, 65) || !keyOf(body.Keys.Auth, 16) {
		writeError(w, r, invalidRequest("the subscription's keys are not valid"))
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	err := s.cfg.Store.AddPushSubscription(login, store.PushSubscription{Endpoint: body.Endpoint, P256dh: body.Keys.P256dh, Auth: body.Keys.Auth})
	switch {
	case errors.Is(err, store.ErrTooManySubscriptions):
		writeJSON(w, http.StatusConflict, apiError{Error: "this browser has too many subscriptions", Reason: "too_many_subscriptions"})
	case err != nil:
		writeError(w, r, err)
	case s.cfg.Push.LastError(body.Endpoint) != "":
		// The page sends its subscription at every look, so this is where it learns of it.
		writeJSON(w, http.StatusOK, map[string]string{"last_error": s.cfg.Push.LastError(body.Endpoint)})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// unsubscribe works also while push is off, so that nothing stays behind.
func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	login := loginOf(r)
	if login == "" {
		writeJSON(w, http.StatusForbidden, apiError{Error: "only a logged-in browser may do this"})
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if !readBody(w, r, &body) {
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if err := s.cfg.Store.RemovePushSubscription(login, body.Endpoint); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testPush(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.pushLogin(w, r); !ok {
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if err := s.cfg.Push.Test(r.Context(), body.Endpoint); err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: "push_failed"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
