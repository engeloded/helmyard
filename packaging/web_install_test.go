package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// webInstall runs the one-line installer where curl and wget only note how they are called.
func webInstall(t *testing.T, address string, programs ...string) (out, calls string) {
	t.Helper()
	dir := t.TempDir()
	stub, log := filepath.Join(dir, "stub"), filepath.Join(dir, "calls")
	check(t, os.Mkdir(stub, 0o700))
	for _, name := range []string{"id", "uname", "mktemp", "rm"} {
		at, err := exec.LookPath(name)
		check(t, err)
		check(t, os.Symlink(at, filepath.Join(stub, name)))
	}
	for _, name := range programs {
		write(t, filepath.Join(stub, name), "#!/bin/sh\necho \""+name+" $*\" >> \"$CALLS\"\nexit 1\n", 0o700)
	}
	cmd := exec.Command("/bin/sh", filepath.Join("..", "install.sh"))
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=" + stub, "CALLS=" + log, "HELMYARD_RELEASES_URL=" + address}
	raw, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("it installed something: %s", raw)
	}
	noted, _ := os.ReadFile(log) // none when nothing was called
	return string(raw), string(noted)
}

func TestTheTestAddressIsOnThisMachine(t *testing.T) {
	for _, address := range []string{
		"http://127.0.0.1:80@example.com", "http://127.0.0.1:@example.com", "http://127.0.0.1:", "http://127.0.0.1:80/x",
		"http://127.0.0.1:8a", "http://127.0.0.1.example.com:80", "http://example.com", "https://127.0.0.1:80",
	} {
		if out, calls := webInstall(t, address, "curl"); calls != "" || !strings.Contains(out, "is for tests") {
			t.Errorf("%s: %s%s", address, out, calls)
		}
	}
	if out, calls := webInstall(t, "http://127.0.0.1:8000", "curl"); !strings.Contains(calls, "http://127.0.0.1:8000/releases/latest/") {
		t.Errorf("%s%s", out, calls)
	}
}

// wget cannot be told to follow redirects to https only.
func TestOnlyCurlDownloads(t *testing.T) {
	if out, calls := webInstall(t, "", "wget"); calls != "" || !strings.Contains(out, "curl is needed") {
		t.Errorf("%s%s", out, calls)
	}
	if out, calls := webInstall(t, "", "curl"); !strings.Contains(calls, "--proto =https --proto-redir =https") {
		t.Errorf("%s%s", out, calls)
	}
}
