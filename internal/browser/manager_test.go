package browser

import (
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInputLeaseMovesBetweenViews(t *testing.T) {
	m := New(t.TempDir())
	t.Cleanup(m.Close)
	first := &View{ID: "first", m: m, done: make(chan struct{})}
	second := &View{ID: "second", m: m, done: make(chan struct{})}
	m.views[first.ID], m.views[second.ID], m.owner = first, second, first.ID

	second.Send(t.Context(), Command{Kind: "reload"})
	if state, _, _, _ := first.Snapshot(); !state.Control || state.Error != "" {
		t.Fatalf("a passive view affected the owner: %+v", state)
	}
	second.Send(t.Context(), Command{Kind: "take"})
	if state, _, _, _ := first.Snapshot(); state.Control {
		t.Fatal("the previous view retained control")
	}
	if state, _, _, _ := second.Snapshot(); !state.Control {
		t.Fatal("the second view did not receive control")
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-second.Done():
	default:
		t.Fatal("the closed view is still live")
	}
	second.Send(t.Context(), Command{Kind: "take"})
	if state, _, _, _ := second.Snapshot(); state.Control {
		t.Fatal("the closed view reacquired control")
	}
}

func TestLaunchFailureKeepsBrowserAvailableForReconnect(t *testing.T) {
	data := t.TempDir()
	m := New(data)
	t.Cleanup(m.Close)
	status := m.Status()
	if !status.Supported {
		t.Skip("runtime catalog has no entry for this host")
	}
	store := filepath.Join(data, "browser", "runtime")
	name := "release-" + status.Offered + "-fixture"
	paired := filepath.Join(store, name)
	executable := filepath.Join(paired, "chrome")
	if runtime.GOOS == "darwin" {
		executable = filepath.Join(paired, "Chromium.app", "Contents", "MacOS", "Chromium")
	}
	if err := os.MkdirAll(filepath.Dir(executable), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("fixture without an executable format"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paired, "devtools.tar.gz"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(name, filepath.Join(store, "active")); err != nil {
		t.Fatal(err)
	}
	first := &View{ID: "first", m: m, done: make(chan struct{})}
	m.views[first.ID], m.owner = first, first.ID
	m.profile, m.lastURL = "public", "https://example.invalid/"
	ep, err := parseAddress("http://127.0.0.1:5173/")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.changeScopeLocked(t.Context(), map[endpoint][]netip.Addr{ep: {netip.MustParseAddr("127.0.0.1")}}, "dev"); err == nil {
		t.Fatal("the unusable fixture executable launched")
	}
	if status := m.Status(); !status.Installed || !status.Usable || status.Reason == "" {
		t.Fatalf("temporary launch failure hid the reconnect path: %+v", status)
	}
	if m.policy.approved != nil || m.profile != "public" || m.lastURL != "https://example.invalid/" {
		t.Fatal("a failed scope change replaced the previous browsing state")
	}
	select {
	case <-first.Done():
	default:
		t.Fatal("the disconnected view never received the reconnect signal")
	}
}
