package chat

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"  // register raster headers for image.DecodeConfig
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
func codexToolPhotos(raw []byte) []photo {
	var result struct {
		Payload struct {
			Output codexToolImages `json:"output"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return nil
	}
	return result.Payload.Output
}

type codexToolImages []photo

// UnmarshalJSON keeps a bounded set of image slots even if the output holds many small parts.
func (photos *codexToolImages) UnmarshalJSON(raw []byte) error {
	*photos = nil
	if len(raw) == 0 || raw[0] != '[' {
		return nil // ordinary tool outputs can be strings
	}
	parts := json.NewDecoder(bytes.NewReader(raw))
	if _, err := parts.Token(); err != nil {
		return err
	}
	var part struct {
		Type     string `json:"type"`
		ImageURL string `json:"image_url"`
	}
	for len(*photos) < maxCodexToolPhotos && parts.More() {
		part.Type, part.ImageURL = "", ""
		var mismatch *json.UnmarshalTypeError
		if err := parts.Decode(&part); err != nil && !errors.As(err, &mismatch) {
			return err
		}
		if part.Type == "input_image" {
			*photos = append(*photos, codexToolPhoto(part.ImageURL))
		}
	}
	return nil
}

func codexToolPhoto(url string) photo {
	p := decodePhotoURL(url, maxCodexToolPhotoBytes)
	if p.mediaType == "" {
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
