package chat

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// The lines have the shape that Claude Code 2.1.358 left after /rewind.
func TestClaudeAfterGoingBack(t *testing.T) {
	file := File{ID: "s", Path: filepath.Join(t.TempDir(), "s.jsonl"), Format: runtime.TranscriptFormatClaude}
	parent := func(id string) string {
		if id == "" {
			return "null"
		}
		return fmt.Sprintf("%q", id)
	}
	user := func(id, from, text string) string {
		return fmt.Sprintf(`{"parentUuid":%s,"type":"user","message":{"role":"user","content":%q},"uuid":%q}`, parent(from), text, id) + "\n"
	}
	agent := func(id, from, text string) string {
		return fmt.Sprintf(`{"parentUuid":%s,"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]},"uuid":%q}`, parent(from), text, id) + "\n"
	}
	result := func(id, from string) string {
		return fmt.Sprintf(`{"parentUuid":%s,"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":""}]},"uuid":%q}`, parent(from), id) + "\n"
	}
	midTurn := func(id, from, text string) string {
		return fmt.Sprintf(`{"parentUuid":%s,"type":"attachment","attachment":{"type":"queued_command","prompt":%q,"humanTurn":true},"uuid":%q}`, parent(from), text, id) + "\n"
	}
	news := func(id, from string) string {
		return user(id, from, "<task-notification>\n<task-id>1</task-id>\n<status>completed</status>\n<summary>made</summary>\n</task-notification>")
	}
	want := func(step string, texts ...string) {
		t.Helper()
		for _, chunk := range []int64{7, 1 << 20} {
			entries, _ := all(t, file, limits{entries: 2, read: 1 << 20, send: 1 << 20, chunk: chunk})
			got := slices.DeleteFunc(textsOf(entries), func(s string) bool { return s == "" })
			if !slices.Equal(got, texts) {
				t.Errorf("%s, read by %d: %q, want %q", step, chunk, got, texts)
			}
		}
	}

	if err := os.WriteFile(file.Path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	add(t, file, user("1", "", "a")+agent("2", "1", "to a")+user("3", "2", "b")+agent("4", "3", "to b")+user("5", "4", "c")+agent("6", "5", "to c"))
	want("before", "a", "to a", "b", "to b", "c", "to c")
	before, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	// Two calls at once have results with the same parent, and so can news of background work.
	add(t, file, result("7", "6")+result("8", "6")+news("9", "6")+user("10", "9", "d"))
	if _, err := After(file, before.Newer); err != nil {
		t.Errorf("a cursor while nothing was taken back: %v", err)
	}

	add(t, file, user("11", "2", "B"))
	want("back to b", "a", "to a", "B")
	if _, err := After(file, before.Newer); !errors.Is(err, ErrStartAgain) {
		t.Errorf("a cursor from before: %v", err)
	}
	p, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	add(t, file, agent("12", "11", "to B")+midTurn("13", "12", "meanwhile")+agent("14", "13", "to that"))
	if more, _ := follow(t, file, pageLimits, p.Newer); !slices.Equal(textsOf(more), []string{"to B", "meanwhile", "to that"}) {
		t.Errorf("followed %q", textsOf(more))
	}
	last := p.Entries[len(p.Entries)-1]
	if e, err := ReadEntry(file, p.Conversation, last.ID); err != nil || e.Text != "B" {
		t.Errorf("the entry after what was taken back: %q, %v", e.Text, err)
	}

	add(t, file, user("15", "12", "instead"))
	want("back to one that was read in the middle of a turn", "a", "to a", "B", "to B", "instead")
	add(t, file, user("16", "2", "b again"))
	want("back to the same one again", "a", "to a", "b again")
	if got := messagesFrom(t, file, p.Entries[0].ID); !slices.Equal(got, []string{"a", "b again"}) {
		t.Errorf("the messages from the first on: %q", got)
	}
	half := user("17", "", "A")
	add(t, file, half[:len(half)-5])
	want("the next one is half written", "a", "to a", "b again")
	add(t, file, half[len(half)-5:])
	want("back to the first one", "A")
	// Two that resumed one conversation write into one file. Each goes on from its own message.
	add(t, file, agent("20", "17", "to A")+user("21", "20", "one asks")+agent("22", "21", "to one")+user("23", "20", "two asks"))
	want("a second one has the same parent", "A", "to A", "two asks")
	p, err = Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	add(t, file, agent("24", "22", "more to one")+agent("25", "23", "to two"))
	want("the first goes on", "A", "to A", "one asks", "to one", "two asks", "more to one", "to two")
	if _, err := After(file, p.Newer); !errors.Is(err, ErrStartAgain) {
		t.Errorf("a cursor from before it came back: %v", err)
	}
	// From here on nobody can tell whose lines stand after a message.
	add(t, file, user("26", "20", "three asks"))
	want("back in a conversation of two", "A", "to A", "one asks", "to one", "two asks", "more to one", "to two", "three asks")

	if err := os.WriteFile(file.Path, []byte(user("17", "", "A")), 0o600); err != nil {
		t.Fatal(err)
	}
	want("the file is written anew", "A")
	unknown := `{"type":"user","message":{"role":"user","content":"x"},"uuid":"18"}` + "\n"
	add(t, file, unknown+unknown)
	want("two that do not say what they follow", "A", "x", "x")
}

// To read a long file takes a moment, in which the others are not held up.
func TestTakenBackReadsFilesAtOnce(t *testing.T) {
	open := func() *os.File {
		f, err := os.Create(filepath.Join(t.TempDir(), "s.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	slow, other := open(), open()
	busy := goneBackOf(slow.Name())
	busy.Lock()
	defer busy.Unlock()
	done := make(chan error)
	go func() {
		_, _, err := takenBack(other)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it waits for another file")
	}
}
