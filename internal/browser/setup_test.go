package browser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallRuntimeReportsAnUnusableInstallation(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, "browser", "runtime")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("release-159.0.8154.112-fixture", filepath.Join(dir, "active")); err != nil {
		t.Fatal(err)
	}
	if err := InstallRuntime(t.Context(), data); err == nil || !strings.Contains(err.Error(), "Settings") {
		t.Fatalf("expected repair guidance for broken active installation, got %v", err)
	}
}
