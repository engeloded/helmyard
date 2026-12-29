package chat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Codex writes the bytes alongside the user input in a provider record, then records the
// visible user message with local paths. Only the second record represents a Chat entry.
type codexPhotoEntry struct {
	turn string
	item codexItem
}

type codexPhotoRecord struct {
	Type    string `json:"type"`
	Payload struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL string `json:"image_url"`
		} `json:"content"`
		Metadata struct {
			Turn  string   `json:"turn_id"`
			Kinds []string `json:"content_item_kinds"`
			Items []struct {
				Provenance struct {
					Type string `json:"type"`
					Hook bool   `json:"hook"`
				} `json:"provenance"`
			} `json:"content_item_metadata"`
		} `json:"internal_chat_message_metadata_passthrough"`
	} `json:"payload"`
}

func (r *reading) parseAt(offset int64, raw []byte, photoIndex *int) parsed {
	out := r.parse(raw)
	if !r.lim.localPhotos {
		return out
	}
	if opt := out.codexPhotos; opt != nil {
		if photos := opt.photos(r.previousPhotoLine(offset)); len(photos) > 0 {
			out.entries = codexMessage(opt.item, photos)
			for i := range out.entries {
				out.entries[i].At = out.at
			}
		}
	}
	if out.codexToolOutput {
		if photos := codexToolPhotos(raw, photoIndex); len(photos) > 0 {
			out.entries = []Entry{{Kind: KindPhotos, At: out.at, photos: photos}}
		}
	}
	return out
}

// previousPhotoLine reads the immediately preceding record in this transcript part. Use a
// fixed per-record limit so that a page and its later photo lookup see the same images. The
// previous records of a page are disjoint and lie inside its read span except at the first line.
func (r *reading) previousPhotoLine(offset int64) []byte {
	partStart := r.f.partStart(offset)
	from := offset - 1 // the newline before this entry
	limit := max(partStart, from-pageLimits.read)
	var line []byte
	for from > limit {
		size := min(max(4<<10, int64(len(line))), from-limit)
		chunk := make([]byte, size)
		if _, err := r.f.ReadAt(chunk, from-size); err != nil {
			return nil
		}
		if at := bytes.LastIndexByte(chunk, '\n'); at >= 0 {
			return append(chunk[at+1:], line...)
		}
		line = append(chunk, line...)
		from -= size
	}
	if from == partStart {
		return line
	}
	return nil
}

// photos binds a provider response to a display event by adjacency, turn and the ordered
// local-image references. Paths are only compared as text and are never opened.
func (e codexPhotoEntry) photos(raw []byte) []photo {
	var record codexPhotoRecord
	if json.Unmarshal(raw, &record) != nil || record.Type != "response_item" {
		return nil
	}
	p := &record.Payload
	m := &p.Metadata
	if p.Type != "message" || p.Role != "user" || m.Turn != e.turn ||
		len(p.Content) != len(m.Kinds) || len(p.Content) != len(m.Items) {
		return nil
	}
	var paths []string
	for _, c := range e.item.Content {
		if c.Type == "local_image" {
			paths = append(paths, c.Path)
		}
	}
	var out []photo
	for i, content := range p.Content {
		if m.Kinds[i] != "user.image" || i == 0 || !strings.Contains(p.Content[i-1].Text, ` path="`) {
			continue // an input image without a local path has no local attachment to match
		}
		if len(out) == len(paths) || !record.wrapsLocalPhoto(i, paths[len(out)]) {
			return nil
		}
		out = append(out, decodePhotoURL(content.ImageURL, pageLimits.read))
	}
	if len(out) != len(paths) {
		return nil
	}
	return out
}

func (r *codexPhotoRecord) wrapsLocalPhoto(i int, path string) bool {
	p := &r.Payload
	m := &p.Metadata
	provenance := m.Items[i].Provenance
	if path == "" || i+1 >= len(p.Content) || p.Content[i].Type != "input_image" ||
		provenance.Type != "user" || provenance.Hook {
		return false
	}
	for _, j := range []int{i - 1, i + 1} {
		provenance := m.Items[j].Provenance
		if p.Content[j].Type != "input_text" || m.Kinds[j] != "images.wrapper" ||
			provenance.Type != "harness" || provenance.Hook {
			return false
		}
	}
	open, ok := strings.CutPrefix(p.Content[i-1].Text, "<image name=[Image #")
	if !ok || p.Content[i+1].Text != "</image>" {
		return false
	}
	number, ok := strings.CutSuffix(open, `] path="`+path+`">`)
	n, err := strconv.Atoi(number)
	return ok && err == nil && n > 0
}

func decodePhotoURL(url string, maxBytes int64) photo {
	dataURL, ok := strings.CutPrefix(url, "data:")
	mediaType, data, separated := strings.Cut(dataURL, ";base64,")
	if !ok || !separated || !slices.Contains(photoTypes, mediaType) || data == "" {
		return photo{}
	}
	reader := base64.NewDecoder(base64.StdEncoding, strings.NewReader(data))
	if n, err := io.Copy(io.Discard, io.LimitReader(reader, maxBytes+1)); err != nil || n == 0 || n > maxBytes {
		return photo{}
	}
	return photo{mediaType, data}
}
