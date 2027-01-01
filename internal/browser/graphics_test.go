package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestGraphicsMode(t *testing.T) {
	for _, tc := range []struct {
		name, feature, renderer string
		want                    graphicsMode
	}{
		{"hardware", "enabled", "ANGLE (AMD Radeon)", graphicsHardware},
		{"swiftshader", "enabled", "ANGLE (SwiftShader Device)", graphicsSoftware},
		{"mesa software", "enabled", "llvmpipe (LLVM 20.0)", graphicsSoftware},
		{"vulkan software", "enabled", "Mesa Lavapipe", graphicsSoftware},
		{"disabled by Chromium", "disabled_software", "Apple Metal", graphicsSoftware},
		{"unavailable", "unavailable_off", "", graphicsSoftware},
		{"renderer missing", "enabled", "", graphicsUnknown},
		{"feature missing", "", "Apple Metal", graphicsUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := compositorMode(tc.feature, tc.renderer); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRuntimeGraphicsReportsOnlyLiveProcesses(t *testing.T) {
	m := New(t.TempDir())
	t.Cleanup(m.Close)
	if got := m.Status().Graphics; got != graphicsUnknown {
		t.Fatalf("no process: got %q", got)
	}
	add := func(mode graphicsMode) *chromium {
		child := &chromium{done: make(chan struct{}), pipe: &cdpPipe{done: make(chan struct{})}}
		m.processes[child] = &browserProcess{child: child, graphics: mode, graphicsNext: time.Now().Add(time.Minute)}
		return child
	}
	hardware := add(graphicsHardware)
	software := add(graphicsSoftware)
	t.Cleanup(func() { clear(m.processes) })
	if got := m.Status().Graphics; got != graphicsMixed {
		t.Fatalf("both modes: got %q", got)
	}
	close(hardware.done)
	if got := m.Status().Graphics; got != graphicsSoftware {
		t.Fatalf("software only: got %q", got)
	}
	close(software.pipe.done)
	if got := m.Status().Graphics; got != graphicsUnknown {
		t.Fatalf("no live process: got %q", got)
	}
}

func TestGraphicsProbeReadsBrowserInfo(t *testing.T) {
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, responseWrite := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	defer pipe.close()
	go func() {
		packet, err := bufio.NewReader(commandRead).ReadBytes(0)
		var command struct {
			ID        uint64
			Method    string
			SessionID string
		}
		if err != nil || json.Unmarshal(packet[:len(packet)-1], &command) != nil ||
			command.Method != "SystemInfo.getInfo" || command.SessionID != "" {
			return
		}
		_, _ = fmt.Fprintf(responseWrite, `{"id":%d,"result":{"gpu":{"featureStatus":{"gpu_compositing":"enabled"},"auxAttributes":{"glRenderer":"ANGLE (AMD Radeon)"}}}}`+"\x00", command.ID)
	}()
	got, err := (&chromium{pipe: pipe}).probeGraphics(context.Background())
	if err != nil || got != graphicsHardware {
		t.Fatalf("probe got %q, %v", got, err)
	}
}

func graphicsTestPipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = read.Close(); _ = write.Close() })
	return read, write
}

func TestCachedGraphicsSetup(t *testing.T) {
	m := New(t.TempDir())
	t.Cleanup(m.Close)
	m.hostGraphics = hostGraphicsCheck{setup: "access", next: time.Now().Add(time.Minute)}
	if got := m.Status().GraphicsSetup; got != "access" {
		t.Fatalf("graphics setup hint = %q, want access", got)
	}
	if got := m.graphicsSetupLocked(graphicsHardware); got != "" {
		t.Fatalf("hardware rendering unexpectedly shows setup hint %q", got)
	}
}
