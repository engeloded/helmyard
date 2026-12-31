package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestBrowserCommandUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"install"}, {"setup", "--yes"}} {
		var stderr bytes.Buffer
		if code := browserCommand(args, io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), "helmyard browser setup") {
			t.Fatalf("browser %v returned %d, %s", args, code, &stderr)
		}
	}
}
