package browser

import (
	"slices"
	"testing"
)

func TestChromiumLetsPlatformSelectGraphicsBackend(t *testing.T) {
	args := chromiumArgs("/profile", "/extension", "127.0.0.1:7172")
	for _, flag := range []string{"--disable-gpu", "--disable-gpu-vsync", "--no-sandbox", "--disable-gpu-sandbox"} {
		if slices.Contains(args, flag) {
			t.Errorf("Chromium should manage graphics and sandboxing itself, got %s", flag)
		}
	}
}
