package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/photos"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

type fixedKey string

func (k fixedKey) PublicKey() string { return string(k) }

func (k fixedKey) LastError(endpoint string) string {
	if endpoint == "https://push.example/refused" {
		return "the push service answered 403"
	}
	return ""
}

func (k fixedKey) Test(_ context.Context, endpoint string) error {
	if endpoint != "https://push.example/device" {
		return errors.New("push: this device is not subscribed")
	}
	return nil
}

func TestPushSubscriptionRoutes(t *testing.T) {
	r := newRig(t)
	cookie := r.login()
	own := browser(cookie, with("Origin", r.page))
	encode := func(n int) string { return base64.RawURLEncoding.EncodeToString(make([]byte, n)) }
	body := func(endpoint, p256dh, auth string) string {
		return `{"endpoint":"` + endpoint + `","keys":{"p256dh":"` + p256dh + `","auth":"` + auth + `"}}`
	}
	good := body("https://push.example/device", encode(65), encode(16))
	count := func(want int) {
		t.Helper()
		subs, err := r.store.PushSubscriptions()
		r.check(err)
		if len(subs) != want {
			t.Errorf("%d subscriptions, want %d", len(subs), want)
		}
	}

	if status, raw := r.call("GET", "/api/push/key", "", own); status != 409 || !strings.Contains(raw, "push_off") {
		t.Errorf("off: %d %s", status, raw)
	}
	r.server.cfg.Push = fixedKey("the-key")
	if status, raw := r.call("GET", "/api/push/key", "", own); status != 200 || raw != `{"public_key":"the-key"}` {
		t.Errorf("key: %d %s", status, raw)
	}
	for _, route := range []string{"GET /api/push/key", "POST /api/push/subscription", "DELETE /api/push/subscription", "POST /api/push/test"} {
		method, path, _ := strings.Cut(route, " ")
		if status, _ := r.call(method, path, good); status != 403 {
			t.Errorf("the token on %s: %d", route, status)
		}
	}
	for name, bad := range map[string]string{
		"loopback": body("https://127.0.0.1/x", encode(65), encode(16)),
		"private":  body("https://192.168.0.2/x", encode(65), encode(16)),
		"http":     body("http://push.example/x", encode(65), encode(16)),
		"key":      body("https://push.example/x", encode(64), encode(16)),
		"auth":     body("https://push.example/x", encode(65), "!"),
		"unknown":  `{"other":1}`,
	} {
		status, raw := r.call("POST", "/api/push/subscription", bad, own)
		if status != 400 || strings.Contains(raw, "192.168") {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
	count(0)
	if status, raw := r.call("POST", "/api/push/subscription", good, own); status != 204 {
		t.Fatalf("subscribe: %d %s", status, raw)
	}
	count(1)
	refused := body("https://push.example/refused", encode(65), encode(16))
	if status, raw := r.call("POST", "/api/push/subscription", refused, own); status != 200 || raw != `{"last_error":"the push service answered 403"}` {
		t.Errorf("a device whose last alert failed: %d %s", status, raw)
	}
	r.call("DELETE", "/api/push/subscription", `{"endpoint":"https://push.example/refused"}`, own)
	for endpoint, want := range map[string]int{"https://push.example/device": 204, "https://push.example/other": 409} {
		if status, raw := r.call("POST", "/api/push/test", `{"endpoint":"`+endpoint+`"}`, own); status != want {
			t.Errorf("test of %s: %d %s", endpoint, status, raw)
		}
	}
	if status, _ := r.call("DELETE", "/api/push/subscription", `{"endpoint":"https://push.example/device"}`, own); status != 204 {
		t.Errorf("unsubscribe: %d", status)
	}
	count(0)
	r.call("POST", "/api/push/subscription", good, own)
	if status, raw := r.call("DELETE", "/api/login", "", own); status != 204 {
		t.Fatalf("logout: %d %s", status, raw)
	}
	count(0)
}

func TestTerminalPhoto(t *testing.T) {
	r := newRig(t)
	r.add("a")
	dir := r.dir + "/photos"
	r.server.cfg.Photos = photos.New(dir)
	png := "\x89PNG\r\n\x1a\nrest"
	post := func(body string) (int, string) { return r.call("POST", "/api/sessions/a/terminal/photos", body) }

	for name, c := range map[string]struct {
		body   string
		status int
	}{
		"not a picture": {"#!/bin/sh", http.StatusUnsupportedMediaType},
		"empty":         {"", http.StatusUnsupportedMediaType},
		"too large":     {png + strings.Repeat("x", maxPhotoBytes), http.StatusRequestEntityTooLarge},
	} {
		if status, raw := post(c.body); status != c.status {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 || len(r.sup.pasted) != 0 {
		t.Fatalf("something was kept: %v %v", left, r.sup.pasted)
	}
	// More than other bodies may have.
	status, raw := post(png + strings.Repeat("x", maxBody))
	if status != 200 {
		t.Fatalf("%d %s", status, raw)
	}
	left, err := os.ReadDir(dir)
	r.check(err)
	path := dir + "/" + left[0].Name()
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 || raw != `{"path":"`+path+`"}` {
		t.Errorf("stored: %v %v %s", info, err, raw)
	}
	if len(r.sup.pasted) != 1 || r.sup.pasted[0] != "a:"+path+" " {
		t.Errorf("pasted: %q", r.sup.pasted)
	}
	r.sup.setErr(supervisor.ErrNoTerminal)
	if status, raw := post(png); status != 409 {
		t.Errorf("no terminal: %d %s", status, raw)
	}
}
