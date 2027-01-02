package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// Codex records the encoded images before its display event. The records have different item IDs.
func codexResponseWithPhotos(turn string, sources ...[2]string) string {
	type object = map[string]any
	content := []object{}
	kinds := []string{}
	metadata := []object{}
	for i, source := range sources {
		content = append(content,
			object{"type": "input_text", "text": fmt.Sprintf(`<image name=[Image #%d] path="%s">`, i+1, source[0])},
			object{"type": "input_image", "image_url": source[1], "detail": "auto"},
			object{"type": "input_text", "text": "</image>"},
		)
		kinds = append(kinds, "images.wrapper", "user.image", "images.wrapper")
		metadata = append(metadata, object{"provenance": object{"type": "harness", "hook": false}},
			object{"provenance": object{"type": "user"}}, object{"provenance": object{"type": "harness", "hook": false}})
	}
	raw, _ := json.Marshal(object{"type": "response_item", "payload": object{
		"type": "message", "id": "model-item", "role": "user", "content": content,
		"internal_chat_message_metadata_passthrough": object{"turn_id": turn, "content_item_kinds": kinds, "content_item_metadata": metadata},
	}})
	return string(raw) + "\n"
}

func codexUserPhotoEvent(content string) string {
	return `{"type":"event_msg","payload":{"type":"item_completed","turn_id":"our-turn","item":{"type":"UserMessage","id":"display-item","content":[` + content + `]}}}` + "\n"
}

func TestCodexPhotosAcrossPageDirectionsAndEntryLookup(t *testing.T) {
	const first = "/fake/codex-clipboard-first.png"
	const second = "/fake/codex-clipboard-second.jpg"
	file := transcriptOf(t, runtime.TranscriptFormatCodex, codexUserPhotoEvent(`{"type":"text","text":"first message"}`))
	start, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	add(t, file, codexResponseWithPhotos("our-turn", [2]string{first, "data:image/png;base64,b25l"}, [2]string{second, "data:image/jpeg;base64,dHdv"}))
	start, err = After(file, start.Newer)
	if err != nil || len(start.Entries) != 0 {
		t.Fatalf("the provider record is a hidden duplicate: %+v, %v", start.Entries, err)
	}
	add(t, file, codexUserPhotoEvent(`{"type":"local_image","path":"/fake/codex-clipboard-first.png"},{"type":"text","text":"[Image #1] [Image #2] Look"},{"type":"image","image_url":"data:image/webp;base64,dGhyZWU="},{"type":"local_image","path":"/fake/codex-clipboard-second.jpg"}`)+
		codexUserPhotoEvent(`{"type":"text","text":"last message"}`))
	// Leave little budget for ordinary page reads beyond the display event. Photo lookups must
	// still produce the same ordering as the entry endpoint, which has a full read budget.
	lim := limits{entries: 1, read: 512, send: 256 << 10, chunk: 32, localPhotos: true}
	last, err := read(file, lim, (*reading).latest)
	if err != nil {
		t.Fatal(err)
	}
	back, err := read(file, lim, func(r *reading) (Page, error) { return r.before(last.Older) })
	if err != nil {
		t.Fatal(err)
	}
	forward, err := read(file, lim, func(r *reading) (Page, error) { return r.after(start.Newer) })
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Entries) != 1 || len(forward.Entries) != 1 || back.Entries[0].ID != forward.Entries[0].ID {
		t.Fatalf("photo message differs across pages: %+v, %+v", back.Entries, forward.Entries)
	}
	for _, e := range []Entry{back.Entries[0], forward.Entries[0]} {
		if e.Text != "Look" || e.Photos != 3 {
			t.Fatalf("photo message: %+v", e)
		}
	}
	id := forward.Entries[0].ID
	e, err := ReadEntry(file, forward.Conversation, id)
	if err != nil || e.Text != "Look" || e.Photos != 3 {
		t.Fatalf("entry lookup: %+v, %v", e, err)
	}
	messages, err := MessagesFrom(file, forward.Conversation, id)
	if err != nil || len(messages) != 2 || messages[0].Photos != 3 {
		t.Fatalf("edit lookup lost the photo count: %+v, %v", messages, err)
	}
	for i, want := range [][2]string{{"image/png", "one"}, {"image/webp", "three"}, {"image/jpeg", "two"}} {
		kind, data, err := ReadPhoto(file, forward.Conversation, id, i)
		if err != nil || kind != want[0] || string(data) != want[1] {
			t.Fatalf("photo %d: %s %q %v", i, kind, data, err)
		}
	}
}

func TestCodexPhotoFallbackWhenBytesDoNotBelongToTheMessage(t *testing.T) {
	const path = "/fake/codex-clipboard-one.png"
	const pasted = `{"type":"local_image","path":"/fake/codex-clipboard-one.png"}`
	image := [2]string{path, "data:image/png;base64,b25l"}
	for name, record := range map[string]string{
		"missing":             "",
		"other turn":          codexResponseWithPhotos("other-turn", image),
		"other path":          codexResponseWithPhotos("our-turn", [2]string{"/fake/other.png", image[1]}),
		"gap between records": codexResponseWithPhotos("our-turn", image) + `{"type":"turn_context","payload":{}}` + "\n",
		"different role":      strings.Replace(codexResponseWithPhotos("our-turn", image), `"role":"user"`, `"role":"assistant"`, 1),
		"hook image":          strings.Replace(codexResponseWithPhotos("our-turn", image), `"type":"user"`, `"type":"harness"`, 1),
		"external URL":        codexResponseWithPhotos("our-turn", [2]string{path, "https://example.com/example.png"}),
		"unknown MIME":        codexResponseWithPhotos("our-turn", [2]string{path, "data:image/svg+xml;base64,b25l"}),
		"bad base64":          codexResponseWithPhotos("our-turn", [2]string{path, "data:image/png;base64,b25!!!"}),
	} {
		t.Run(name, func(t *testing.T) {
			file := transcriptOf(t, runtime.TranscriptFormatCodex, record+codexUserPhotoEvent(pasted))
			page, err := Latest(file)
			if err != nil || len(page.Entries) != 1 || page.Entries[0].Photos != 0 || page.Entries[0].Text != "[Photo 1]" {
				t.Fatalf("fallback: %+v %v", page.Entries, err)
			}
			if _, _, err := ReadPhoto(file, page.Conversation, page.Entries[0].ID, 0); !errors.Is(err, ErrNoEntry) {
				t.Fatalf("a photo was found: %v", err)
			}
		})
	}
}

// The joined stream can place two otherwise matching records next to one another.
func TestCodexPhotosStayWithinTheirPhysicalTranscriptPart(t *testing.T) {
	response := codexResponseWithPhotos("our-turn", [2]string{"/fake/codex-clipboard-one.png", "data:image/png;base64,b25l"})
	display := codexUserPhotoEvent(`{"type":"local_image","path":"/fake/codex-clipboard-one.png"}`)
	j := &joined{}
	var offset int64
	for _, text := range []string{response, display} {
		file := transcriptOf(t, runtime.TranscriptFormatCodex, text)
		f, err := os.Open(file.Path)
		if err != nil {
			t.Fatal(err)
		}
		j.files = append(j.files, f)
		j.parts = append(j.parts, part{f: f, span: span{end: int64(len(text))}})
		offset += int64(len(text))
	}
	t.Cleanup(func() { _ = j.Close() })
	j.size = offset
	r := &reading{f: j, parse: parseCodex, lim: pageLimits}
	e := r.parseAt(int64(len(response)), []byte(display), nil).entries[0]
	if len(e.photos) != 0 || e.Text != "[Photo 1]" {
		t.Fatalf("a photo was recovered from another part: %+v", e)
	}
}

func TestCodexPhotosAreNotLoadedForGlances(t *testing.T) {
	const path = "/fake/codex-clipboard-one.png"
	file := transcriptOf(t, runtime.TranscriptFormatCodex, codexResponseWithPhotos("our-turn", [2]string{path, "data:image/png;base64,b25l"})+
		codexUserPhotoEvent(`{"type":"local_image","path":"/fake/codex-clipboard-one.png"}`))
	latest, err := Latest(file)
	if err != nil || len(latest.Entries) != 1 || latest.Entries[0].Photos != 1 {
		t.Fatalf("conversation page: %+v, %v", latest.Entries, err)
	}
	brief, err := read(file, glanceLimits, (*reading).latest)
	if err != nil || len(brief.Entries) != 1 || brief.Entries[0].Photos != 0 {
		t.Fatalf("glance page loaded photo bytes: %+v, %v", brief.Entries, err)
	}
}
