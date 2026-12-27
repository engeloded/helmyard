// Package photos keeps the pictures a user puts into a session, as files its agent can open.
package photos

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// KeepFor is how long a photo stays. An agent reads it when the user sends the message.
const KeepFor = 7 * 24 * time.Hour

// ErrNotPhoto refuses content that is not a picture agents can read.
var ErrNotPhoto = errors.New("photos: not a PNG, JPEG, GIF or WebP picture")

// extensions of the types that agents read, by what the content itself says it is.
var extensions = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// Store is a private directory of photos.
type Store struct{ dir string }

// New returns the store in dir, an absolute path. The directory is made with the first photo.
func New(dir string) *Store { return &Store{dir: dir} }

// Save stores a photo under a name of its own and returns the absolute path. The photo is at
// that path either whole or not at all.
func (s *Store) Save(content io.Reader) (string, error) {
	head := make([]byte, 512) // all that DetectContentType looks at
	n, err := io.ReadFull(content, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("photos: read: %w", err)
	}
	extension, ok := extensions[http.DetectContentType(head[:n])]
	if !ok {
		return "", ErrNotPhoto
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", fmt.Errorf("photos: %w", err)
	}
	temp, err := os.CreateTemp(s.dir, ".upload-*") // mode 0600
	if err != nil {
		return "", fmt.Errorf("photos: %w", err)
	}
	defer os.Remove(temp.Name()) // finds nothing once the photo has its name
	_, err = io.Copy(temp, io.MultiReader(bytes.NewReader(head[:n]), content))
	if err = errors.Join(err, temp.Close()); err != nil {
		return "", fmt.Errorf("photos: write: %w", err)
	}
	path := filepath.Join(s.dir, "photo-"+rand.Text()+extension)
	if err := os.Rename(temp.Name(), path); err != nil {
		return "", fmt.Errorf("photos: %w", err)
	}
	return path, nil
}

// ErrNoPhoto says that no such photo is stored, or no longer.
var ErrNoPhoto = errors.New("photos: no such photo")

// name is what Save calls a photo.
var name = regexp.MustCompile(`^photo-[A-Z2-7]+\.(?:png|jpg|gif|webp)$`)

// Path is the absolute path of a stored photo, by the last part of what Save returned.
func (s *Store) Path(photo string) (string, error) {
	if !name.MatchString(photo) {
		return "", ErrNoPhoto
	}
	path := filepath.Join(s.dir, photo)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return "", ErrNoPhoto
	}
	if err != nil {
		return "", fmt.Errorf("photos: %w", err)
	}
	return path, nil
}

// Prune deletes the files last written before the given time, unfinished uploads included,
// and returns how many. Anything but a plain file, such as a link, is left alone.
func (s *Store) Prune(before time.Time) (int, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("photos: %w", err)
	}
	removed := 0
	var failed error
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err == nil && info.ModTime().Before(before) {
			if err = os.Remove(filepath.Join(s.dir, entry.Name())); err == nil {
				removed++
			}
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	return removed, failed
}
