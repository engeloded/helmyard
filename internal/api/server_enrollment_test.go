package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/servers"
)

func TestEnrollServerUsesBrowserLoginAndValidatedAddress(t *testing.T) {
	r, hub := newHubRig(t, nil)
	const route = "/api/servers/enroll"
	const input = `{"host":"box.example","user":"operator","port":2222,"name":"Box"}`
	hub.enroll = func(_ context.Context, address, name, _ string, password []byte) (servers.Status, error) {
		if len(password) != 0 {
			t.Error("a password was passed during key enrollment")
		}
		if address != "ssh://operator@box.example:2222" || name != "Box" {
			t.Errorf("unexpected enrollment: %q %q", address, name)
		}
		return servers.Status{Key: "abcdef", Name: name, Address: address}, nil
	}
	cookie := r.login()
	login := browser(cookie, with("Origin", r.page))
	for _, check := range []struct {
		body string
		auth func(*http.Request)
		want int
	}{
		{input, noToken, http.StatusUnauthorized},
		{input, browser(cookie, with("Origin", "https://elsewhere.example")), http.StatusForbidden},
		{`{"host":"https://box.example","user":"operator"}`, login, http.StatusBadRequest},
		{`{"host":"box.example","user":"other@operator"}`, login, http.StatusBadRequest},
		{`{"host":"box.example","user":"operator","port":0}`, login, http.StatusBadRequest},
		{`{"host":"box.example","user":"operator","name":"bad\nname"}`, login, http.StatusBadRequest},
	} {
		if code, raw := r.call("POST", route, check.body, check.auth); code != check.want {
			t.Errorf("%s: got %d %s, want %d", check.body, code, raw, check.want)
		}
	}
	if status, raw := r.call("POST", route, input, login); status != http.StatusCreated || !strings.Contains(raw, `"key":"abcdef"`) {
		t.Errorf("enroll: %d %s", status, raw)
	}
}

func TestServerEnrollmentPasswordNeedsSecureBrowserOrigin(t *testing.T) {
	r, hub := newHubRig(t, nil)
	const route = "/api/servers/enroll"
	const fakePassword = "  example password  "
	const https = "https://hub.example"
	const plain = "http://hub.example"
	guard := r.server.handler.(*guard)
	guard.origins[https], guard.origins[plain], guard.hosts["hub.example"] = true, true, true
	cookie := r.login()
	var calls atomic.Int32
	hub.enroll = func(_ context.Context, _, _, _ string, password []byte) (servers.Status, error) {
		calls.Add(1)
		if !bytes.Equal(password, []byte(fakePassword)) {
			t.Error("the enrollment changed the password")
		}
		return servers.Status{Key: "abcdef"}, nil
	}

	for _, test := range []struct {
		name     string
		auth     func(*http.Request)
		password string
		want     int
	}{
		{"the local app", browser(cookie, with("Origin", r.page)), fakePassword, http.StatusCreated},
		{"the HTTPS app behind a proxy", at(cookie, https), fakePassword, http.StatusCreated},
		{"the plain HTTP app", browser(cookie, func(q *http.Request) { q.Host = "hub.example" }, with("Origin", plain), with("X-Forwarded-Proto", "https")), fakePassword, http.StatusForbidden},
		{"the token bypasses no protection", with("Origin", https), fakePassword, http.StatusForbidden},
		{"no browser origin", browser(cookie), fakePassword, http.StatusUnauthorized},
		{"another allowed origin", browser(cookie, with("Origin", https)), fakePassword, http.StatusForbidden},
		{"an embedded NUL", browser(cookie, with("Origin", r.page)), "a\x00b", http.StatusBadRequest},
		{"an embedded line feed", browser(cookie, with("Origin", r.page)), "a\nb", http.StatusBadRequest},
		{"an embedded carriage return", browser(cookie, with("Origin", r.page)), "a\rb", http.StatusBadRequest},
		{"an oversized password", browser(cookie, with("Origin", r.page)), strings.Repeat("é", 513), http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"host": "box", "user": "operator", "password": test.password})
			if err != nil {
				t.Fatal(err)
			}
			code, raw := r.call("POST", route, string(body), test.auth)
			if code != test.want {
				t.Errorf("got HTTP %d, want %d", code, test.want)
			}
			if strings.Contains(raw, fakePassword) {
				t.Error("the enrollment response contains the password")
			}
		})
	}
	t.Run("the private host name from a non-loopback connection", func(t *testing.T) {
		body, err := json.Marshal(map[string]string{"host": "box", "user": "operator", "password": fakePassword})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, r.http.URL+route, bytes.NewReader(body))
		browser(cookie, with("Origin", r.page))(req)
		req.RemoteAddr = "192.0.2.1:12345"
		response := httptest.NewRecorder()
		r.server.Handler().ServeHTTP(response, req)
		if response.Code != http.StatusForbidden {
			t.Errorf("got HTTP %d, want %d", response.Code, http.StatusForbidden)
		}
	})
	t.Run("the decoder does not echo request data", func(t *testing.T) {
		body, err := json.Marshal(map[string]string{"host": "box", "user": "operator", fakePassword: "unknown field"})
		if err != nil {
			t.Fatal(err)
		}
		code, raw := r.call("POST", route, string(body), browser(cookie, with("Origin", r.page)))
		if code != http.StatusBadRequest || strings.Contains(raw, fakePassword) {
			t.Errorf("got HTTP %d, want HTTP %d and a redacted error", code, http.StatusBadRequest)
		}
	})

	if calls := calls.Load(); calls != 2 {
		t.Errorf("SSH enrollment ran %d times, want 2", calls)
	}
}

func TestServerEnrollmentPasswordRejectionOmitsSSHDiagnostics(t *testing.T) {
	r, hub := newHubRig(t, nil)
	const fakePassword = "example-password"
	hub.enroll = func(_ context.Context, _, _, _ string, _ []byte) (servers.Status, error) {
		return servers.Status{}, &servers.Problem{Reason: servers.ReasonPasswordRefused, Text: "remote text: " + fakePassword}
	}
	login := browser(r.login(), with("Origin", r.page))
	status, raw := r.call("POST", "/api/servers/enroll", `{"host":"box","user":"operator","password":"`+fakePassword+`"}`, login)
	if status != http.StatusBadGateway || !strings.Contains(raw, servers.ReasonPasswordRefused) || strings.Contains(raw, fakePassword) {
		t.Errorf("got HTTP %d, want a redacted SSH password error", status)
	}
}

func TestLogoutCancelsServerEnrollment(t *testing.T) {
	r, hub := newHubRig(t, nil)
	started := make(chan struct{})
	hub.enroll = func(ctx context.Context, _, _, _ string, _ []byte) (servers.Status, error) {
		close(started)
		<-ctx.Done()
		return servers.Status{}, ctx.Err()
	}
	login := browser(r.login(), with("Origin", r.page))
	result := make(chan int, 1)
	go func() {
		code, _ := r.call("POST", "/api/servers/enroll", `{"host":"box","user":"operator"}`, login)
		result <- code
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("SSH enrollment did not start")
	}
	if code, raw := r.call("DELETE", "/api/login", "", login); code != http.StatusNoContent {
		t.Errorf("logout: %d %s", code, raw)
	}
	select {
	case code := <-result:
		if code != http.StatusUnauthorized {
			t.Errorf("enrollment after logout: %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the SSH enrollment continued after logout")
	}
}
