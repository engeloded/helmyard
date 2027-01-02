package api

import (
	"io"
	"net/http"
)

// pageStyle is the look of the pages that the daemon writes itself: the colours of Bay (web/src/index.css),
// by day or by night as the browser asks.
const pageStyle = `<style>
:root { color-scheme: light dark; --back: hsl(210 44% 91%); --ink: hsl(217 52% 14%); --link: hsl(203 78% 24%); }
@media (prefers-color-scheme: dark) { :root { --back: hsl(221 48% 12%); --ink: hsl(212 48% 95%); --link: hsl(163 46% 76%); } }
body { background: var(--back); color: var(--ink); font: 1rem/1.5 system-ui, sans-serif; max-width: 34rem; margin: 15vh auto 0; padding: 0 1.25rem; }
a { color: var(--link); }
h1 { font-size: 1.25rem; }
</style>`

// refusedPage is for a browser at an address where SessionBay answers nobody. It is the same for
// everybody and tells nothing of this SessionBay: whoever made a name point here can read it.
const refusedPage = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>SessionBay cannot be used at this address</title>
` + pageStyle + `
</head>
<body>
<h1>SessionBay cannot be used at this address</h1>
<p>On the machine that runs SessionBay, run <code>sessionbay login</code> and open the whole link that it prints.</p>
<p>If you came through an SSH tunnel, check that it leads to that machine. This may be another SessionBay than the one you want.</p>
</body>
</html>
`

// refusePage answers a browser that asks for a page at an address that is not allowed.
func refusePage(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusForbidden)
	_, _ = io.WriteString(w, refusedPage) // the caller has left when it fails
}
