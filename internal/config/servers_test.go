package config

import (
	"slices"
	"strings"
	"testing"
)

func TestServers(t *testing.T) {
	c := loaded(t, "servers:\n  - name: Desk\n    url: http://desk.localhost:7171\n  - { url: https://b.example/, name: The other }\n")
	want := []Server{{"Desk", "http://desk.localhost:7171"}, {"The other", "https://b.example"}}
	if !slices.Equal(c.Servers, want) || !slices.Equal(c.Settings().Servers, want) {
		t.Errorf("%+v", c.Servers)
	}
	if none := loaded(t, "").Settings().Servers; none == nil || len(none) != 0 {
		t.Errorf("none: %#v", none)
	}
}

func TestWrongServers(t *testing.T) {
	const name, url = "servers.0.name", "servers.0.url"
	for text, path := range map[string]string{
		"{a: b}":                                   "servers",
		"[https://a.example]":                      "servers.0",
		"[{url: https://a.example}]":               name,
		"[{name: ' ', url: https://a.example}]":    name,
		`[{name: "a\nb", url: https://a.example}]`: name,
		"[{name: " + strings.Repeat("x", 65) + ", url: https://a.example}]": name,
		"[{name: a}]":                                                            url,
		"[{name: a, url: ''}]":                                                   url,
		"[{name: a, url: a.example}]":                                            url,
		"[{name: a, url: 'javascript:alert(1)'}]":                                url,
		"[{name: a, url: ftp://a.example}]":                                      url,
		"[{name: a, url: https://me:pw@a.example}]":                              url,
		"[{name: a, url: https://a.example/x}]":                                  url,
		"[{name: a, url: 'https://a.example?x'}]":                                url,
		"[{name: a, url: 'https://a.example/#x'}]":                               url,
		"[{name: a, url: 'https://:7171'}]":                                      url,
		"[{name: a, url: https://a.example, token: x}]":                          "servers.0.token",
		"[{name: a, url: https://a.example}, {name: a, url: https://b.example}]": "servers.1.name",
	} {
		_, err := load(t, "servers: "+text+"\n")
		if err == nil || !strings.Contains(err.Error(), ": "+path+": ") {
			t.Errorf("%s: %v", text, err)
		}
	}
}
