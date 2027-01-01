package legacy

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const root = "../.."

// mayName are the files that keep the old name, besides this package.
var mayName = []string{
	"packaging/rename-to-sessionbay.sh", // makes the change
	"internal/store/schema*.go",         // released migrations are never edited
	"LICENSE", "NOTICE",                 // licence texts
}

// The old name stands nowhere else: not in a tracked file, and not in the path of one.
func TestTheOldNameIsNowhereElse(t *testing.T) {
	list, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		t.Skipf("not a clone: %v", err)
	}
	old := regexp.MustCompile("(?i)" + Name)
	section := regexp.MustCompile(`(?s)legacy-names:begin.*?legacy-names:end`)
files:
	for _, name := range strings.Split(strings.TrimRight(string(list), "\x00"), "\x00") {
		if strings.HasPrefix(name, "internal/legacy/") {
			continue
		}
		for _, pattern := range mayName {
			if found, _ := path.Match(pattern, name); found {
				continue files
			}
		}
		if old.MatchString(name) {
			t.Errorf("%s: the path has the old name", name)
		}
		content, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || bytes.IndexByte(content, 0) >= 0 {
			continue // removed, or binary
		}
		if name == "docs/install.md" {
			content = section.ReplaceAll(content, nil)
		}
		if at := old.FindIndex(content); at != nil {
			t.Errorf("%s:%d: the old name", name, bytes.Count(content[:at[0]], []byte("\n"))+1)
		}
	}
}

// The web pages read the name from names.json.
func TestNamesForTheWeb(t *testing.T) {
	raw, err := os.ReadFile("names.json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Name string }
	if err := json.Unmarshal(raw, &got); err != nil || got.Name != Name {
		t.Errorf("names.json says %q (%v)", got.Name, err)
	}
}
