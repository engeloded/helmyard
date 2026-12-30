package runtime

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestDownloadChecksDigestAndRedirects(t *testing.T) {
	const body = "a small archive fixture"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	cases := []struct {
		name, digest, redirect, wantErr string
		size                            int64
		status                          int
	}{
		{name: "verified", digest: sum, redirect: "https://release-assets.githubusercontent.com/package"},
		{name: "mismatch", digest: strings.Repeat("0", 64), wantErr: "SHA-256"},
		{name: "unavailable", digest: sum, status: http.StatusServiceUnavailable, wantErr: "HTTP 503"},
		{name: "oversize", digest: sum, size: maxDownload + 1, wantErr: "size limit"},
		{name: "downgrade", digest: sum, redirect: "http://github.com/package", wantErr: "approved HTTPS"},
		{name: "different host", digest: sum, redirect: "https://example.invalid/package", wantErr: "approved HTTPS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{
				CheckRedirect: checkRedirect,
				Transport: testTransport(func(req *http.Request) (*http.Response, error) {
					if tc.redirect != "" && req.URL.Path == "/release" {
						return &http.Response{
							StatusCode: http.StatusFound,
							Header:     http.Header{"Location": {tc.redirect}},
							Body:       http.NoBody,
						}, nil
					}
					status := tc.status
					if status == 0 {
						status = http.StatusOK
					}
					return &http.Response{
						StatusCode:    status,
						ContentLength: tc.size,
						Body:          io.NopCloser(strings.NewReader(body)),
					}, nil
				}),
			}
			var buffer bytes.Buffer
			err := download(t.Context(), client, release{url: "https://github.com/release", digest: tc.digest}, &buffer)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("download = %v, want %q", err, tc.wantErr)
				}
			} else if err != nil || buffer.String() != body {
				t.Fatalf("verified download = %q, %v", buffer.String(), err)
			}
		})
	}
}

func TestReleaseSelection(t *testing.T) {
	cases := []struct {
		os, arch, asset, executable string
	}{
		{"linux", "amd64", "-x86_64_linux.tar.xz", "chrome"},
		{"linux", "arm64", "-arm64_linux.tar.xz", "chrome"},
		{"darwin", "amd64", "_x86_64-macos.dmg", "Chromium.app/Contents/MacOS/Chromium"},
		{"darwin", "arm64", "_arm64-macos.dmg", "Chromium.app/Contents/MacOS/Chromium"},
	}
	for _, tc := range cases {
		r, ok := offeredRelease(tc.os, tc.arch)
		if !ok || !strings.Contains(r.url, chromiumVersion) || !strings.HasSuffix(r.url, tc.asset) ||
			r.executable != tc.executable || len(r.digest) != 64 || r.revision != "@320e043c27115e490236803d38a3bac84239eff5" {
			t.Fatalf("%s/%s release: %+v, %v", tc.os, tc.arch, r, ok)
		}
	}
	if _, ok := offeredRelease("linux", "386"); ok {
		t.Fatal("offered a release to an unsupported architecture")
	}
}

func TestDownloadRejectsUnapprovedInitialURL(t *testing.T) {
	client := &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("network request to an unapproved host")
		return nil, nil
	})}
	if err := download(t.Context(), client, release{url: "https://github.com@outside.invalid/archive"}, io.Discard); err == nil {
		t.Fatal("accepted an unapproved initial URL")
	}
}

func TestDownloadErrorOmitsSignedURL(t *testing.T) {
	offline := errors.New("fixture transport offline")
	client := &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) {
		return nil, offline
	})}
	r := release{url: "https://github.com/release?signature=fixture"}
	err := download(t.Context(), client, r, io.Discard)
	if !errors.Is(err, offline) || strings.Contains(err.Error(), "signature=") {
		t.Fatalf("download transport error = %v", err)
	}
}

func TestCatalogKeepsEarlierRuntimePairsWhenOfferedVersionChanges(t *testing.T) {
	old := chromiumCatalog[0]
	next := upstreamRelease{
		version: "160.0.0.1", revision: "next-engine", frontendDigest: "next-frontend",
		digests: map[string]string{"linux/amd64": "next-runtime"},
	}
	known := releasesFor([]upstreamRelease{old, next}, "linux", "amd64")
	active := known[old.version].pair("previous", old.version)
	if active.Revision != old.revision || active.FrontendDigest != old.frontendDigest {
		t.Fatalf("the previous active runtime lost its pairing: %+v", active)
	}
	if got := known[next.version]; got.revision != next.revision || got.frontendDigest != next.frontendDigest {
		t.Fatalf("the new runtime lost its pairing: %+v", got)
	}
}
