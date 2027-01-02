package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestBrowserCommandUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"install"}, {"setup", "--yes"}} {
		var stderr bytes.Buffer
		if code := browserCommand(args, io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), "sessionbay browser setup") {
			t.Fatalf("browser %v returned %d, %s", args, code, &stderr)
		}
	}
}

func TestBrowserSetup(t *testing.T) {
	failure := errors.New("fixture failure")
	for _, tc := range []struct {
		name                           string
		hardware                       bool
		installErr, probeErr, offerErr error
		wantCalls                      []string
		wantOutput                     string
		wantErr                        error
	}{
		{name: "software", wantCalls: []string{"install", "probe", "offer"}, wantOutput: "using software rendering"},
		{name: "hardware", hardware: true, wantCalls: []string{"install", "probe"}, wantOutput: "Hardware acceleration is active"},
		{name: "install failed", installErr: failure, wantCalls: []string{"install"}, wantErr: failure},
		{name: "unknown graphics", probeErr: failure, wantCalls: []string{"install", "probe"}, wantOutput: "Could not verify hardware acceleration"},
		{name: "setup failed", offerErr: failure, wantCalls: []string{"install", "probe", "offer"}, wantErr: failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const dataDir = "test-data"
			var calls []string
			var out bytes.Buffer
			install := func(_ context.Context, path string) error {
				if path != dataDir {
					t.Fatalf("installation data directory = %q", path)
				}
				calls = append(calls, "install")
				return tc.installErr
			}
			probe := func(_ context.Context, path string) (bool, error) {
				if path != dataDir {
					t.Fatalf("graphics probe data directory = %q", path)
				}
				calls = append(calls, "probe")
				return tc.hardware, tc.probeErr
			}
			offer := func(context.Context) error {
				calls = append(calls, "offer")
				return tc.offerErr
			}
			err := setupBrowser(t.Context(), dataDir, &out, install, probe, offer)
			if !errors.Is(err, tc.wantErr) || !slices.Equal(calls, tc.wantCalls) || !strings.Contains(out.String(), tc.wantOutput) {
				t.Fatalf("setup calls %v, output %q, error %v", calls, &out, err)
			}
		})
	}
}
