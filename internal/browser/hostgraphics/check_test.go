package hostgraphics

import (
	"context"
	"strings"
	"testing"
)

func TestSetupAdvice(t *testing.T) {
	for _, tt := range []struct {
		name    string
		device  Device
		missing bool
		restart bool
		want    Setup
	}{
		{name: "no GPU", missing: true},
		{name: "GPU is ready", device: Device{Accessible: true}},
		{name: "driver", device: Device{Accessible: true}, missing: true, want: NeedsDriver},
		{name: "access", device: Device{RenderGroup: true}, want: NeedsAccess},
		{name: "credential refresh", device: Device{RenderGroup: true}, restart: true, want: NeedsRestart},
		{name: "still needs driver", device: Device{RenderGroup: true}, missing: true, restart: true, want: NeedsDriver},
		{name: "driver and access", device: Device{RenderGroup: true}, missing: true, want: NeedsBoth},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := advice(tt.device, tt.missing, tt.restart); got != tt.want {
				t.Fatalf("advice was %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderCredentialsPending(t *testing.T) {
	for _, tt := range []struct {
		name, account, process string
		want                   bool
	}{
		{"old running credentials", "user render", "user", true},
		{"no saved membership", "user", "user", false},
		{"membership is active", "user render", "user render", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := func(_ context.Context, command string, args ...string) (string, error) {
				if command != "/usr/bin/id" {
					t.Fatalf("unexpected command %q", command)
				}
				switch strings.Join(args, " ") {
				case "-nG -- +1000":
					return tt.account, nil
				case "-nG":
					return tt.process, nil
				default:
					t.Fatalf("unexpected arguments %v", args)
					return "", nil
				}
			}
			if got := renderCredentialsPending(t.Context(), run, 1000); got != tt.want {
				t.Fatalf("pending = %t, want %t", got, tt.want)
			}
		})
	}
}
