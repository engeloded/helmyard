package hostgraphics

import "testing"

func TestSetupAdvice(t *testing.T) {
	for _, tt := range []struct {
		name    string
		device  Device
		missing bool
		want    Setup
	}{
		{name: "no GPU", missing: true},
		{name: "GPU is ready", device: Device{Accessible: true}},
		{name: "driver", device: Device{Accessible: true}, missing: true, want: NeedsDriver},
		{name: "access", device: Device{RenderGroup: true}, want: NeedsAccess},
		{name: "driver and access", device: Device{RenderGroup: true}, missing: true, want: NeedsBoth},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := advice(tt.device, tt.missing); got != tt.want {
				t.Fatalf("advice was %q, want %q", got, tt.want)
			}
		})
	}
}
