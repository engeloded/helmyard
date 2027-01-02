package packaging_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The app had another name once. Only the script that moves such an install knows it, with its test,
// and one line each in the README and on the website's start page that leads there.
func TestTheOldNameIsOnlyWhereAnInstallIsMoved(t *testing.T) {
	name := "helm" + "yard"
	old := regexp.MustCompile("(?i)" + name)
	script := "packaging/migrate-from-" + name + ".sh"
	whole := map[string]bool{script: true, "packaging/migrate_test.go": true}
	oneLine := map[string]bool{"README.md": true, "site/index.html": true}
	list, err := exec.Command("git", "-C", "..", "ls-files", "-z", "-co", "--exclude-standard").Output()
	if err != nil {
		t.Skipf("not a clone: %v", err)
	}
	for _, path := range strings.Split(strings.TrimRight(string(list), "\x00"), "\x00") {
		if whole[path] {
			continue
		}
		if old.MatchString(path) {
			t.Errorf("%s: the path has the old name", path)
		}
		content, err := os.ReadFile(filepath.Join("..", path))
		if err != nil || bytes.IndexByte(content, 0) >= 0 {
			continue // removed, or binary
		}
		lines := 0
		for i, line := range bytes.Split(content, []byte("\n")) {
			if !old.Match(line) {
				continue
			}
			if lines++; !oneLine[path] || lines > 1 {
				t.Errorf("%s:%d: the old name", path, i+1)
			}
		}
	}
}
