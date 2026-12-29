package chat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg" // register raster headers for image.DecodeConfig
	_ "image/png"  // register raster headers for image.DecodeConfig
	"strings"
)

const (
	maxCodexToolPhotos         = 4
	maxCodexToolPhotoBytes     = 5 << 20
	maxCodexToolPhotoPixels    = 16 << 20
	maxCodexToolPhotoDimension = 16 << 10
)

// Codex records forwarded tool images in the response item's output array. The bytes of that
// record in the selected conversation are the attachment. An ImageView path is only a label.
func codexToolPhotos(raw []byte, photoIndex *int) []photo {
	var result struct {
		Payload struct {
			Output codexToolImages `json:"output"`
		} `json:"payload"`
	}
	result.Payload.Output.index = photoIndex
	if json.Unmarshal(raw, &result) != nil {
		return nil
	}
	return result.Payload.Output.slots
}

type codexToolImages struct {
	index *int // nil when the page needs only the number of slots
	slots []photo
}

// UnmarshalJSON keeps a bounded set of image slots even if the output holds many small parts.
func (photos *codexToolImages) UnmarshalJSON(raw []byte) error {
	photos.slots = nil
	if len(raw) == 0 || raw[0] != '[' {
		return nil // ordinary tool outputs can be strings
	}
	parts := json.NewDecoder(bytes.NewReader(raw))
	if _, err := parts.Token(); err != nil {
		return err
	}
	var part struct {
		Type     string          `json:"type"`
		ImageURL json.RawMessage `json:"image_url"`
	}
	for len(photos.slots) < maxCodexToolPhotos && parts.More() {
		part.Type, part.ImageURL = "", part.ImageURL[:0]
		var mismatch *json.UnmarshalTypeError
		if err := parts.Decode(&part); err != nil && !errors.As(err, &mismatch) {
			return err
		}
		if part.Type != "input_image" {
			continue
		}
		if photos.index != nil && len(photos.slots) == *photos.index {
			var url string
			_ = json.Unmarshal(part.ImageURL, &url) // a missing or ill-typed URL stays unavailable
			photos.slots = append(photos.slots, codexToolPhoto(url))
			break
		}
		photos.slots = append(photos.slots, photo{})
	}
	return nil
}

func codexToolPhoto(url string) photo {
	p := decodePhotoURL(url, maxCodexToolPhotoBytes)
	if p.mediaType != "image/png" && p.mediaType != "image/jpeg" {
		return photo{}
	}
	reader := base64.NewDecoder(base64.StdEncoding, strings.NewReader(p.base64))
	size, format, err := image.DecodeConfig(reader)
	if err != nil || p.mediaType != "image/"+format {
		return photo{}
	}
	if size.Width <= 0 || size.Height <= 0 || size.Width > maxCodexToolPhotoDimension ||
		size.Height > maxCodexToolPhotoDimension || size.Width > maxCodexToolPhotoPixels/size.Height {
		return photo{}
	}
	return p
}
