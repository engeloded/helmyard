package claudemod

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInstall(t *testing.T) {
	data := t.TempDir()
	var dirs [8]string
	var all sync.WaitGroup
	for i := range dirs {
		all.Go(func() {
			dir, err := Install(data)
			if err != nil {
				t.Error(err)
			}
			dirs[i] = dir
		})
	}
	all.Wait()
	dir := dirs[0]
	for _, other := range dirs {
		if other != dir {
			t.Errorf("%q and %q", dir, other)
		}
	}
	for _, name := range []string{".claude-plugin/plugin.json", "hooks/hooks.json", "hooks/report.ts", "types/index.d.ts"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", name, info, err)
		}
	}
	// Claude writes its types beside the files, and they may stay.
	kept := filepath.Join(dir, ".claude-plugin", "types")
	if err := os.WriteFile(kept, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if again, err := Install(data); err != nil || again != dir {
		t.Fatalf("%q, %v", again, err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error("a whole one was made again")
	}
	if err := os.WriteFile(filepath.Join(dir, "hooks", "report.ts"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(data); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "hooks", "report.ts")); err != nil || string(body) == "broken" {
		t.Errorf("a changed one stays: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(data, Folder)); err != nil || len(entries) != 1 {
		t.Errorf("left behind: %v, %v", entries, err)
	}
	if !IsLoadedBy([]string{"claude", PluginOption, "/own", PluginOption, dir}, data) || IsLoadedBy([]string{"claude", "--", PluginOption, dir}, data) || IsLoadedBy(nil, data) || IsLoadedBy([]string{"claude", PluginOption, "/else"}, data) || IsLoadedBy([]string{"claude", PluginOption}, data) {
		t.Error("IsLoadedBy")
	}
	if _, err := Install(filepath.Join(dir, "hooks", "report.ts")); err == nil {
		t.Error("installed in a file")
	}
}

func TestRead(t *testing.T) {
	good := `{"run":"r-1","conversation":"c-1","model":"claude-opus-5-6","mode":"plan"`
	r, err := Read([]byte(good + `,"began":"claude-sonnet-4-5[1m]","choice":{"asked":"opus[1m]","model":"claude-opus-5-6","at":7},"effort":{"level":"high","at":8}}`))
	if err != nil || r.Choice == nil || *r.Choice.Asked != "opus[1m]" || r.Began != "claude-sonnet-4-5[1m]" || *r.Effort != (Effort{"high", 8}) || r.Choice.At != 7 {
		t.Errorf("%+v, %v", r, err)
	}
	if r, err := Read([]byte(good + `,"choice":{"asked":null,"model":"a","at":1}}`)); err != nil || r.Choice.Asked != nil {
		t.Errorf("the default: %+v, %v", r, err)
	}
	for name, body := range map[string]string{
		"nothing": ``, "no object": `[]`, "empty": `{}`,
		"no conversation": `{"run":"r","model":"m","mode":"plan"}`,
		"an option":       strings.Replace(good, "claude-opus-5-6", "--settings", 1) + `}`,
		"two words":       strings.Replace(good, "claude-opus-5-6", "a b", 1) + `}`,
		"a long model":    strings.Replace(good, "claude-opus-5-6", strings.Repeat("a", 300), 1) + `}`,
		"a mode":          strings.Replace(good, "plan", "--x", 1) + `}`,
		"an effort":       good + `,"effort":{"level":"--high","at":1}}`,
		"no effort":       good + `,"effort":{"level":"","at":1}}`,
		"effort, no time": good + `,"effort":{"level":"high"}}`,
		"a start":         good + `,"began":"-m"}`,
		"a name":          good + `,"choice":{"asked":"","model":"a","at":1}}`,
		"a choice":        good + `,"choice":{"asked":"opus","at":1}}`,
		"choice, no time": good + `,"choice":{"asked":"opus","model":"a"}}`,
	} {
		if r, err := Read([]byte(body)); !errors.Is(err, ErrBadReport) || r != (Report{}) {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
	}
}

// The daemon takes the plugin for gone when it is silent for longer.
func TestThePluginTellsThatItIsStillHere(t *testing.T) {
	source, err := embedded.ReadFile("mod/hooks/report.ts")
	if err != nil {
		t.Fatal(err)
	}
	if want := "const STILL_HERE_MS = 30_000\n"; StillHere != 30*time.Second || !strings.Contains(string(source), want) {
		t.Errorf("the plugin is without %q", want)
	}
}

func TestIsTwoModels(t *testing.T) {
	for name, want := range map[string]bool{"opusplan": true, "opusplan[1m]": true, "opus": false, "opus[1m]": false, "": false} {
		if IsTwoModels(name) != want {
			t.Errorf("%q", name)
		}
	}
}
