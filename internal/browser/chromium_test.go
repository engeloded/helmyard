package browser

import (
	"runtime"
	"slices"
	"testing"
)

func TestChromiumEnablesHeadlessGraphicsWithSoftwareFallback(t *testing.T) {
	args := chromiumArgs("/profile", "/extension", "127.0.0.1:7172")
	if !slices.Contains(args, "--enable-gpu") {
		t.Error("headless Chromium must be allowed to use hardware graphics")
	}
	if slices.Contains(args, "--use-angle=vulkan") != (runtime.GOOS == "linux") {
		t.Error("only the display-less Linux child needs the Vulkan backend")
	}
	for _, flag := range []string{"--disable-software-rasterizer", "--enable-unsafe-swiftshader", "--disable-gpu", "--disable-gpu-vsync", "--no-sandbox", "--disable-gpu-sandbox"} {
		if slices.Contains(args, flag) {
			t.Errorf("Chromium should manage graphics and sandboxing itself, got %s", flag)
		}
	}
}
