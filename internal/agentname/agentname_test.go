package agentname

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const session = "2b1f0c9e-0000-4000-8000-000000000001"

var waiting = Handover{Conversation: "c1", Over: "old", Name: `new "name" $(x)`}

func answer(t *testing.T, dir, id, input string) string {
	t.Helper()
	var out bytes.Buffer
	Answer(dir, id, strings.NewReader(input), &out)
	return out.String()
}

func input(conversation, title string) string {
	raw, _ := json.Marshal(map[string]string{"session_id": conversation, "session_title": title, "prompt": "private words"})
	return string(raw)
}

func TestTheNameIsHandedOverWithAMessage(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir, session, waiting); err != nil {
		t.Fatal(err)
	}
	for range 2 { // a second answer changes nothing, so the file stays
		got := answer(t, dir, session, input("c1", "old"))
		var out struct {
			Hook struct {
				Event string `json:"hookEventName"`
				Title string `json:"sessionTitle"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(got), &out); err != nil || out.Hook.Event != "UserPromptSubmit" || out.Hook.Title != waiting.Name {
			t.Fatal(got, err)
		}
		if strings.Contains(got, "private") {
			t.Fatal("the message is in the answer")
		}
	}
	info, err := os.Stat(filepath.Join(dir, "names", session+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
}

func TestAnUnnamedConversationGetsItsName(t *testing.T) {
	dir := t.TempDir()
	if err := Write(dir, session, Handover{Conversation: "c1", Name: "n"}); err != nil {
		t.Fatal(err)
	}
	if got := answer(t, dir, session, `{"session_id":"c1"}`); !strings.Contains(got, `"sessionTitle":"n"`) {
		t.Error(got)
	}
}

func TestNothingIsSaidOtherwise(t *testing.T) {
	dir := t.TempDir()
	if got := answer(t, dir, session, input("c1", "old")); got != "" {
		t.Error("no file:", got)
	}
	if err := Write(dir, session, waiting); err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct{ id, input string }{
		"another conversation": {session, input("c2", "old")},
		"renamed meanwhile":    {session, input("c1", "theirs")},
		"named meanwhile":      {session, input("c1", "")},
		"not JSON":             {session, "nonsense"},
		"no input":             {session, ""},
		"huge input":           {session, `{"session_id":"c1","session_title":"old","prompt":"` + strings.Repeat("x", maxPayload) + `"}`},
		"outside a session":    {"", input("c1", "old")},
		"a hostile id":         {"../../names/" + session, input("c1", "old")},
	} {
		if got := answer(t, dir, c.id, c.input); got != "" {
			t.Errorf("%s: %s", what, got)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "names", session+".json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := answer(t, dir, session, input("c1", "old")); got != "" {
		t.Error("broken file:", got)
	}
}

func TestRemove(t *testing.T) {
	dir := t.TempDir()
	if err := Remove(dir, session); err != nil {
		t.Fatal("nothing to remove:", err)
	}
	if err := Write(dir, session, waiting); err != nil {
		t.Fatal(err)
	}
	if err := Remove(dir, session); err != nil {
		t.Fatal(err)
	}
	if got := answer(t, dir, session, input("c1", "old")); got != "" {
		t.Error(got)
	}
	if Write(dir, "../x", waiting) == nil || Remove(dir, "../x") == nil {
		t.Error("a path as an id")
	}
}
