package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/servers"
)

func TestEnrollServerUsesBrowserLoginAndValidatedAddress(t *testing.T) {
	r, hub := newHubRig(t, nil)
	const route = "/api/servers/enroll"
	const input = `{"host":"box.example","user":"operator","port":2222,"name":"Box"}`
	hub.enroll = func(_ context.Context, address, name, _ string) (servers.Status, error) {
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
		{`{"host":"box.example","user":"operator","password":"unused"}`, login, http.StatusBadRequest},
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

func TestLogoutCancelsServerEnrollment(t *testing.T) {
	r, hub := newHubRig(t, nil)
	started := make(chan struct{})
	hub.enroll = func(ctx context.Context, _, _, _ string) (servers.Status, error) {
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
