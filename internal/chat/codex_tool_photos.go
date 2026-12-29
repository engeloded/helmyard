package chat

import (
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"  // register raster headers for image.DecodeConfig
	_ "image/jpeg" // register raster headers for image.DecodeConfig
	_ "image/png"  // register raster headers for image.DecodeConfig
	"strings"
)

const (
	maxCodexToolPhotos         = 8
	maxCodexToolPhotoBytes     = 5 << 20
	maxCodexToolPhotoPixels    = 16 << 20
	maxCodexToolPhotoDimension = 16 << 10
)

// Codex records forwarded tool images in the response item's output array. The bytes of that
// record in the selected conversation are the attachment. An ImageView path is only a label.
func codexToolPhotos(raw []byte) []photo {
	var result struct {
		Payload struct {
			Output []struct {
				Type     string `json:"type"`
				ImageURL string `json:"image_url"`
			} `json:"output"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return nil
	}
	var photos []photo
	for _, part := range result.Payload.Output {
		if part.Type == "input_image" {
			photos = append(photos, codexToolPhoto(part.ImageURL))
			if len(photos) == maxCodexToolPhotos {
				break
			}
		}
	}
	return photos
}

func codexToolPhoto(url string) photo {
	if len(url) > len("data:image/jpeg;base64,")+base64.StdEncoding.EncodedLen(maxCodexToolPhotoBytes) {
		return photo{}
	}
	p := decodePhotoURL(url)
	if p.mediaType == "" || base64.StdEncoding.DecodedLen(len(p.base64)) > maxCodexToolPhotoBytes {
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
