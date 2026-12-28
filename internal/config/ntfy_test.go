package config

import (
	"context"
	"strings"
	"testing"
)

func parsed(t *testing.T, text string) (*Config, error) {
	t.Helper()
	return Parse([]byte(text), "/x/config.yaml", "/home/x")
}

func TestNtfyIsOffUnlessAsked(t *testing.T) {
	c, err := parsed(t, "")
	if err != nil {
		t.Fatal(err)
	}
	want := Ntfy{Server: "https://ntfy.sh", IncludeText: true, Priority: NtfyPriority{"high", "high", "high"}}
	if c.Alerts.Ntfy != want {
		t.Fatalf("%+v", c.Alerts.Ntfy)
	}
}

// Written empty, as in testdata/example.yaml, a key keeps its default.
func TestAnEmptyNtfyKeyKeepsTheDefault(t *testing.T) {
	c, err := parsed(t, "public_url: \"\"\nalerts: {ntfy: {server: \"\", topic: \"\", token_env: \"\"}}\n")
	if err != nil || c.Alerts.Ntfy != defaults().Alerts.Ntfy || c.PublicURL != "" {
		t.Fatal(err, c)
	}
}

func TestNtfyIsRead(t *testing.T) {
	c, err := parsed(t, "alerts:\n  ntfy:\n    enabled: true\n    server: http://10.0.0.2:8080/ntfy\n    topic: a-b_1\n    token_env: NTFY_TOKEN\n    include_text: false\n    priority:\n      needs_you: urgent\n      finished: min\n      limit: high\n")
	if err != nil {
		t.Fatal(err)
	}
	want := Ntfy{true, "http://10.0.0.2:8080/ntfy", "a-b_1", "NTFY_TOKEN", false, NtfyPriority{"urgent", "min", "high"}}
	if c.Alerts.Ntfy != want || c.Settings().Alerts.Ntfy != want {
		t.Fatalf("%+v", c.Alerts.Ntfy)
	}
}

func TestNtfyRefusesWhatCannotWork(t *testing.T) {
	for text, path := range map[string]string{
		"enabled: true":               "alerts.ntfy.topic",
		"topic: has space":            "alerts.ntfy.topic",
		"topic: a/b":                  "alerts.ntfy.topic",
		"server: ftp://x":             "alerts.ntfy.server",
		"server: https://user:pw@x":   "alerts.ntfy.server",
		"server: https://x?a=1":       "alerts.ntfy.server",
		"token_env: not-a-name":       "alerts.ntfy.token_env",
		"priority: {needs_you: loud}": "alerts.ntfy.priority.needs_you",
		"token: tk_abc":               "alerts.ntfy",
	} {
		_, err := parsed(t, "alerts:\n  ntfy:\n    "+text+"\n")
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Error(text, err)
		}
	}
}

// A token that was pasted in place of the variable's name keeps the file from being shown.
func TestAPastedNtfyTokenIsNoticed(t *testing.T) {
	text := "alerts:\n  ntfy:\n    token_env: tk_abcdefgh1234567890abcdefgh123\n"
	c, err := parsed(t, text)
	if why := Exposed(context.Background(), []byte(text), c, err); why == "" {
		t.Fatal("not noticed")
	}
}

func TestLinksDoNotOpenAMissingAddressIfAnotherIsThere(t *testing.T) {
	const missing, gone = "10.8.0.20:7171", "http://10.8.0.20:7171"
	for _, one := range []struct {
		public  string
		origins []string
		remote  string
		want    string
	}{
		{"", nil, "", gone},
		{"", nil, "https://r.example", "https://r.example"},
		{gone, nil, "", gone},
		{gone, []string{gone, "https://b.example"}, "https://r.example", "https://b.example"},
		{gone + "/hy", []string{gone}, "https://r.example", "https://r.example"},
		{"https://a.example", nil, "https://r.example", "https://a.example"},
	} {
		if base, _ := LinkBase(one.public, one.origins, one.remote, missing, missing); base != one.want {
			t.Error(one, base)
		}
	}
}

func TestLinksOpenThePublicAddressElseAnOtherAddressElseTheListenAddress(t *testing.T) {
	for _, one := range []struct {
		public     string
		origins    []string
		remote     string
		listen     string
		base, from string
	}{
		{"https://a.example/hy", []string{"https://b.example"}, "https://r.example", "127.0.0.1:7171", "https://a.example/hy", "public_url"},
		{"", []string{"https://b.example", "https://c.example"}, "https://r.example", "127.0.0.1:7171", "https://b.example", "allowed_origins"},
		{"", nil, "https://r.example", "127.0.0.1:7171", "https://r.example", "the remote access"},
		{"", nil, "", "127.0.0.1:7171", "http://127.0.0.1:7171", "listen"},
		{"", nil, "", "[::1]:80", "http://[::1]:80", "listen"},
	} {
		if base, from := LinkBase(one.public, one.origins, one.remote, one.listen, ""); base != one.base || from != one.from {
			t.Error(one, base, from)
		}
	}
	if base, _ := LinkBase("", nil, "", "0.0.0.0:7171", ""); strings.Contains(base, "0.0.0.0") {
		t.Error(base)
	}
	c, err := parsed(t, "public_url: https://a.example/hy/\n")
	if err != nil || c.PublicURL != "https://a.example/hy" || c.Settings().PublicURL != c.PublicURL {
		t.Fatal(err, c)
	}
	for _, bad := range []string{"ftp://a", "https://u:p@a", "https://a/?code=1", "https://a/#t", "a.example"} {
		if _, err := parsed(t, "public_url: "+bad+"\n"); err == nil {
			t.Error(bad)
		}
	}
}
