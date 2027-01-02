package chat

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func codexAgentPhotoFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/codex-agent-photos.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func codexAgentPhotoURL(t *testing.T, fixture string) (string, []byte) {
	t.Helper()
	url := strings.Split(strings.SplitN(fixture, `"image_url":"`, 2)[1], `"`)[0]
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(url, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	return url, data
}

func TestCodexAgentPhotosFromForwardedToolOutput(t *testing.T) {
	fixture := codexAgentPhotoFixture(t)
	file := transcriptOf(t, runtime.TranscriptFormatCodex, "")
	start, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	add(t, file, fixture)
	page, err := After(file, start.Newer)
	if err != nil || len(page.Entries) != 3 {
		t.Fatalf("following produced %d entries, want two ImageViews and one attachment entry (error: %v)", len(page.Entries), err)
	}
	for _, view := range page.Entries[:2] {
		if view.Tool == nil || view.Tool.Verb != VerbRead || view.Photos != 0 {
			t.Fatal("a reference-only ImageView should remain a read")
		}
	}
	attachment := page.Entries[2]
	if attachment.Kind != KindPhotos || attachment.Photos != 2 || attachment.Text != "" {
		t.Fatal("the attachment row should contain both images from the tool output, without its diagnostic text")
	}
	reloaded, err := Latest(file)
	if err != nil || len(reloaded.Entries) != 3 || reloaded.Entries[2].ID != attachment.ID || reloaded.Entries[2].Photos != 2 {
		t.Fatal("the same attachment should be visible after reopening the conversation")
	}
	for i, want := range [][2]int{{4, 2}, {2, 4}} {
		mediaType, data, err := ReadPhoto(file, page.Conversation, attachment.ID, i)
		if err != nil || mediaType != "image/png" {
			t.Fatalf("image %d: got %q (%v)", i, mediaType, err)
		}
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || [2]int{config.Width, config.Height} != want {
			t.Fatalf("image %d: got dimensions %dx%d (%v), want %v", i, config.Width, config.Height, err, want)
		}
	}
	other := transcriptOf(t, runtime.TranscriptFormatCodex, fixture)
	if _, _, err := ReadPhoto(other, page.Conversation, attachment.ID, 0); !errors.Is(err, ErrStartAgain) {
		t.Fatalf("a different transcript must reject this conversation cursor: %v", err)
	}
}

func TestCodexAgentPhotoSources(t *testing.T) {
	fixture := codexAgentPhotoFixture(t)
	lines := strings.Split(strings.TrimSpace(fixture), "\n")
	output := lines[len(lines)-1]
	firstURL, png := codexAgentPhotoURL(t, output)
	for label, url := range map[string]string{
		"remote":       "https://example.test/photo.png",
		"file URL":     "file:///example/artifacts/desktop.png",
		"path":         "/example/artifacts/desktop.png",
		"non-raster":   "data:image/svg+xml;base64,PHN2Zy8+",
		"wrong format": "data:image/png;base64,PHN2Zy8+",
		"bad base64":   firstURL + "!",
		"too big":      "data:image/png;base64," + strings.Repeat("A", 7<<20),
	} {
		t.Run(label, func(t *testing.T) {
			file := transcriptOf(t, runtime.TranscriptFormatCodex, strings.Replace(output, firstURL, url, 1)+"\n")
			page, err := Latest(file)
			if err != nil || len(page.Entries) != 1 || page.Entries[0].Photos != 2 {
				t.Fatalf("the unavailable photo should retain its position (error: %v)", err)
			}
			id := page.Entries[0].ID
			if _, _, err := ReadPhoto(file, page.Conversation, id, 0); !errors.Is(err, ErrNoEntry) {
				t.Fatalf("unavailable source should be refused: %v", err)
			}
			if _, _, err := ReadPhoto(file, page.Conversation, id, 1); err != nil {
				t.Fatalf("the other photo should remain available: %v", err)
			}
		})
	}
	t.Run("local references never open a file", func(t *testing.T) {
		filePath := filepath.Join(t.TempDir(), "actual.png")
		if err := os.WriteFile(filePath, png, 0o600); err != nil {
			t.Fatal(err)
		}
		view := strings.Replace(lines[1], "/example/artifacts/desktop.png", filePath, 1)
		file := transcriptOf(t, runtime.TranscriptFormatCodex, view+"\n")
		page, err := Latest(file)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].Photos != 0 {
			t.Fatal("a reference to an existing local file should remain a read")
		}
		if _, _, err := ReadPhoto(file, page.Conversation, page.Entries[0].ID, 0); !errors.Is(err, ErrNoEntry) {
			t.Fatalf("local file must remain unavailable: %v", err)
		}
	})
	t.Run("missing tool output provenance", func(t *testing.T) {
		for _, line := range []string{
			strings.Replace(output, `"call_id":"call-screenshots",`, "", 1),
			strings.Replace(output, `"type":"custom_tool_call_output"`, `"type":"message","role":"user"`, 1),
			strings.Replace(output, `"type":"custom_tool_call_output"`, `"type":"function_call_output"`, 1),
			strings.ReplaceAll(output, `"type":"input_image"`, `"type":"input_text"`),
		} {
			file := transcriptOf(t, runtime.TranscriptFormatCodex, line+"\n")
			page, err := Latest(file)
			if err != nil || len(page.Entries) != 0 {
				t.Fatal("only typed tool output can provide an attachment")
			}
		}
	})
	t.Run("attachment count is bounded", func(t *testing.T) {
		part := `{"type":"input_image","image_url":"` + firstURL + `"}`
		extra := `{"type":"input_image","image_url":42},`
		output := strings.Replace(output, `"output":[`, `"output":[`+strings.Repeat(part+",", 4)+extra, 1)
		file := transcriptOf(t, runtime.TranscriptFormatCodex, output+"\n")
		page, err := Latest(file)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].Photos != 4 {
			t.Fatal("the first four photo slots should remain usable regardless of later parts")
		}
	})
	t.Run("malformed image part preserves siblings", func(t *testing.T) {
		output := strings.Replace(output, `"image_url":"`+firstURL+`"`, `"image_url":42`, 1)
		file := transcriptOf(t, runtime.TranscriptFormatCodex, output+"\n")
		page, err := Latest(file)
		if err != nil || len(page.Entries) != 1 || page.Entries[0].Photos != 2 {
			t.Fatal("an invalid image field should retain its slot")
		}
		id := page.Entries[0].ID
		if _, _, err := ReadPhoto(file, page.Conversation, id, 0); !errors.Is(err, ErrNoEntry) {
			t.Fatalf("the invalid field should be unavailable: %v", err)
		}
		if _, _, err := ReadPhoto(file, page.Conversation, id, 1); err != nil {
			t.Fatalf("the other attachment should stay usable: %v", err)
		}
	})
}

func TestCodexAgentPhotosFromLargeBatch(t *testing.T) {
	fixture := codexAgentPhotoFixture(t)
	firstURL, pixel := codexAgentPhotoURL(t, fixture)
	secondURL, _ := codexAgentPhotoURL(t, strings.SplitN(fixture, firstURL, 2)[1])
	// An ancillary PNG chunk brings each valid image to exactly the 5 MiB limit.
	chunkSize := (5 << 20) - len(pixel) - 12
	chunk := make([]byte, chunkSize+12)
	binary.BigEndian.PutUint32(chunk, uint32(chunkSize))
	copy(chunk[4:8], "heLm")
	binary.BigEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[4:len(chunk)-4]))
	image := bytes.Join([][]byte{pixel[:len(pixel)-12], chunk, pixel[len(pixel)-12:]}, nil)
	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	file := transcriptOf(t, runtime.TranscriptFormatCodex, "")
	start, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	batch := strings.NewReplacer(firstURL, url, secondURL, url).Replace(fixture)
	part := `{"type":"input_image","image_url":"` + url + `","detail":"original"},`
	batch = strings.Replace(batch, `"output":[`, `"output":[`+part+part, 1)
	add(t, file, batch)
	latest, err := Latest(file)
	if err != nil || len(latest.Entries) != 3 || latest.Entries[2].Photos != 4 {
		t.Fatalf("all four images should appear after reload (error: %v)", err)
	}
	attachment := latest.Entries[2]
	for _, read := range []struct {
		name string
		page func() (Page, error)
	}{
		{"following", func() (Page, error) { return After(file, start.Newer) }},
		{"older page", func() (Page, error) { return Before(file, latest.Newer) }},
	} {
		t.Run(read.name, func(t *testing.T) {
			page, err := read.page()
			if err != nil || len(page.Entries) != 3 || page.Entries[2].Photos != 4 {
				t.Fatalf("all four images should appear in the large batch (error: %v)", err)
			}
			if page.Entries[2].ID != attachment.ID {
				t.Fatal("the attachment entry should keep its ID across reads")
			}
		})
	}
	_, got, err := ReadPhoto(file, latest.Conversation, attachment.ID, 3)
	if err != nil || !bytes.Equal(got, image) {
		t.Fatalf("a photo lookup should read the same large record (error: %v)", err)
	}
	t.Run("record over the read budget", func(t *testing.T) {
		oversized := transcriptOf(t, runtime.TranscriptFormatCodex, "")
		start, err := Latest(oversized)
		if err != nil {
			t.Fatal(err)
		}
		// Put this record first so both read directions reach the budget in one page.
		_, output, _ := strings.Cut(batch, `"output":[`)
		tooMany := `{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"too-many","output":[` + part + output
		add(t, oversized, tooMany)
		latest, reloadErr := Latest(oversized)
		following, followErr := After(oversized, start.Newer)
		for _, page := range []Page{latest, following} {
			if len(page.Entries) != 1 || page.Entries[0].Kind != KindSkipped {
				t.Fatalf("an oversized record should show the skipped-entry notice (%v, %v)", reloadErr, followErr)
			}
		}
	})
}

func TestCodexAgentPhotoLimitsDimensions(t *testing.T) {
	fixture := codexAgentPhotoFixture(t)
	url, data := codexAgentPhotoURL(t, fixture)
	// Resize the declared PNG canvas without allocating its pixels.
	binary.BigEndian.PutUint32(data[16:20], 12000)
	binary.BigEndian.PutUint32(data[20:24], 12000)
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != 12000 || config.Height != 12000 {
		t.Fatal("test image needs a valid large canvas declaration")
	}
	file := transcriptOf(t, runtime.TranscriptFormatCodex,
		strings.Replace(fixture, url, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(data), 1))
	page, err := Latest(file)
	if err != nil || len(page.Entries) != 3 || page.Entries[2].Photos != 2 {
		t.Fatalf("a refused raster should preserve the other attachment (error: %v)", err)
	}
	if _, _, err := ReadPhoto(file, page.Conversation, page.Entries[2].ID, 0); !errors.Is(err, ErrNoEntry) {
		t.Fatalf("the oversized raster should be refused: %v", err)
	}
}

func TestCodexAgentPhotoRasterFormats(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var jpg, animation bytes.Buffer
	if err := jpeg.Encode(&jpg, source, nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&animation, source, nil); err != nil {
		t.Fatal(err)
	}
	if photo := codexToolPhoto("data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg.Bytes())); photo.mediaType != "image/jpeg" {
		t.Error("expected JPEG to be accepted")
	}
	// A GIF's logical screen header cannot establish the bounds of every frame.
	if photo := codexToolPhoto("data:image/gif;base64," + base64.StdEncoding.EncodeToString(animation.Bytes())); photo.mediaType != "" {
		t.Error("expected GIF to be unavailable as an agent attachment")
	}
}

func TestCodexAgentPhotoLookupLoadsOnlyItsSlot(t *testing.T) {
	fixture := strings.TrimSpace(codexAgentPhotoFixture(t))
	start := strings.LastIndexByte(fixture, '\n') + 1
	record := []byte(fixture[start:])
	if slots := codexToolPhotos(record, nil); len(slots) != 2 || slots[0] != (photo{}) || slots[1] != (photo{}) {
		t.Fatal("pagination should count images without loading their bytes")
	}
	index := 1
	slots := codexToolPhotos(record, &index)
	if len(slots) != 2 || slots[0] != (photo{}) || slots[1].mediaType != "image/png" {
		t.Fatal("lookup should load only the selected photo")
	}
}

func TestCodexAgentPhotoRecordAtPageReadLimit(t *testing.T) {
	fixture := codexAgentPhotoFixture(t)
	start := strings.LastIndexByte(strings.TrimSuffix(fixture, "\n"), '\n') + 1
	file := transcriptOf(t, runtime.TranscriptFormatCodex, fixture[:start])
	before, err := Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	record := fixture[start:]
	add(t, file, record)
	// The record fills the whole page budget. Its preceding newline takes one
	// extra byte to recognise when reading from the end.
	lim := chatPageLimits(file)
	lim.read = int64(len(record))
	live, err := read(file, lim, func(r *reading) (Page, error) { return r.after(before.Newer) })
	if err != nil || len(live.Entries) != 1 || live.Entries[0].Photos != 2 {
		t.Fatalf("both photos should appear live at the exact record limit (error: %v)", err)
	}
	reloaded, err := read(file, lim, (*reading).latest)
	if err != nil || len(reloaded.Entries) != 1 || reloaded.Entries[0].ID != live.Entries[0].ID ||
		reloaded.Entries[0].Photos != 2 {
		t.Fatalf("both photos should persist at the exact record limit (error: %v)", err)
	}
}

func TestOversizedCodexAgentPhotoRecordHasItsOwnNoticeID(t *testing.T) {
	fixture := strings.TrimSpace(codexAgentPhotoFixture(t))
	start := strings.LastIndexByte(fixture, '\n') + 1
	record := fixture[start:] + "\n"
	following := `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","content":[{"type":"Text","text":"Next message"}]}}}` + "\n"
	file := transcriptOf(t, runtime.TranscriptFormatCodex, record+following)
	lim := chatPageLimits(file)
	lim.read = int64(len(record) - 1)
	latest, err := read(file, lim, (*reading).latest)
	if err != nil || len(latest.Entries) != 1 || latest.Entries[0].Text != "Next message" {
		t.Fatalf("the newer page should show the message (error: %v)", err)
	}
	older, err := read(file, lim, func(r *reading) (Page, error) { return r.before(latest.Older) })
	if err != nil || len(older.Entries) != 1 || older.Entries[0].Kind != KindSkipped {
		t.Fatalf("the older page should show a skipped-record notice (error: %v)", err)
	}
	if older.Entries[0].ID == latest.Entries[0].ID {
		t.Fatal("the skipped record and the following message need distinct row IDs")
	}
	notice := older.Entries[0]
	if _, err := Before(file, notice.Older); err != nil {
		t.Fatalf("paging before the notice should work: %v", err)
	}
	newer, err := read(file, lim, func(r *reading) (Page, error) { return r.after(notice.Newer) })
	if err != nil || len(newer.Entries) != 1 || newer.Entries[0].ID != latest.Entries[0].ID {
		t.Fatalf("following the notice cursor should load the next message (error: %v)", err)
	}
}
