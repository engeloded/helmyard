package api

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func shortcutsRig(t *testing.T) (*rig, func(method, body string, status int, answer string)) {
	t.Helper()
	r := newRig(t)
	return r, func(method, body string, status int, answer string) {
		t.Helper()
		got, said := r.call(method, "/api/shortcuts", body)
		if got != status || !strings.Contains(said, answer) {
			t.Errorf("%s %s: %d %s", method, body, got, said)
		}
	}
}

func TestShortcuts(t *testing.T) {
	_, want := shortcutsRig(t)
	want("GET", "", 200, `{"mac":{},"other":{}}`)
	want("PATCH", `{"keyboard":"mac","changes":{"split right":["Mod+KeyD","app:Mod+Shift+F5"]}}`, 200, `{"mac":{"split right":["Mod+KeyD","app:Mod+Shift+F5"]},"other":{}}`)
	// No keys at all is a choice too, and one keyboard says nothing of the other.
	want("PATCH", `{"keyboard":"other","changes":{"enlarge":[]}}`, 200, `"other":{"enlarge":[]}`)
	// A key that moves from one command to another does so in one step.
	want("PATCH", `{"keyboard":"mac","changes":{"split right":[],"tab 1":["Mod+KeyD"]}}`, 200, `{"mac":{"split right":[],"tab 1":["Mod+KeyD"]},"other":{"enlarge":[]}}`)
	want("PATCH", `{"keyboard":"mac","changes":{"split right":null}}`, 200, `{"mac":{"tab 1":["Mod+KeyD"]},"other":{"enlarge":[]}}`)
	want("PATCH", `{"keyboard":"mac","reset":true}`, 200, `{"mac":{},"other":{"enlarge":[]}}`)
	want("GET", "", 200, `{"mac":{},"other":{"enlarge":[]}}`)
}

func TestShortcutsThatAreRefused(t *testing.T) {
	_, want := shortcutsRig(t)
	keys := func(list string) string { return `{"keyboard":"mac","changes":{"close":[` + list + `]}}` }
	for _, body := range []string{
		"", `{}`, `[]`, `{"keyboard":"mac"}`, `{"keyboard":"piano","reset":true}`, `{"reset":true}`, `{"keyboard":"mac","changes":{}}`,
		`{"keyboard":"mac","changes":{"close":[]},"reset":true}`, `{"keyboard":"mac","reset":true,"more":1}`,
		`{"keyboard":"mac","changes":{"":[]}}`, `{"keyboard":"mac","changes":{"Close":[]}}`, `{"keyboard":"mac","changes":{"<b>":[]}}`,
		`{"keyboard":"mac","changes":{"` + strings.Repeat("a", 41) + `":[]}}`,
		keys(`"KeyD+Mod"`), keys(`"Shift+Mod+KeyD"`), keys(`"Mod+"`), keys(`"Mod+KeyDD"`), keys(`"Mod+KeyD\n"`), keys(`"web:Mod+KeyD"`), keys(`"Mod+F13"`), keys(`""`), keys(`1`),
		keys(`"Mod+KeyD","Mod+KeyD"`), keys(strings.TrimSuffix(strings.Repeat(`"F1",`, 9), ",")),
	} {
		want("PATCH", body, 400, "")
	}
	want("GET", "", 200, `{"mac":{},"other":{}}`)
}

func TestShortcutsHaveALimit(t *testing.T) {
	_, want := shortcutsRig(t)
	many := func(from, count int) string {
		var all []string
		for i := range count {
			all = append(all, fmt.Sprintf(`"command %d":[]`, from+i))
		}
		return `{"keyboard":"mac","changes":{` + strings.Join(all, ",") + `}}`
	}
	want("PATCH", many(0, maxShortcuts), 200, "")
	want("PATCH", many(maxShortcuts, 1), 400, "too many")
	want("PATCH", many(0, 1), 200, "")
}

func TestTwoShortcutsChangeAtOnce(t *testing.T) {
	r, want := shortcutsRig(t)
	var wg sync.WaitGroup
	for i := range 9 {
		wg.Go(func() {
			if status, said := r.call("PATCH", "/api/shortcuts", fmt.Sprintf(`{"keyboard":"mac","changes":{"tab %d":["F%d"]}}`, i+1, i+1)); status != 200 {
				t.Errorf("%d %s", status, said)
			}
		})
	}
	wg.Wait()
	for i := range 9 {
		want("GET", "", 200, fmt.Sprintf(`"tab %d":["F%d"]`, i+1, i+1))
	}
}

func TestShortcutsThatCannotBeReadAreNone(t *testing.T) {
	r, want := shortcutsRig(t)
	for _, kept := range []string{"nonsense", "null", "[]"} {
		if err := r.store.SetPreference("keys.mac", kept); err != nil {
			t.Fatal(err)
		}
		want("GET", "", 200, `"mac":{}`)
	}
	want("PATCH", `{"keyboard":"mac","changes":{"close":[]}}`, 200, `"mac":{"close":[]}`)
}
