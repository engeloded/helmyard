package api

import (
	"strings"
	"testing"
)

const allKindsOn = `{"items":[{"kind":"question","on":true},{"kind":"dialog","on":true},{"kind":"plan","on":true},{"kind":"message","on":true},{"kind":"limit","on":true},{"kind":"pr_failed","on":true},{"kind":"pr_ready","on":true},{"kind":"pr_review","on":true},{"kind":"undelivered","on":true}]}`

func TestTheKindsOfAlert(t *testing.T) {
	r := newRig(t)
	want := func(method, body string, status int, answer string) {
		t.Helper()
		got, said := r.call(method, "/api/notifications/kinds", body)
		if got != status || !strings.Contains(said, answer) {
			t.Errorf("%s %s: %d %s", method, body, got, said)
		}
	}
	want("GET", "", 200, allKindsOn)
	off := strings.Replace(allKindsOn, `"message","on":true`, `"message","on":false`, 1)
	want("PATCH", `{"kind":"message","on":false}`, 200, off)
	want("GET", "", 200, off)
	want("PATCH", `{"kind":"message","on":true}`, 200, allKindsOn)

	want("PATCH", `{"kind":"nothing","on":false}`, 400, "there is no such kind of alert")
	for _, body := range []string{"", `{}`, `{"kind":"plan"}`, `{"on":false}`, `{"kind":"plan","on":"no"}`, `{"kind":"plan","on":false,"more":1}`, `[]`} {
		want("PATCH", body, 400, "")
	}
	want("GET", "", 200, allKindsOn)
}

func TestTheKindsOfAlertWhereThereAreNone(t *testing.T) {
	r := newRig(t)
	r.server.cfg.AlertSwitches = nil
	if status, body := r.call("GET", "/api/notifications/kinds", ""); status != 200 || strings.TrimSpace(body) != `{"items":[]}` {
		t.Errorf("%d %s", status, body)
	}
	if status, _ := r.call("PATCH", "/api/notifications/kinds", `{"kind":"plan","on":false}`); status != 400 {
		t.Errorf("%d", status)
	}
}
