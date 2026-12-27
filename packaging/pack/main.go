// Command pack writes the archive of a release for release.sh. The tar and gzip of each system write
// other bytes for the same files, and a release has to be the same wherever it is built.
//
//	pack OUT.tar.gz SECONDS FOLDER NAME...
//
// It takes the names in FOLDER as they are given, a folder without what is in it, all dated SECONDS.
package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	if len(os.Args) < 5 {
		fmt.Fprintln(os.Stderr, "pack: give OUT.tar.gz SECONDS FOLDER NAME...")
		os.Exit(2)
	}
	if err := pack(os.Args[1], os.Args[2], os.Args[3], os.Args[4:]); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
}

func pack(to, seconds, folder string, names []string) (err error) {
	unix, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return err
	}
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	zipped, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		return err
	}
	files := tar.NewWriter(zipped)
	for _, name := range names {
		if err := add(files, folder, name, time.Unix(unix, 0)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return errors.Join(files.Close(), zipped.Close())
}

func add(files *tar.Writer, folder, name string, at time.Time) error {
	f, err := os.Open(filepath.Join(folder, name))
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	head := &tar.Header{Name: name, Mode: 0o644, ModTime: at, Format: tar.FormatUSTAR, Typeflag: tar.TypeReg, Size: info.Size()}
	if info.Mode()&0o100 != 0 {
		head.Mode = 0o755
	}
	if info.IsDir() {
		head.Name, head.Typeflag, head.Size = name+"/", tar.TypeDir, 0
		return files.WriteHeader(head)
	}
	if err := files.WriteHeader(head); err != nil {
		return err
	}
	_, err = io.Copy(files, f)
	return err
}
