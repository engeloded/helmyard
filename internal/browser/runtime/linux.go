package runtime

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	maxExpanded = 1 << 30
	maxEntries  = 10_000
)

func installLinux(ctx context.Context, r release, archive, destination string) error {
	cmd := exec.CommandContext(ctx, "xz", "--decompress", "--stdout", "--memlimit-decompress=128MiB", "--", archive)
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start xz to unpack Chromium: %w", err)
	}
	limited := &io.LimitedReader{R: stream, N: maxExpanded + 1}
	err = unpackLinux(limited, r.archivePrefix, destination)
	if err == nil {
		// Drain the stream so xz verifies the complete archive and can exit.
		_, err = io.Copy(io.Discard, limited)
	}
	if err != nil || limited.N == 0 {
		// Unblock xz if extraction stopped before the end of its output.
		_ = stream.Close()
	}
	waitErr := cmd.Wait()
	if err != nil {
		return fmt.Errorf("unpack Chromium: %w", err)
	}
	if limited.N == 0 {
		return errors.New("expanded Chromium archive exceeds the size limit")
	}
	if waitErr != nil {
		return fmt.Errorf("decompress Chromium: %w", waitErr)
	}
	return linuxDependencies(ctx, filepath.Join(destination, r.executable))
}

func unpackLinux(stream io.Reader, prefix, destination string) error {
	// Confine writes even if an existing directory entry is a symlink.
	root, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer root.Close()

	reader := tar.NewReader(stream)
	for count := 0; count < maxEntries; count++ {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(strings.TrimPrefix(header.Name, "./"), "/")
		if name == prefix && header.Typeflag == tar.TypeDir {
			continue
		}
		rel, found := strings.CutPrefix(name, prefix+"/")
		path, err := filepath.Localize(rel)
		if !found || err != nil || path == "." {
			return errors.New("Chromium archive has a path outside its distribution directory")
		}
		if err := unpackEntry(root, reader, header, path); err != nil {
			return err
		}
	}
	return errors.New("Chromium archive has too many entries")
}

func unpackEntry(root *os.Root, reader io.Reader, header *tar.Header, path string) error {
	switch header.Typeflag {
	case tar.TypeDir:
		return root.MkdirAll(path, 0700)
	case tar.TypeReg:
		if err := root.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		mode := os.FileMode(0600 | header.Mode&0100)
		file, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(file, reader)
		return errors.Join(err, file.Close())
	default:
		return errors.New("Chromium archive has an unsupported entry type")
	}
}

func linuxDependencies(ctx context.Context, executable string) error {
	if err := checkExecutable(executable); err != nil {
		return err
	}
	output, err := exec.CommandContext(ctx, "ldd", executable).CombinedOutput()
	if err != nil {
		return fmt.Errorf("check Chromium shared libraries with ldd: %w", err)
	}
	var missing []string
	for line := range strings.Lines(string(output)) {
		if library, _, found := strings.Cut(line, " => not found"); found {
			missing = append(missing, strings.TrimSpace(library))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing Chromium system libraries: %s", strings.Join(missing, ", "))
	}
	return nil
}
