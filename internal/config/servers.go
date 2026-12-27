package config

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const maxServerName = 64

// Server is another Helmyard. The pages only link to it: nothing is asked of it, and no login of
// it is kept.
type Server struct {
	Name string `json:"name"`
	URL  string `json:"url"` // an origin
}

func (r *reader) servers(n *yaml.Node, f field) (out []Server) {
	if n.Kind != yaml.SequenceNode {
		r.fail(n, f, "needs a list")
		return nil
	}
	for i, item := range n.Content {
		at := f.child(strconv.Itoa(i))
		if item.Kind != yaml.MappingNode {
			r.fail(item, at, "needs a name and a url")
			continue
		}
		server := r.server(item, at)
		if server.Name != "" && slices.ContainsFunc(out, func(s Server) bool { return s.Name == server.Name }) {
			r.fail(item, at.child("name"), "%q is given twice", server.Name)
		}
		out = append(out, server)
	}
	return out
}

func (r *reader) server(item *yaml.Node, at field) (s Server) {
	given := map[string]bool{}
	r.entries(item, at, func(key string, keyNode, value *yaml.Node, f field) {
		given[key] = true
		switch key {
		case "name":
			if text, ok := r.text(value, f); ok {
				s.Name = strings.TrimSpace(text)
				r.checkServerName(value, f, s.Name)
			}
		case "url":
			if text, ok := r.text(value, f); ok {
				s.URL = strings.TrimSuffix(text, "/")
				if u, fine := webURL(s.URL, "http", "https"); !fine || u.Hostname() == "" || !isOrigin(s.URL) {
					r.fail(value, f, "needs http or https and a host only, such as https://helmyard.example.com")
				}
			}
		default:
			r.fail(keyNode, f, "unknown key")
		}
	})
	for _, key := range []string{"name", "url"} {
		if !given[key] {
			r.fail(item, at.child(key), "is missing")
		}
	}
	return s
}

func (r *reader) checkServerName(n *yaml.Node, f field, name string) {
	switch {
	case name == "":
		r.fail(n, f, "a server needs a name")
	case strings.ContainsFunc(name, unicode.IsControl):
		r.fail(n, f, "must be one line, without control characters")
	case utf8.RuneCountInString(name) > maxServerName:
		r.fail(n, f, "has at most %d characters", maxServerName)
	}
}
