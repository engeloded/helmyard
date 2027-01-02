package api

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
)

func TestLatestOutputOfALiveSession(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t)
	r.add("a")
	r.sup.file = filepath.Join(t.TempDir(), "a.jsonl")
	changed := time.Now()
	say := func(text string) {
		t.Helper()
		writeFile(t, r.sup.file, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"`+text+`"}]}}`+"\n")
		changed = changed.Add(time.Second)
		r.check(os.Chtimes(r.sup.file, changed, changed))
	}
	latest := func() string {
		t.Helper()
		r.check(r.server.Refresh(0))
		if got := r.server.feed.current().Sessions[0].Latest; got != nil {
			return got.Text
		}
		return ""
	}

	say("planted-first")
	if got := latest(); got != "planted-first" {
		t.Errorf("at first: %q", got)
	}
	// A file that keeps growing is not read each time.
	say("planted-second")
	if got := latest(); got != "planted-first" {
		t.Errorf("too soon: %q", got)
	}
	r.later.Add(int64(latestEvery))
	if got := latest(); got != "planted-second" {
		t.Errorf("later: %q", got)
	}
	// What cannot be read keeps what was said, and is not logged.
	writeFile(t, r.sup.file, "planted-broken\n")
	r.later.Add(int64(latestEvery))
	if got := latest(); got != "planted-second" {
		t.Errorf("broken: %q", got)
	}
	if strings.Contains(logged.String(), "planted") {
		t.Errorf("logged: %s", logged.String())
	}
	if status, _ := r.call("GET", "/api/sessions/derived", "", with("X-SessionBay-Token", "wrong")); status != 401 {
		t.Errorf("without a login: %d", status)
	}
}

// Each new time of a file is a message to every page, so one that grows all the time gives one a second.
func TestTheLastActivityMovesOnceASecond(t *testing.T) {
	r := newRig(t)
	r.add("a")
	r.sup.file = filepath.Join(t.TempDir(), "a.jsonl")
	writeFile(t, r.sup.file, "{}\n")
	first := time.Now().Add(-time.Hour).Truncate(time.Second)
	active := func(changed time.Time) time.Time {
		t.Helper()
		r.check(os.Chtimes(r.sup.file, changed, changed))
		r.check(r.server.Refresh(0))
		return *r.server.feed.current().Sessions[0].LastActivity
	}
	if got := active(first); !got.Equal(first) {
		t.Errorf("at first: %s", got)
	}
	if got := active(first.Add(time.Second)); !got.Equal(first) {
		t.Errorf("at once: %s", got)
	}
	r.later.Add(int64(time.Second))
	if got := active(first.Add(2 * time.Second)); !got.Equal(first.Add(2 * time.Second)) {
		t.Errorf("a second later: %s", got)
	}
}

func TestEveryPaletteHasEditorColours(t *testing.T) {
	var colors map[string]map[string]map[string]string
	if err := json.Unmarshal(editorColorsJSON, &colors); err != nil {
		t.Fatal(err)
	}
	if len(colors) != len(config.Palettes) {
		t.Errorf("%d palettes, the configuration has %d", len(colors), len(config.Palettes))
	}
	for _, palette := range config.Palettes {
		for mode := range editorThemes {
			if colors[palette][mode]["editor.background"] == "" {
				t.Errorf("%s has no %s colours (npm run editor-theme)", palette, mode)
			}
		}
	}
}
