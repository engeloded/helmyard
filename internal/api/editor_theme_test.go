package api

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/engeloded/sessionbay/internal/editor"
)

func TestEditorThemeFollowsThePage(t *testing.T) {
	r := newRig(t)
	path := editor.SettingsFile(r.dir)
	cookie := r.login()
	post := func(body, origin string) int {
		status, _ := r.call("POST", "/api/editor/theme", body, browser(cookie, with("Origin", origin)))
		return status
	}
	settings := func() map[string]any {
		t.Helper()
		raw, err := os.ReadFile(path)
		r.check(err)
		var got map[string]any
		r.check(json.Unmarshal(raw, &got))
		return got
	}
	if got := post(`{"mode":"dark"}`, r.page); got != 404 {
		t.Errorf("without an editor: %d", got)
	}
	r.installEditor("/unused.sock")
	if got := post(`{"mode":"dark"}`, "https://evil.example"); got != 403 {
		t.Errorf("foreign page: %d", got)
	}
	if got := post(`{"mode":"pink"}`, r.page); got != 400 {
		t.Errorf("unknown mode: %d", got)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a refused request wrote the settings")
	}

	if got := post(`{"mode":"dark"}`, r.page); got != 200 {
		t.Fatalf("dark: %d", got)
	}
	dark := settings()
	if dark["workbench.colorTheme"] != "Dark 2026" {
		t.Errorf("%v", dark["workbench.colorTheme"])
	}
	writeFile(t, path, `{"editor.fontSize": 15}`)
	if got := post(`{"mode":"light"}`, r.page); got != 200 {
		t.Fatalf("light: %d", got)
	}
	light := settings()
	if light["workbench.colorTheme"] != "Light 2026" || light["editor.fontSize"] != 15.0 {
		t.Errorf("%v", light)
	}
	background := func(s map[string]any) any {
		return s["workbench.colorCustomizations"].(map[string]any)["editor.background"]
	}
	if background(light) == nil || background(light) == background(dark) {
		t.Errorf("backgrounds: light %v, dark %v", background(light), background(dark))
	}

	for _, own := range []string{"{ // mine\n}", "null", "[]"} {
		writeFile(t, path, own)
		if got := post(`{"mode":"dark"}`, r.page); got != 409 {
			t.Errorf("%q: %d", own, got)
		}
		if raw, _ := os.ReadFile(path); string(raw) != own {
			t.Errorf("the user's file was changed: %s", raw)
		}
	}
}
