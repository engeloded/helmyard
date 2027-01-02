package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/engeloded/sessionbay/internal/browser/hostgraphics"
	browserruntime "github.com/engeloded/sessionbay/internal/browser/runtime"
)

// RuntimeJob is the last explicit runtime operation.
type RuntimeJob struct {
	Action  string `json:"action"`
	Running bool   `json:"running"`
	Error   string `json:"error,omitempty"`
}

type RuntimeStatus struct {
	browserruntime.Status
	Job           RuntimeJob         `json:"job"`
	Graphics      graphicsMode       `json:"graphics"`
	GraphicsSetup hostgraphics.Setup `json:"graphicsSetup,omitempty"`
}

func (m *Manager) Status() RuntimeStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	status := m.store.Status()
	if status.Usable && m.failure != "" {
		status.Reason = m.failure
	}
	graphics := m.graphicsLocked()
	return RuntimeStatus{Status: status, Job: m.job, Graphics: graphics, GraphicsSetup: m.graphicsSetupLocked(graphics)}
}

var ErrRuntimeBusy = errors.New("A Browser runtime operation is already running")

func (m *Manager) StartRuntimeJob(action, version string, release func()) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.job.Running {
		return ErrRuntimeBusy
	}
	if action != "remove" && version != m.store.Status().Offered {
		return errors.New("The available Chromium version changed. Check Settings again.")
	}
	m.job = RuntimeJob{Action: action, Running: true}
	go func() {
		defer release()
		ctx, cancel := context.WithTimeout(m.work, 10*time.Minute)
		defer cancel()
		m.finishRuntimeJob(action, version, ctx)
	}()
	return nil
}

func (m *Manager) finishRuntimeJob(action, version string, ctx context.Context) {
	var err error
	if action == "remove" {
		m.mu.Lock()
		m.suspendPanesLocked()
		m.mu.Unlock()
		m.jobs.Wait()
		err = m.store.Remove()
	} else {
		err = m.installCandidate(ctx, version)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.job.Error = err.Error()
	} else {
		m.failure = ""
		m.suspendPanesLocked()
		m.assetsMu.Lock()
		m.assetsDir, m.assets = "", nil
		m.assetsMu.Unlock()
	}
	m.job.Running = false
	m.switching = false
}

func (m *Manager) installCandidate(ctx context.Context, version string) error {
	previous := m.store.Status().Version
	return m.store.Install(ctx, version, func(ctx context.Context, pair browserruntime.Pair) error {
		if err := checkCandidate(ctx, pair); err != nil {
			return err
		}
		m.mu.Lock()
		m.switching = true
		m.suspendPanesLocked()
		m.mu.Unlock()
		m.jobs.Wait()
		profiles := filepath.Join(m.dir, "profiles")
		if err := markProfilesActive(profiles, previous); err != nil {
			return errors.New("Could not preserve the active Browser profiles")
		}
		if err := copyProfiles(ctx, profiles, previous, pair.Version); err != nil {
			return errors.New("Could not make a private backup of the Browser profiles")
		}
		return nil
	})
}

func InstallRuntime(ctx context.Context, dataDir string) error {
	store := browserruntime.New(dataDir)
	status := store.Status()
	if status.Installed {
		if !status.Usable {
			return fmt.Errorf("Chromium needs repair in Settings → General → Browser: %s", status.Reason)
		}
		return nil
	}
	return store.Install(ctx, status.Offered, checkCandidate)
}

func checkCandidate(ctx context.Context, pair browserruntime.Pair) error {
	if err := stageFrontend(pair); err != nil {
		return err
	}
	return probeRuntime(ctx, pair)
}

func probeRuntime(ctx context.Context, pair browserruntime.Pair) error {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<title>SessionBay Browser readiness</title>"))
	}))
	defer server.Close()
	ep, err := parseAddress(server.URL)
	if err != nil {
		return err
	}
	policy := scope{approved: map[endpoint][]netip.Addr{ep: {netip.AddrFrom4([4]byte{127, 0, 0, 1})}}}
	return withProbeBrowser(ctx, pair, policy, func(ctx context.Context, child *chromium) error {
		if err := probePage(ctx, child, server.URL); err != nil {
			return err
		}
		if pixels, err := captureStill(ctx, child, child.root.Session); err != nil || pixels == "" {
			return errors.New("Chromium could not render the readiness page")
		}
		return probeInspector(ctx, child)
	})
}

// RuntimeGraphics checks the installed Chromium using a private profile and no approved destinations.
func RuntimeGraphics(ctx context.Context, dataDir string) (bool, error) {
	pair, err := browserruntime.New(dataDir).Active()
	if err != nil {
		return false, err
	}
	mode := graphicsUnknown
	err = withProbeBrowser(ctx, pair, scope{approved: map[endpoint][]netip.Addr{}}, func(ctx context.Context, child *chromium) error {
		var err error
		mode, err = child.probeGraphics(ctx)
		return err
	})
	if err != nil {
		return false, err
	}
	if mode == graphicsUnknown {
		return false, errors.New("Chromium did not report its graphics mode")
	}
	return mode == graphicsHardware, nil
}

func withProbeBrowser(ctx context.Context, pair browserruntime.Pair, policy scope, probe func(context.Context, *chromium) error) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	dir, err := newChromiumScratch()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	child, err := launchChromium(ctx, pair, filepath.Join(dir, "profile"), dir, policy)
	if err != nil {
		return err
	}
	defer child.close()
	return probe(ctx, child)
}

func probePage(ctx context.Context, child *chromium, address string) error {
	var navigation struct{ ErrorText string }
	if err := child.pipe.call(ctx, child.root.Session, "Page.navigate", map[string]string{"url": address}, &navigation); err != nil || navigation.ErrorText != "" {
		return fmt.Errorf("Chromium could not reach its readiness page through the Browser proxy (%s): %v", navigation.ErrorText, err)
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		var result struct{ Result struct{ Value string } }
		err := child.pipe.call(ctx, child.root.Session, "Runtime.evaluate", map[string]string{"expression": "document.title"}, &result)
		if err == nil && result.Result.Value == "SessionBay Browser readiness" {
			return nil
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return errors.New("Chromium did not load the readiness page")
		}
	}
}

func probeInspector(ctx context.Context, child *chromium) error {
	inspector, err := newInspector(ctx, child.pipe, child.root.ID, nil)
	if err != nil {
		return errors.New("The matching DevTools could not attach to Chromium")
	}
	defer inspector.Close()
	reply, err := inspector.Send(ctx, []byte(`{"id":1,"method":"DOM.getDocument","params":{"depth":0}}`))
	var proof struct {
		Result struct{ Root struct{ NodeID int } }
	}
	if err != nil || json.Unmarshal(reply, &proof) != nil || proof.Result.Root.NodeID == 0 {
		return errors.New("The matching DevTools could not inspect the readiness page")
	}
	return nil
}
