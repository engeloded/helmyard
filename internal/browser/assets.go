package browser

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	browserruntime "github.com/engeloded/sessionbay/internal/browser/runtime"
)

//go:embed assets/devtools.tar.gz
var frontendBundle []byte

//go:embed assets/sessionbay-compat.js
var frontendCompat []byte

const (
	frontendArchive  = "devtools.tar.gz"
	frontendDigest   = "578a821855ce7f1d3f6f3bace58d23c36aa1de5d164aaab89f321b5f50ba244f"
	frontendRevision = "40da9a2f224cd64c35cc55d804891e70885339ba"
	maxFrontendBytes = 64 << 20
)

type frontendManifest struct {
	Engine   string            `json:"chromium_revision"`
	Product  string            `json:"chromium_version"`
	Frontend string            `json:"devtools_revision"`
	Files    map[string]string `json:"files"`
}

func digest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func stageFrontend(pair browserruntime.Pair) error {
	if digest(frontendBundle) != frontendDigest || pair.FrontendDigest != "" && pair.FrontendDigest != frontendDigest {
		return errors.New("The embedded DevTools bundle did not match its expected checksum")
	}
	files, manifest, err := unpackFrontend(frontendBundle)
	if err != nil || len(files["front_end/devtools_app.html"]) == 0 ||
		manifest.Frontend != frontendRevision || !matchFrontend(manifest, pair) {
		return errors.New("The embedded DevTools bundle does not match this Chromium")
	}
	return os.WriteFile(filepath.Join(pair.Dir, frontendArchive), frontendBundle, 0600)
}

func matchFrontend(manifest frontendManifest, pair browserruntime.Pair) bool {
	return manifest.Product == pair.Version && manifest.Engine == strings.TrimPrefix(pair.Revision, "@")
}

func unpackFrontend(compressed []byte) (map[string][]byte, frontendManifest, error) {
	var manifest frontendManifest
	files, err := frontendFiles(compressed)
	if err != nil {
		return nil, manifest, err
	}
	if json.Unmarshal(files["manifest.json"], &manifest) != nil || len(files) != len(manifest.Files)+1 {
		return nil, manifest, errors.New("The DevTools resource inventory is invalid")
	}
	for name, hash := range manifest.Files {
		data, ok := files[name]
		if !ok || digest(data) != hash {
			return nil, manifest, errors.New("The DevTools resources did not match their inventory")
		}
	}
	return files, manifest, nil
}

func frontendFiles(compressed []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	archive := tar.NewReader(gz)
	size := int64(0)
	files := make(map[string][]byte)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		_, duplicate := files[header.Name]
		size += header.Size
		if size > maxFrontendBytes || len(files) > 2048 || header.Typeflag != tar.TypeReg ||
			!fs.ValidPath(header.Name) || duplicate {
			return nil, errors.New("The DevTools bundle contains an unexpected resource")
		}
		files[header.Name], err = io.ReadAll(archive)
		if err != nil {
			return nil, err
		}
	}
}

// Frontend serves files of the installed runtime, including after an app upgrade.
func (m *Manager) Frontend(name string) ([]byte, bool) {
	if !fs.ValidPath(name) || !strings.HasPrefix(name, "front_end/") {
		return nil, false
	}
	pair, err := m.store.Active()
	if err != nil {
		return nil, false
	}
	m.assetsMu.Lock()
	defer m.assetsMu.Unlock()
	if m.assetsDir != pair.Dir {
		path := filepath.Join(pair.Dir, frontendArchive)
		stat, err := os.Stat(path)
		if err != nil || stat.Size() > maxFrontendBytes {
			return nil, false
		}
		compressed, err := os.ReadFile(path)
		if err != nil || pair.FrontendDigest == "" || digest(compressed) != pair.FrontendDigest {
			return nil, false
		}
		files, manifest, err := unpackFrontend(compressed)
		if err != nil || !matchFrontend(manifest, pair) {
			return nil, false
		}
		m.assetsDir, m.assets = pair.Dir, files
	}
	const compatName = "front_end/sessionbay-compat.js"
	if name == compatName {
		return frontendCompat, true
	}
	data, ok := m.assets[name]
	if !ok {
		return nil, false
	}
	switch name {
	case "front_end/devtools_app.html":
		data = bytes.Replace(data, []byte(`<script type="module"`),
			[]byte(`<script src="./sessionbay-compat.js"></script>
<script type="module"`), 1)
	case "front_end/ui/legacy/components/data_grid/data_grid.js":
		// Firefox lays out the pinned Cookies rows at the same offset as the
		// 21px header, which covers the first row. Scope the offset to this grid.
		const selector = ".data-grid .aria-live-label"
		const spacing = "@supports(-moz-appearance:none){.data-grid table.data:has(.http-only-column) tbody{transform:translateY(21px)}}"
		data = bytes.Replace(data, []byte(selector), []byte(spacing+selector), 1)
	}
	return data, true
}
