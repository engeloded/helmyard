package browser

import (
	"context"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/browser/hostgraphics"
	"github.com/engeloded/sessionbay/internal/service"
)

type graphicsMode string

const (
	graphicsUnknown  graphicsMode = "unknown"
	graphicsHardware graphicsMode = "hardware"
	graphicsSoftware graphicsMode = "software"
	graphicsMixed    graphicsMode = "mixed"
)

func compositorMode(feature, renderer string) graphicsMode {
	if strings.HasPrefix(feature, "disabled") || strings.HasPrefix(feature, "unavailable") {
		return graphicsSoftware
	}
	renderer = strings.ToLower(strings.TrimSpace(renderer))
	for _, software := range []string{"swiftshader", "llvmpipe", "softpipe", "lavapipe", "software"} {
		if strings.Contains(renderer, software) {
			return graphicsSoftware
		}
	}
	if feature == "enabled" && renderer != "" {
		return graphicsHardware
	}
	return graphicsUnknown
}

func (c *chromium) probeGraphics(ctx context.Context) (graphicsMode, error) {
	var info struct {
		GPU struct {
			FeatureStatus map[string]string
			AuxAttributes struct{ GLRenderer string }
		}
	}
	if err := c.pipe.call(ctx, "", "SystemInfo.getInfo", nil, &info); err != nil {
		return graphicsUnknown, err
	}
	return compositorMode(info.GPU.FeatureStatus["gpu_compositing"], info.GPU.AuxAttributes.GLRenderer), nil
}

func (c *chromium) graphicsAvailable() bool {
	select {
	case <-c.done:
		return false
	case <-c.pipe.done:
		return false
	default:
		return true
	}
}

// graphicsLocked reports cached observations and schedules at most one probe per
// running Chromium process. The Settings request and pane startup never wait for CDP.
func (m *Manager) graphicsLocked() graphicsMode {
	now := time.Now()
	var hardware, software, unknown bool
	for child, process := range m.processes {
		if !child.graphicsAvailable() {
			continue
		}
		if !process.graphicsProbing && !now.Before(process.graphicsNext) {
			process.graphicsProbing = true
			go m.probeProcessGraphics(process)
		}
		switch process.graphics {
		case graphicsHardware:
			hardware = true
		case graphicsSoftware:
			software = true
		default:
			unknown = true
		}
	}
	switch {
	case hardware && software:
		return graphicsMixed
	case unknown:
		return graphicsUnknown
	case hardware:
		return graphicsHardware
	case software:
		return graphicsSoftware
	default:
		return graphicsUnknown
	}
}

func (m *Manager) probeProcessGraphics(process *browserProcess) {
	mode, _ := process.child.probeGraphics(m.work)
	m.mu.Lock()
	defer m.mu.Unlock()
	process.graphics = mode
	process.graphicsProbing = false
	process.graphicsNext = time.Now().Add(30 * time.Second)
}

type hostGraphicsCheck struct {
	setup   hostgraphics.Setup
	next    time.Time
	running bool
}

func (m *Manager) graphicsSetupLocked(graphics graphicsMode) hostgraphics.Setup {
	if m.closed || graphics == graphicsHardware || graphics == graphicsMixed {
		return ""
	}
	check := &m.hostGraphics
	if !check.running && !time.Now().Before(check.next) {
		check.running = true
		go m.checkHostGraphics()
	}
	return check.setup
}

func (m *Manager) checkHostGraphics() {
	ctx, cancel := context.WithTimeout(m.work, 2*time.Second)
	defer cancel()
	setup := hostgraphics.Check(ctx, service.Run)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hostGraphics = hostGraphicsCheck{setup: setup, next: time.Now().Add(30 * time.Second)}
}
