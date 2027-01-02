// The Editor browser test's publisher. httptest supplies a TLS identity used only by this fixture.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	dir, version, platform := os.Args[1], os.Args[2], os.Args[3]
	commit := strings.Repeat("a", 40)
	artifact := archive()
	sum := sha256.Sum256(artifact)
	stable := "/" + platform + "/stable"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/latest" + stable, "/api/versions/" + version + stable:
			if err := os.WriteFile(filepath.Join(dir, "checked"), nil, 0o600); err != nil {
				panic(err)
			}
			meta := map[string]string{"productVersion": version, "version": commit}
			if strings.HasPrefix(r.URL.Path, "/api/versions/") {
				meta["sha256hash"] = fmt.Sprintf("%x", sum)
			}
			_ = json.NewEncoder(w).Encode(meta)
		case "/commit:" + commit + stable:
			if err := os.WriteFile(filepath.Join(dir, "requested"), nil, 0o600); err != nil {
				panic(err)
			}
			for {
				if _, err := os.Stat(filepath.Join(dir, "hold")); os.IsNotExist(err) {
					break
				}
				select {
				case <-r.Context().Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
			_, _ = w.Write(artifact)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(dir, "ca.pem"), cert, 0o600); err != nil {
		panic(err)
	}
	fmt.Println(server.URL)
	<-make(chan struct{})
}

func archive() []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tarball := tar.NewWriter(gz)
	program := []byte("#!/bin/sh\n# Fake editor launcher for the browser test.\n")
	if err := tarball.WriteHeader(&tar.Header{Name: "code", Mode: 0o700, Size: int64(len(program))}); err != nil {
		panic(err)
	}
	if _, err := tarball.Write(program); err != nil {
		panic(err)
	}
	if err := tarball.Close(); err != nil {
		panic(err)
	}
	if err := gz.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
