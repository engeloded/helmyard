package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	cmd := exec.Command("/bin/sh", installer(t, dir, ""))
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=" + stub, "CALLS=" + log, "SESSIONBAY_RELEASES_URL=" + address}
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

// An address of --listen that did not work out has a status of its own, and all else is installed then.
func TestTheStatusOfTheInstaller(t *testing.T) {
	for status, isInstalled := range map[string]bool{"1": false, "5": true} {
		dir := t.TempDir()
		releases := filepath.Join(dir, "releases")
		check(t, os.Mkdir(releases, 0o700))
		for _, system := range []string{"darwin-amd64", "darwin-arm64", "linux-amd64"} {
			name := "sessionbay-1.2.3-" + system
			check(t, os.Mkdir(filepath.Join(dir, name), 0o700))
			write(t, filepath.Join(dir, name, "install.sh"), "exit "+status+"\n", 0o700)
			out, err := exec.Command("tar", "-czf", filepath.Join(releases, name+".tar.gz"), "-C", dir, name).CombinedOutput()
			if err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
		stub := filepath.Join(dir, "stub")
		check(t, os.Mkdir(stub, 0o700))
		// It "downloads" from the folder, and makes the checksums.
		write(t, filepath.Join(stub, "curl"), `#!/bin/sh
while [ "$1" != -o ]; do shift; done
case $3 in
*/SHA256SUMS) cd "$RELEASES" && { sha256sum *.gz 2>/dev/null || shasum -a 256 *.gz; } >"$2" ;;
*) cp "$RELEASES/${3##*/}" "$2" ;;
esac
`, 0o700)
		cmd := exec.Command("/bin/sh", installer(t, dir, ""))
		cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=" + stub + ":" + os.Getenv("PATH"), "RELEASES=" + releases, "SESSIONBAY_RELEASES_URL=http://127.0.0.1:8000"}
		raw, _ := cmd.CombinedOutput()
		if got := strconv.Itoa(cmd.ProcessState.ExitCode()); got != status || strings.Contains(string(raw), "was not installed") == isInstalled {
			t.Errorf("%s, not %s: %s", got, status, raw)
		}
	}
}
