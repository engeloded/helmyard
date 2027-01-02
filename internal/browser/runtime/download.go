package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

const maxDownload = 250_000_000

func prepareRelease(ctx context.Context, r release, stage, destination string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	client := &http.Client{CheckRedirect: checkRedirect, Timeout: 3 * time.Minute}
	archive := filepath.Join(stage, "chromium.archive")
	file, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	result := download(ctx, client, r, file)
	if err := errors.Join(result, file.Close()); err != nil {
		return err
	}
	if r.archivePrefix != "" {
		return installLinux(ctx, r, archive, destination)
	}
	return installMac(ctx, r, archive, destination, runMacCommand)
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 4 || !publisherURL(req.URL) {
		return errors.New("Chromium download redirected outside the approved HTTPS publisher")
	}
	return nil
}

func publisherURL(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil {
		return false
	}
	switch u.Host {
	case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	return false
}

func download(ctx context.Context, client *http.Client, r release, output io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.url, nil)
	if err != nil || !publisherURL(req.URL) {
		return errors.New("Chromium download URL is outside the approved HTTPS publisher")
	}
	resp, err := client.Do(req)
	if err != nil {
		// Release redirects can contain signed URLs. Avoid exposing them.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var httpErr *url.Error
		if errors.As(err, &httpErr) {
			err = httpErr.Err
		}
		return fmt.Errorf("download Chromium: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Chromium download returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxDownload {
		return errors.New("Chromium download exceeds the size limit")
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(output, sum), io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return fmt.Errorf("read Chromium download: %w", err)
	}
	if n > maxDownload {
		return errors.New("Chromium download exceeds the size limit")
	}
	if hex.EncodeToString(sum.Sum(nil)) != r.digest {
		return errors.New("Chromium archive SHA-256 does not match the pinned release")
	}
	return nil
}
