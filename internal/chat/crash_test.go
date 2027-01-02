package chat

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// breaking has the reader of a format panic on lines with the word.
func breaking(t *testing.T, format runtime.TranscriptFormat, word string) {
	t.Helper()
	before := parsers[format]
	t.Cleanup(func() { parsers[format] = before })
	parsers[format] = func(line []byte) parsed {
		if bytes.Contains(line, []byte(word)) {
			panic("the words of " + word)
		}
		return before(line)
	}
}

func TestALineThatBreaksTheReaderKeepsTheOthers(t *testing.T) {
	breaking(t, runtime.TranscriptFormatClaude, "hologram")
	file := File{ID: "s", Path: filepath.Join(t.TempDir(), "s.jsonl"), Format: runtime.TranscriptFormatClaude}
	said := func(text string) string {
		return `{"type":"user","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	if err := os.WriteFile(file.Path, []byte(said("before")+said("hologram")+said("after")), 0o600); err != nil {
		t.Fatal(err)
	}
	want := []Kind{KindUser, KindUnknown, KindUser}
	page, err := Latest(file)
	kinds := func() (out []Kind) {
		for _, e := range page.Entries {
			out = append(out, e.Kind)
		}
		return out
	}
	if err != nil || !slices.Equal(kinds(), want) || page.Entries[0].Text != "before" || page.Entries[2].Text != "after" {
		t.Fatalf("%+v, %v", page.Entries, err)
	}
	broken := page.Entries[1].ID
	if e, err := ReadEntry(file, page.Conversation, broken); err != nil || e.Kind != KindUnknown || e.Why != UnknownReader || e.Text != "" {
		t.Errorf("%+v, %v", e, err)
	}
	if glance, err := ReadGlance(file); err != nil {
		t.Errorf("%+v, %v", glance, err)
	}
}

func TestLinesThatBreakAReaderArePassedOver(t *testing.T) {
	text := "one\nbad\ntwo\n"
	var got []string
	next := func(line []byte) {
		if string(line) == "bad\n" {
			panic("bad")
		}
		got = append(got, string(line))
	}
	end, err := linesFrom(strings.NewReader(text), 0, int64(len(text)), next)
	if err != nil || end != int64(len(text)) || !slices.Equal(got, []string{"one\n", "two\n"}) {
		t.Errorf("side panel: %q up to %d, %v", got, end, err)
	}
	got = nil
	o := outliner{read: next}
	o.lines([]byte(text))
	if !slices.Equal(got, []string{"one\n", "two\n"}) {
		t.Errorf("outline: %q", got)
	}
}

// A state that was never set up makes the reading of a message panic.
func TestABrokenStateDoesNotStopTheSearchForWhatWasTakenBack(t *testing.T) {
	var g goneBackState
	line := `{"parentUuid":null,"type":"user","message":{"role":"user","content":"a"},"uuid":"1"}` + "\n"
	if err := g.readOn(strings.NewReader(line), int64(len(line))); err != nil || g.read != int64(len(line)) {
		t.Errorf("read %d, %v", g.read, err)
	}
}
