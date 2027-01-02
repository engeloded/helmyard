package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

func said(text string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-01-02T03:04:05Z","message":{"stop_reason":"tool_use","content":[{"type":"text","text":%q}]}}`, text)
}

func asked(text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-01-02T03:04:05Z","message":{"content":%q}}`, text)
}

func transcriptOf(t *testing.T, format runtime.TranscriptFormat, text string) File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "conversation.jsonl")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return File{ID: "11111111-2222-3333-4444-555555555555", Path: path, Format: format}
}

func add(t *testing.T, file File, text string) {
	t.Helper()
	f, err := os.OpenFile(file.Path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func textsOf(entries []Entry) []string {
	var out []string
	for _, e := range entries {
		if e.Kind == KindSkipped {
			out = append(out, "skipped")
			continue
		}
		out = append(out, e.Text)
	}
	return out
}

func numbered(from, to int) (lines string, texts []string) {
	var b strings.Builder
	for i := from; i < to; i++ {
		// Lines of many lengths, so that the edges of the chunks fall anywhere.
		text := fmt.Sprintf("%d:%s", i, strings.Repeat("é", i%37))
		b.WriteString(said(text) + "\n")
		texts = append(texts, text)
	}
	return b.String(), texts
}

// all pages back from the latest page to the start, with its pages in front of it.
func all(t *testing.T, file File, lim limits) (entries []Entry, newer string) {
	t.Helper()
	p, err := read(file, lim, (*reading).latest)
	if err != nil {
		t.Fatal(err)
	}
	entries, newer = p.Entries, p.Newer
	for pages := 0; p.Older != ""; pages++ {
		if pages > 1000 {
			t.Fatal("the pages do not end")
		}
		older := p.Older
		if p, err = read(file, lim, func(r *reading) (Page, error) { return r.before(older) }); err != nil {
			t.Fatal(err)
		}
		if p.Newer != "" {
			t.Fatal("an older page has a cursor to follow")
		}
		entries = slices.Concat(p.Entries, entries)
	}
	return entries, newer
}

func follow(t *testing.T, file File, lim limits, cursor string) (entries []Entry, newer string) {
	t.Helper()
	for range 1000 {
		p, err := read(file, lim, func(r *reading) (Page, error) { return r.after(cursor) })
		if err != nil {
			t.Fatal(err)
		}
		entries, cursor = append(entries, p.Entries...), p.Newer
		if !p.More {
			return entries, cursor
		}
	}
	t.Fatal("following does not end")
	return nil, ""
}

func TestPagesHaveNoGapAndNoDuplicate(t *testing.T) {
	text, want := numbered(0, 230)
	for _, chunk := range []int64{1, 7, 100, 131, 4096, 1 << 20} {
		file := transcriptOf(t, runtime.TranscriptFormatClaude, text)
		lim := limits{entries: 9, read: max(chunk*3, 2000), send: 1 << 20, chunk: chunk}
		got, _ := all(t, file, lim)
		if !slices.Equal(textsOf(got), want) {
			t.Fatalf("chunk %d: %d entries, want %d", chunk, len(got), len(want))
		}
		ids := map[string]bool{}
		for _, e := range got {
			if ids[e.ID] {
				t.Fatalf("chunk %d: %s twice", chunk, e.ID)
			}
			ids[e.ID] = true
		}
	}
}

func TestPagesWhileTheFileGrows(t *testing.T) {
	text, want := numbered(0, 40)
	file := transcriptOf(t, runtime.TranscriptFormatClaude, text)
	lim := limits{entries: 7, read: 4000, send: 1 << 20, chunk: 90}
	p, err := read(file, lim, (*reading).latest)
	if err != nil {
		t.Fatal(err)
	}
	got, older, newer := p.Entries, p.Older, p.Newer
	for n := 40; older != ""; n += 3 {
		more, texts := numbered(n, n+3)
		add(t, file, more)
		want = append(want, texts...)
		p, err := read(file, lim, func(r *reading) (Page, error) { return r.before(older) })
		if err != nil {
			t.Fatal(err)
		}
		var added []Entry
		added, newer = follow(t, file, lim, newer)
		got, older = slices.Concat(p.Entries, got, added), p.Older
	}
	if !slices.Equal(textsOf(got), want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
}

func TestHalfWrittenLineWaits(t *testing.T) {
	line := said("second")
	file := transcriptOf(t, runtime.TranscriptFormatClaude, said("first")+"\n"+line[:30])
	got, newer := all(t, file, pageLimits)
	if want := []string{"first"}; !slices.Equal(textsOf(got), want) {
		t.Fatalf("got %q", textsOf(got))
	}
	p, err := After(file, newer)
	if err != nil || len(p.Entries) != 0 || p.More || p.Newer != newer {
		t.Fatalf("half a line gave %+v, %v", p, err)
	}
	add(t, file, line[30:]+"\n")
	added, _ := follow(t, file, pageLimits, newer)
	if want := []string{"second"}; !slices.Equal(textsOf(added), want) {
		t.Fatalf("got %q", textsOf(added))
	}
}

func TestEmptyFile(t *testing.T) {
	for _, start := range []string{"", said("first")[:20]} {
		file := transcriptOf(t, runtime.TranscriptFormatClaude, start)
		got, newer := all(t, file, pageLimits)
		if len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
		add(t, file, strings.TrimPrefix(said("first"), start)+"\n")
		if added, _ := follow(t, file, pageLimits, newer); !slices.Equal(textsOf(added), []string{"first"}) {
			t.Fatalf("after %q: %q", start, textsOf(added))
		}
	}
}

// A line longer than a page may read is left out, and nothing around it is.
func TestTooLongLine(t *testing.T) {
	lim := limits{entries: 60, read: 1000, send: 1 << 20, chunk: 300}
	for _, size := range []int{900, 1000, 1100, 2500, 5000} {
		file := transcriptOf(t, runtime.TranscriptFormatClaude, said("before")+"\n")
		_, newer := all(t, file, lim)
		add(t, file, said(strings.Repeat("x", size))+"\n"+said("after")+"\n")
		want := []string{"before", "skipped", "after"}
		got, _ := all(t, file, lim)
		if len(got) != 3 || got[0].Text != "before" || got[2].Text != "after" || size >= 1000 && !slices.Equal(textsOf(got), want) {
			t.Fatalf("size %d backwards: %d entries", size, len(got))
		}
		added, _ := follow(t, file, lim, newer)
		if len(added) != 2 || added[1].Text != "after" || size >= 1000 && added[0].Kind != KindSkipped {
			t.Fatalf("size %d forwards: %d entries", size, len(added))
		}
	}
}

func TestTooLongLineStillBeingWritten(t *testing.T) {
	lim := limits{entries: 60, read: 1000, send: 1 << 20, chunk: 300}
	line := said(strings.Repeat("x", 6000))
	file := transcriptOf(t, runtime.TranscriptFormatClaude, said("before")+"\n"+line[:4000])
	got, newer := all(t, file, lim)
	if !slices.Equal(textsOf(got), []string{"before"}) {
		t.Fatalf("got %d entries", len(got))
	}
	add(t, file, line[4000:]+"\n"+said("after")+"\n")
	if added, _ := follow(t, file, lim, newer); !slices.Equal(textsOf(added), []string{"after"}) {
		t.Fatalf("got %d entries", len(added))
	}
}

// Many lines that hold nothing of the conversation are read over several pages.
func TestBookkeepingIsPassedOver(t *testing.T) {
	file := transcriptOf(t, runtime.TranscriptFormatClaude,
		said("before")+"\n"+strings.Repeat(`{"type":"progress","x":"`+strings.Repeat("x", 180)+`"}`+"\n", 40)+said("after")+"\n")
	lim := limits{entries: 60, read: 1000, send: 1 << 20, chunk: 300}
	if got, _ := all(t, file, lim); !slices.Equal(textsOf(got), []string{"before", "after"}) {
		t.Fatalf("got %q", textsOf(got))
	}
}

func TestBrokenAndUnknownLines(t *testing.T) {
	file := transcriptOf(t, runtime.TranscriptFormatClaude, said("one")+"\n{\"type\":\n\n\x00\x01\n{\"type\":\"from-the-future\"}\n"+said("two")+"\n")
	p, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	// Each of the two that are no JSON has a notice in its place, and the new type has no words.
	if !slices.Equal(textsOf(p.Entries), []string{"one", "", "", "two"}) || p.Entries[1].Why != UnknownNotJSON || p.Entries[2].Why != UnknownNotJSON {
		t.Fatalf("got %q", textsOf(p.Entries))
	}
}

func TestCursorOfAnotherFile(t *testing.T) {
	text, _ := numbered(0, 100)
	file := transcriptOf(t, runtime.TranscriptFormatClaude, text)
	p, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	again := func(what string, f File, cursor string) {
		t.Helper()
		if _, err := Before(f, cursor); !errors.Is(err, ErrStartAgain) {
			t.Errorf("%s, before: %v", what, err)
		}
		if _, err := After(f, cursor); !errors.Is(err, ErrStartAgain) {
			t.Errorf("%s, after: %v", what, err)
		}
	}
	other := file
	other.ID = "99999999-2222-3333-4444-555555555555"
	again("after /clear", other, p.Older)
	for _, bad := range []string{"", "x", "../../etc/passwd~1~0", p.Conversation + "~-1", p.Conversation + "~3", p.Conversation + "~999999999999999999"} {
		again(strconv.Quote(bad), file, bad)
	}
	if err := os.WriteFile(file.Path, []byte(said("short")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	again("after the file shrank", file, p.Older)
	again("after the file shrank", file, p.Newer)
	replacement := file.Path + ".new"
	if err := errors.Join(os.WriteFile(replacement, []byte(text), 0o600), os.Rename(replacement, file.Path)); err != nil {
		t.Fatal(err)
	}
	again("after the file was replaced", file, p.Older)
}

// However long the conversation, a page reads and sends only so much.
func TestPageIsBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	line := said(strings.Repeat("y", 20<<10)) + "\n"
	for range 2000 {
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := open(File{ID: "a", Path: path, Format: runtime.TranscriptFormatClaude}, pageLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer r.f.Close()
	p, err := r.latest()
	if err != nil {
		t.Fatal(err)
	}
	if used := pageLimits.read - r.left; used > 1<<20+setupReach {
		t.Errorf("read %d bytes for one page", used)
	}
	body, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > pageLimits.send+64<<10 || len(p.Entries) == 0 || p.Older == "" {
		t.Errorf("a page of %d bytes with %d entries", len(body), len(p.Entries))
	}
}

func TestLongTextsComeOnRequest(t *testing.T) {
	long := strings.Repeat("é", 40<<10)
	output := strings.Repeat("line of output\n", 3000)
	result, err := json.Marshal(map[string]any{"type": "user", "toolUseResult": map[string]any{"stdout": output, "stderr": ""},
		"message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": output}}}})
	if err != nil {
		t.Fatal(err)
	}
	file := transcriptOf(t, runtime.TranscriptFormatClaude, asked(long)+"\n"+string(result)+"\n")
	p, err := Latest(file)
	if err != nil || len(p.Entries) != 2 {
		t.Fatalf("%d entries, %v", len(p.Entries), err)
	}
	message, ran := p.Entries[0], p.Entries[1]
	if !message.Cut || len(message.Text) > maxMessage || !strings.HasPrefix(long, message.Text) {
		t.Errorf("message of %d bytes, cut %v", len(message.Text), message.Cut)
	}
	if !ran.Cut || len(ran.Result.Output) > maxOutput || ran.Result.Lines != 3000 || !strings.HasPrefix(ran.Result.Output, "line") {
		t.Errorf("output of %d bytes, %d lines, cut %v", len(ran.Result.Output), ran.Result.Lines, ran.Cut)
	}
	whole, err := ReadEntry(file, p.Conversation, ran.ID)
	if err != nil || whole.Cut || whole.Result.Output != strings.TrimRight(output, "\n") || whole.ID != ran.ID {
		t.Errorf("the whole output: %d bytes, cut %v, %v", len(whole.Result.Output), whole.Cut, err)
	}
	for _, id := range []string{"", "1.0", "0.9", "99999999.0", "x"} {
		if _, err := ReadEntry(file, p.Conversation, id); err == nil {
			t.Errorf("entry %q was found", id)
		}
	}
	if _, err := ReadEntry(file, "other~1", ran.ID); !errors.Is(err, ErrStartAgain) {
		t.Errorf("of another conversation: %v", err)
	}
}

func TestPhotos(t *testing.T) {
	photo := func(mediaType string) string {
		return `{"type":"image","source":{"type":"base64","media_type":"` + mediaType + `","data":"aGVsbG8="}}`
	}
	file := transcriptOf(t, runtime.TranscriptFormatClaude,
		`{"type":"user","message":{"content":[{"type":"text","text":"look"},`+photo("image/png")+`,`+photo("image/svg+xml")+`]}}`+"\n")
	p, err := Latest(file)
	if err != nil || len(p.Entries) != 1 || p.Entries[0].Photos != 2 {
		t.Fatalf("%+v, %v", p.Entries, err)
	}
	mediaType, data, err := ReadPhoto(file, p.Conversation, p.Entries[0].ID, 0)
	if err != nil || mediaType != "image/png" || string(data) != "hello" {
		t.Errorf("photo: %s %q %v", mediaType, data, err)
	}
	// An SVG can hold a script.
	for _, n := range []int{-1, 1, 2} {
		if _, _, err := ReadPhoto(file, p.Conversation, p.Entries[0].ID, n); !errors.Is(err, ErrNoEntry) {
			t.Errorf("photo %d: %v", n, err)
		}
	}
}

func TestEveryFormatHasAReader(t *testing.T) {
	for _, h := range []store.Harness{store.HarnessClaude, store.HarnessCodex} {
		if format := runtime.FormatOf(h); !Readable(format) {
			t.Errorf("no reader for %q", format)
		}
	}
	if Readable("") {
		t.Error("a nothing is readable")
	}
}

func TestCommandThatOutlivesAStoppedTurn(t *testing.T) {
	event := func(payload string) string { return `{"type":"event_msg","payload":{` + payload + `}}` + "\n" }
	file := transcriptOf(t, runtime.TranscriptFormatCodex, event(`"type":"task_started"`)+event(`"type":"turn_aborted"`))
	before, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	add(t, file, event(`"type":"item_completed","item":{"type":"CommandExecution","id":"c1","command":["sleep","40"]}`))
	p, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	if before.Turn != TurnEnded || p.Turn != TurnEnded || len(p.Entries) != 2 {
		t.Fatalf("turn = %q, then %q with %d entries", before.Turn, p.Turn, len(p.Entries))
	}
}

func TestShortenDiffs(t *testing.T) {
	long := newFileDiff(strings.Repeat("a line of code\n", 1000))
	all := []Change{newChange("a", ChangeNew, long), newChange("b", "", "@@ -1,1 +1,1 @@\n-x\n+y\n"), newChange("c", "", long), newChange("d", "", long), newChange("e", "", long)}
	short := Entry{Result: &Result{Changes: all}}.shorten().Result.Changes
	total := 0
	for i, c := range short {
		total += len(c.Diff)
		if c.Lines != all[i].Lines || c.Added != all[i].Added || len(c.Diff) > maxDiff || !strings.HasPrefix(all[i].Diff, c.Diff) || (c.Diff != "" && !strings.HasSuffix(c.Diff, "\n")) {
			t.Errorf("%s: %d bytes for %d lines, ends %q", c.Path, len(c.Diff), c.Lines, c.Diff[max(0, len(c.Diff)-20):])
		}
	}
	if total > maxDiffs || short[1].Diff != all[1].Diff || len(all[0].Diff) != len(long) {
		t.Errorf("%d bytes in all, the short one %q, the original has %d", total, short[1].Diff, len(all[0].Diff))
	}
}

// Going back to an earlier message leaves the file as it is. Codex goes on in another one, whose
// first line says up to where the first still counts.
func TestCodexAfterGoingBack(t *testing.T) {
	const talk, part1, part2 = "01a2b272-8103-7951-81d3-c0a920abe46a", "01a2b274-9981-77d2-86f7-6a42c36d6422", "01a2b278-f62f-7c31-ad9a-fda0a54d0c16"
	dir := filepath.Join(t.TempDir(), "2026", "12", "26")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	turn := func(text string) string {
		return `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n" +
			fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":%q}]}}}`, text) + "\n" +
			fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","content":[{"type":"Text","text":%q}]}}}`, "to "+text) + "\n" +
			`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"x"}}` + "\n"
	}
	put := func(name, base string, end int, turns ...string) File {
		meta := `{"type":"session_meta","payload":{}}`
		if base != "" {
			meta = fmt.Sprintf(`{"type":"session_meta","payload":{"history_base":{"thread_id":%q,"end_byte_offset":%d}}}`, base, end)
		}
		path := filepath.Join(dir, "rollout-2026-12-26T15-02-"+name+".jsonl")
		if err := os.WriteFile(path, []byte(meta+"\n"+strings.Join(turns, "")), 0o600); err != nil {
			t.Fatal(err)
		}
		return File{ID: talk, Path: path, Format: runtime.TranscriptFormatCodex}
	}
	meta := len(`{"type":"session_meta","payload":{}}`) + 1
	first := put("01-"+talk, "", 0, turn("a"), turn("b"), turn("c"))
	before, err := Latest(first)
	if err != nil {
		t.Fatal(err)
	}
	second := put("02-"+talk+"_"+part1, talk, meta+2*len(turn("a")))
	want := func(step string, file File, texts ...string) {
		t.Helper()
		for _, chunk := range []int64{7, 100, 1 << 20} {
			entries, _ := all(t, file, limits{entries: 2, read: 1 << 20, send: 1 << 20, chunk: chunk})
			if got := textsOf(entries); !slices.Equal(got, texts) {
				t.Errorf("%s, read by %d: %q, want %q", step, chunk, got, texts)
			}
		}
	}
	want("before", first, "a", "to a", "", "b", "to b", "", "c", "to c", "")
	want("gone back, nothing written yet", second, "a", "to a", "", "b", "to b", "")
	p, err := Latest(second)
	if err != nil || p.Turn != TurnEnded {
		t.Fatalf("turn %q, %v", p.Turn, err)
	}
	add(t, second, turn("B"))
	more, _ := follow(t, second, pageLimits, p.Newer)
	if got := textsOf(more); !slices.Equal(got, []string{"B", "to B", ""}) {
		t.Errorf("followed %q", got)
	}
	if e, err := ReadEntry(second, p.Conversation, more[0].ID); err != nil || e.Text != "B" {
		t.Errorf("the entry in the second file: %q, %v", e.Text, err)
	}
	if e, err := ReadEntry(second, p.Conversation, p.Entries[0].ID); err != nil || e.Text != "a" {
		t.Errorf("the entry in the first file: %q, %v", e.Text, err)
	}
	if got := messagesFrom(t, second, p.Entries[0].ID); !slices.Equal(got, []string{"a", "b", "B"}) {
		t.Errorf("the messages from the first on: %q", got)
	}
	if _, err := After(second, before.Newer); !errors.Is(err, ErrStartAgain) {
		t.Errorf("a cursor from before: %v", err)
	}
	want("again, to the second file's own turn", put("03-"+talk+"_"+part2, part1, int(fileSize(t, second.Path))), "a", "to a", "", "b", "to b", "", "B", "to B", "")
	if err := os.Remove(first.Path); err != nil {
		t.Fatal(err)
	}
	want("the first file is gone", second, "B", "to B", "")
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// messagesFrom are the texts of the user's messages from that entry on.
func messagesFrom(t *testing.T, file File, id string) []string {
	t.Helper()
	p, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := MessagesFrom(file, p.Conversation, id)
	if err != nil {
		t.Fatal(err)
	}
	return textsOf(messages)
}

func TestMessagesFrom(t *testing.T) {
	file := File{ID: "s", Path: filepath.Join(t.TempDir(), "s.jsonl"), Format: runtime.TranscriptFormatClaude}
	long := strings.Repeat("long ", 30_000)
	lines := `{"type":"user","message":{"role":"user","content":"a"}}` + "\n" +
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"to a"}]}}` + "\n" +
		fmt.Sprintf(`{"type":"user","message":{"role":"user","content":%q}}`, long) + "\n" +
		`{"type":"system","subtype":"compact_boundary","content":"Conversation compacted"}` + "\n" +
		`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"look"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}]}}` + "\n" +
		`{"type":"user","message":{"role":"user","content":"not yet wri`
	if err := os.WriteFile(file.Path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	mine := slices.DeleteFunc(slices.Clone(p.Entries), func(e Entry) bool { return e.Kind != KindUser })
	messages, err := MessagesFrom(file, p.Conversation, mine[1].ID)
	if err != nil || len(messages) != 2 || strings.TrimSpace(messages[0].Text) != strings.TrimSpace(long) || messages[1].Text != "look" || messages[1].Photos != 1 {
		t.Errorf("past a compaction: %d messages, %v", len(messages), err)
	}
	for name, id := range map[string]string{"of the agent": p.Entries[1].ID, "none": "7.0"} {
		if _, err := MessagesFrom(file, p.Conversation, id); err == nil {
			t.Errorf("an entry %s is taken for a message of the user", name)
		}
	}
	if _, err := MessagesFrom(file, "other~1", mine[0].ID); !errors.Is(err, ErrStartAgain) {
		t.Errorf("of another conversation: %v", err)
	}
}
