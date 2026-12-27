package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheNtfyTestMessage(t *testing.T) {
	got := make(chan string, 4)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got <- string(raw)
	}))
	defer fake.Close()
	r := newRig(t)
	// Off by default, so nothing is sent by the configuration in force.
	if _, raw := r.json("POST", "/api/ntfy/test", map[string]string{}, 409); !strings.Contains(raw, `"ntfy_off"`) {
		t.Fatal(raw)
	}
	// A text that is not saved yet is tried as it stands.
	text := "public_url: https://yard.example\nalerts:\n  ntfy:\n    server: " + fake.URL + "\n    topic: t\n"
	if status, raw := r.call("POST", "/api/ntfy/test", `{"text":`+quoted(text)+`}`); status != 204 {
		t.Fatal(status, raw)
	}
	if sent := <-got; !strings.Contains(sent, `"topic":"t"`) || !strings.Contains(sent, `"click":"https://yard.example"`) {
		t.Fatal(sent)
	}
	r.json("POST", "/api/ntfy/test", map[string]string{"text": "nope: 1\n"}, 422)
	fake.Close()
	if _, raw := r.json("POST", "/api/ntfy/test", map[string]string{"text": text}, 409); !strings.Contains(raw, `"ntfy_failed"`) || strings.Contains(raw, "127.0.0.1") {
		t.Fatal(raw)
	}
}

func quoted(text string) string {
	raw, _ := json.Marshal(text)
	return string(raw)
}
