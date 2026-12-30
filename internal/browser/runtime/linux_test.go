package runtime

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnpackLinux(t *testing.T) {
	cases := []struct {
		name    string
		header  tar.Header
		wantErr bool
	}{
		{"regular", tar.Header{Name: "./pkg/chrome", Mode: 04755, Typeflag: tar.TypeReg}, false},
		{"absolute", tar.Header{Name: "/pkg/chrome", Mode: 0755, Typeflag: tar.TypeReg}, true},
		{"traversal", tar.Header{Name: "pkg/../chrome", Mode: 0755, Typeflag: tar.TypeReg}, true},
		{"symlink", tar.Header{Name: "pkg/chrome", Linkname: "/outside", Typeflag: tar.TypeSymlink}, true},
		{"hardlink", tar.Header{Name: "pkg/chrome", Linkname: "/outside", Typeflag: tar.TypeLink}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			writer := tar.NewWriter(&buf)
			if err := writer.WriteHeader(&tc.header); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			err := unpackLinux(&buf, "pkg", dest)
			if (err != nil) != tc.wantErr {
				t.Fatalf("unpackLinux = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr {
				info, err := os.Stat(filepath.Join(dest, "chrome"))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode() != 0700 {
					t.Fatalf("mode = %v, want 0700", info.Mode())
				}
			}
		})
	}
}

func TestUnpackLinuxConfinesExistingDirectoryLinks(t *testing.T) {
	destination, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(destination, "linked")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	writer := tar.NewWriter(&buf)
	if err := writer.WriteHeader(&tar.Header{Name: "pkg/linked/chrome", Mode: 0700, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := unpackLinux(&buf, "pkg", destination); err == nil {
		t.Fatal("extraction accepted a directory link outside the runtime root")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("outside directory changed: %v, %v", entries, err)
	}
}

func TestInstallLinuxChecksNativeDependencies(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	writeTool := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Hand installLinux a decompressed tar through a stand-in for xz.
	writeTool("xz", `for arg do :; done; exec /bin/cat "$arg"`)
	archive := filepath.Join(t.TempDir(), "archive.tar")
	var buf bytes.Buffer
	writer := tar.NewWriter(&buf)
	if err := writer.WriteHeader(&tar.Header{Name: "pkg/chrome", Mode: 0755, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	r := release{archivePrefix: "pkg", executable: "chrome"}
	writeTool("ldd", "printf '%s\\n' 'libnss3.so => not found'")
	if err := installLinux(t.Context(), r, archive, t.TempDir()); err == nil || !strings.Contains(err.Error(), "libnss3.so") {
		t.Fatalf("missing dependency check = %v", err)
	}
	writeTool("ldd", "exit 0")
	if err := installLinux(t.Context(), r, archive, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	writeTool("xz", "exit 1")
	if err := installLinux(t.Context(), r, archive, t.TempDir()); err == nil {
		t.Fatal("accepted a broken decompressor")
	}
}
