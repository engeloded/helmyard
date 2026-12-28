package config

import (
	"bytes"
	"errors"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// listenKey is the key of the address in the file.
const listenKey = "listen"

// ErrByHand means that a text is written in a way that only its author can change.
var ErrByHand = errors.New("config: listen cannot be set in this file by a program: change it by hand")

// SetListen is the text with another address to listen at, and all else as it was, comments too. The
// text is that of the file at path, and valid.
func SetListen(text []byte, address, path, home string) ([]byte, error) {
	before, err := Parse(text, path, home)
	if err != nil {
		return nil, err
	}
	if !IsListen(address) {
		return nil, errors.New("config: " + address + " is no address to listen at")
	}
	next := withListen(text, address)
	after, err := Parse(next, path, home)
	if err != nil || after.Listen != address {
		return nil, ErrByHand
	}
	if changed, err := Changed(before, after); err != nil || slices.ContainsFunc(changed, func(key string) bool { return key != listenKey }) {
		return nil, ErrByHand
	}
	return next, nil
}

// withListen replaces the value where it stands, or adds the key at the end. SetListen checks what comes
// of it.
func withListen(text []byte, address string) []byte {
	value := `"` + address + `"` // an address with brackets would be a list
	var doc yaml.Node
	if yaml.Unmarshal(text, &doc) == nil && len(doc.Content) == 1 {
		for i, keys := 0, doc.Content[0].Content; i+1 < len(keys); i += 2 {
			if keys[i].Value == listenKey {
				return replaceScalar(text, keys[i+1], value)
			}
		}
	}
	out := bytes.Clone(text)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return append(out, listenKey+": "+value+"\n"...)
}

func replaceScalar(text []byte, old *yaml.Node, value string) []byte {
	lines := bytes.SplitAfter(text, []byte("\n"))
	if old.Line < 1 || old.Line > len(lines) {
		return text
	}
	line := lines[old.Line-1]
	for _, written := range []string{old.Value, `"` + old.Value + `"`, "'" + old.Value + "'"} {
		if at := old.Column - 1; at >= 0 && at < len(line) && strings.HasPrefix(string(line[at:]), written) {
			lines[old.Line-1] = slices.Concat(line[:at], []byte(value), line[at+len(written):])
			break
		}
	}
	return bytes.Join(lines, nil)
}
