package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

// Another tool's entries, with and without an id, as they are found in the wild.
const others = `{
  "model": "x<y>",
  "big": 12345678901234567890,
  "hooks": {
    "Stop": [
      {"id": "other-stop", "matcher": ".*", "hooks": [{"type": "command", "command": "python3 /o/stop.py"}]},
      {"matcher": ".*", "hooks": [{"type": "command", "command": "python3 /o/stop.py"}]}
    ],
    "SessionStart": "left alone"
  }
}
`

func file(t *testing.T, h store.Harness, content string) File {
	t.Helper()
	f := File{Harness: h, Path: filepath.Join(t.TempDir(), "settings.json")}
	if content != "" {
		if err := os.WriteFile(f.Path, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func contents(t *testing.T, f File) (string, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return string(raw), out
}

func listOf(t *testing.T, f File, event string) []any {
	t.Helper()
	_, doc := contents(t, f)
	list, _ := doc["hooks"].(map[string]any)[event].([]any)
	return list
}

func commandOf(entry any) string {
	return entry.(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
}

func TestInstallBesideOthersTwiceAndUninstall(t *testing.T) {
	f := file(t, store.HarnessClaude, others)
	_, before := contents(t, f)
	res, err := Install(f, "/opt/it's/sessionbay", false)
	if err != nil || !res.Changed || len(res.Changes) != 3 {
		t.Fatal(res, err)
	}
	raw, _ := contents(t, f)
	if !strings.Contains(raw, `"x<y>"`) || !strings.Contains(raw, "12345678901234567890") {
		t.Fatal("values were rewritten:", raw)
	}
	if info, _ := os.Stat(f.Path); info.Mode().Perm() != 0o640 {
		t.Fatal("mode", info.Mode())
	}
	stop := listOf(t, f, "Stop")
	if len(stop) != 3 || !reflect.DeepEqual(stop[:2], before["hooks"].(map[string]any)["Stop"]) {
		t.Fatal("others moved:", stop)
	}
	if got := commandOf(stop[2]); got != `'/opt/it'\''s/sessionbay' hook claude # sessionbay-hook` {
		t.Fatal(got)
	}
	ask := listOf(t, f, "PreToolUse")
	if len(ask) != 1 || ask[0].(map[string]any)["matcher"] != "AskUserQuestion" {
		t.Fatal(ask)
	}
	backups, _ := filepath.Glob(f.Path + ".bak.*")
	if len(backups) != 1 {
		t.Fatal("backups", backups)
	}
	if old, _ := os.ReadFile(backups[0]); string(old) != others {
		t.Fatal("the backup differs")
	}
	if ok, err := Installed(f); err != nil || !ok {
		t.Fatal(ok, err)
	}

	res, err = Install(f, "/opt/it's/sessionbay", false)
	if again, _ := contents(t, f); err != nil || res.Changed || again != raw {
		t.Fatal("a second install changed it", res, err)
	}
	// A moved program is replaced where it stands.
	if res, err = Install(f, "/new/sessionbay", false); err != nil || !res.Changed {
		t.Fatal(res, err)
	}
	if stop = listOf(t, f, "Stop"); len(stop) != 3 || !strings.HasPrefix(commandOf(stop[2]), "'/new/sessionbay'") {
		t.Fatal(stop)
	}

	res, err = Uninstall(f, false)
	if err != nil || !res.Changed || len(res.Warnings) != 0 {
		t.Fatal(res, err)
	}
	if _, after := contents(t, f); !reflect.DeepEqual(after, before) {
		t.Fatal("not as before:", after)
	}
	if ok, _ := Installed(f); ok {
		t.Fatal("still installed")
	}
	if res, err = Uninstall(f, false); err != nil || res.Changed {
		t.Fatal(res, err)
	}
}

func TestCodexEntries(t *testing.T) {
	f := file(t, store.HarnessCodex, "")
	res, err := Install(f, "/bin/sessionbay", false)
	if err != nil || !res.Changed || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "approve") {
		t.Fatal(res, err)
	}
	for _, event := range []string{"Stop", "PermissionRequest"} {
		list := listOf(t, f, event)
		if len(list) != 1 || commandOf(list[0]) != "'/bin/sessionbay' hook codex >/dev/null 2>&1 || true # sessionbay-hook" {
			t.Fatal(event, list)
		}
		if list[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["timeout"] != float64(5) {
			t.Fatal(list)
		}
	}
	if info, _ := os.Stat(f.Path); info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}
	// Another tool's entry behind ours moves when ours leaves.
	_, doc := contents(t, f)
	stop := doc["hooks"].(map[string]any)["Stop"].([]any)
	doc["hooks"].(map[string]any)["Stop"] = append(stop, map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "other"}}})
	raw, _ := json.Marshal(doc)
	if err := os.WriteFile(f.Path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	res, err = Uninstall(f, false)
	if err != nil || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "Stop") {
		t.Fatal(res, err)
	}
	if list := listOf(t, f, "Stop"); len(list) != 1 || commandOf(list[0]) != "other" {
		t.Fatal(list)
	}
}

func TestHandlersSharingAnEntryAndDuplicates(t *testing.T) {
	f := file(t, store.HarnessCodex, `{"hooks":{"Stop":[
		{"hooks":[{"type":"command","command":"other"},{"type":"command","command":"old # sessionbay-hook"}]},
		{"hooks":[{"type":"command","command":"older # sessionbay-hook"}]}]}}`)
	if _, err := Install(f, "/h", false); err != nil {
		t.Fatal(err)
	}
	list := listOf(t, f, "Stop")
	handlers := list[0].(map[string]any)["hooks"].([]any)
	if len(list) != 1 || len(handlers) != 2 || handlers[0].(map[string]any)["command"] != "other" ||
		!strings.HasPrefix(handlers[1].(map[string]any)["command"].(string), "'/h' hook codex") {
		t.Fatal(list)
	}
	if _, err := Uninstall(f, false); err != nil {
		t.Fatal(err)
	}
	if list = listOf(t, f, "Stop"); len(list) != 1 || commandOf(list[0]) != "other" {
		t.Fatal(list)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	f := file(t, store.HarnessClaude, others)
	res, err := Install(f, "/h", true)
	if raw, _ := contents(t, f); err != nil || !res.Changed || raw != others {
		t.Fatal(res, err)
	}
	missing := File{Harness: store.HarnessClaude, Path: filepath.Join(t.TempDir(), "sub", "s.json")}
	if res, err = Install(missing, "/h", true); err != nil || !res.Changed {
		t.Fatal(res, err)
	}
	if _, err := os.Stat(filepath.Dir(missing.Path)); err == nil {
		t.Fatal("the dry run made a folder")
	}
	if res, err = Uninstall(missing, false); err != nil || res.Changed {
		t.Fatal(res, err)
	}
	if _, err = Install(missing, "/h", false); err != nil {
		t.Fatal(err)
	}
}

func TestWhatIsRefused(t *testing.T) {
	for name, content := range map[string]string{
		"not json": "{", "an array": "[]", "two documents": "{} {}", "hooks a list": `{"hooks":[]}`,
		"event an object": `{"hooks":{"Stop":{}}}`, "entry a string": `{"hooks":{"Stop":["x"]}}`,
		"handlers an object": `{"hooks":{"Stop":[{"hooks":{}}]}}`, "handler a string": `{"hooks":{"Stop":[{"hooks":["x"]}]}}`,
		"hooks null": `{"hooks":null}`,
	} {
		f := file(t, store.HarnessClaude, content)
		for _, do := range []func() (Result, error){
			func() (Result, error) { return Install(f, "/h", false) },
			func() (Result, error) { return Uninstall(f, false) },
		} {
			if _, err := do(); err == nil {
				t.Errorf("%s: accepted", name)
			}
		}
		if raw, _ := os.ReadFile(f.Path); string(raw) != content {
			t.Errorf("%s: written", name)
		}
		if ok, err := Installed(f); ok || err == nil {
			t.Errorf("%s: status %v %v", name, ok, err)
		}
	}
	target := file(t, store.HarnessClaude, "{}")
	link := File{Harness: store.HarnessClaude, Path: filepath.Join(t.TempDir(), "link")}
	if err := os.Symlink(target.Path, link.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(link, "/h", false); err == nil {
		t.Fatal("a symlink was followed")
	}
	if _, err := Install(File{Harness: store.HarnessClaude, Path: t.TempDir()}, "/h", false); err == nil {
		t.Fatal("a folder was accepted")
	}
	if _, err := Install(target, "relative", false); err == nil {
		t.Fatal("a relative program was accepted")
	}
}

func TestAChangeMeanwhileStopsTheWrite(t *testing.T) {
	f := file(t, store.HarnessClaude, "{}")
	if err := replace(f.Path, []byte("something else"), []byte("{}\n"), 0o600); err == nil {
		t.Fatal("written over a change")
	}
	if raw, _ := os.ReadFile(f.Path); string(raw) != "{}" {
		t.Fatal(string(raw))
	}
}

func TestDefaultFiles(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	got := DefaultFiles("/home/u", get)
	if got[0].Path != "/home/u/.claude/settings.json" || got[1].Path != "/home/u/.codex/hooks.json" {
		t.Fatal(got)
	}
	env["CLAUDE_CONFIG_DIR"], env["CODEX_HOME"] = "/c", "/x"
	if got = DefaultFiles("/home/u", get); got[0].Path != "/c/settings.json" || got[1].Path != "/x/hooks.json" {
		t.Fatal(got)
	}
}

func TestUninstallLeavesAFileWithoutOurHooksAlone(t *testing.T) {
	for _, content := range []string{`{"hooks":{"Stop":[]}}`, `{"hooks": {}}`, `{"hooks":{"Stop":[{"hooks":[]}],"Notification":[]}}`} {
		f := file(t, store.HarnessClaude, content)
		res, err := Uninstall(f, false)
		raw, _ := contents(t, f)
		if err != nil || res.Changed || raw != content {
			t.Errorf("%s: %+v %v %s", content, res, err, raw)
		}
	}
}
