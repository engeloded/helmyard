// Package webui serves the pages of the app, which are built from web/ into dist and become
// part of the program. They are the same for everybody and hold no secret.
package webui

import (
	"bytes"
	"embed"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// The folder is in the repository with a hidden file only, which "all:" takes in. So the
// program builds without Node.
//
//go:embed all:dist
var embedded embed.FS

const (
	index = "index.html"
	// csp allows styles in the page, since the terminal adds style elements. The pages may be in frames of
	// this app only, for its split panes: another site cannot have the user click in them unseen.
	// Browser can navigate within the SPA, so its HTTP(S) frame sources belong on the shared document.
	csp = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; object-src 'none'; base-uri 'none'; frame-src 'self' http: https:; frame-ancestors 'self'"

	missing = `<!DOCTYPE html>
<html lang="en"><meta charset="utf-8"><title>Helmyard</title>
<p>This program was built without its web pages. Run <code>make build</code> in the source folder and start it again.</p>
</html>
`
)

// kinds are the types that Go does not know by itself. The browser is told not to guess.
var kinds = map[string]string{
	".webmanifest": "application/manifest+json",
	".woff2":       "font/woff2",
	".ico":         "image/x-icon",
	".js":          "text/javascript; charset=utf-8", // a host's own table can say otherwise
}

// Handler serves the pages that are part of the program.
func Handler() http.Handler {
	files, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // only for a name that is no path
	}
	return handler(files)
}

func handler(files fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", csp)
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("X-Content-Type-Options", "nosniff")
		// A new version of the app must show at the next visit.
		header.Set("Cache-Control", "no-cache")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			header.Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		top, _, _ := strings.Cut(name, "/")
		if top == "vscode" { // kept for the editor
			w.WriteHeader(http.StatusNotFound)
			return
		}
		content, err := fs.ReadFile(files, name)
		if top == "assets" {
			if err != nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			// Their names change with their content.
			header.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if err != nil {
			// The page itself knows its paths.
			name = index
			if content, err = fs.ReadFile(files, name); err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					log.Printf("webui: %v", err)
				}
				header.Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(missing)) // the caller has left when it fails
				return
			}
		}
		kind := kinds[path.Ext(name)]
		if kind == "" {
			kind = mime.TypeByExtension(path.Ext(name))
		}
		if kind != "" {
			header.Set("Content-Type", kind)
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(content))
	})
}
