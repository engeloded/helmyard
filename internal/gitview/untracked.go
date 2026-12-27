package gitview

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// newFile is a file that git does not know: its text, or why that is not shown.
type newFile struct {
	text   []byte
	secret bool
	why    Why
	gone   bool
}

// readNew reads all of a file, so that a key anywhere in it is found.
func readNew(root, path string) newFile {
	text, err := readFile(root, path, maxSearched+1)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return newFile{gone: true, why: WhyOther}
	case err != nil:
		return newFile{why: WhyOther}
	case hasPrivateKey(text):
		return newFile{secret: true}
	case len(text) > maxSearched:
		return newFile{why: WhyLarge}
	case len(text) == 0:
		return newFile{why: WhyEmpty}
	case bytes.IndexByte(text[:min(len(text), 8<<10)], 0) >= 0:
		return newFile{why: WhyBinary}
	}
	return newFile{text: text}
}

func countLines(text []byte) int {
	return bytes.Count(bytes.TrimSuffix(text, []byte("\n")), []byte("\n")) + 1
}

// whole shows a file that git does not know as one that is all new.
func whole(root, path string) (Diff, error) {
	read := readNew(root, path)
	if read.gone {
		return Diff{}, ErrNotChanged
	}
	out := Diff{Path: path, Secret: read.secret, Why: read.why}
	if out.Secret || out.Why != "" {
		return out, nil
	}
	raw := read.text
	if out.Cut = len(raw) > maxDiff; out.Cut {
		raw = raw[:maxDiff]
	}
	body := text(raw, out.Cut)
	lines := strings.Count(body, "\n") + 1
	out.Text = "@@ -0,0 +1," + strconv.Itoa(lines) + " @@\n+" + strings.ReplaceAll(body, "\n", "\n+")
	return out, nil
}

// errNoText means a folder or a device.
var errNoText = errors.New("gitview: this is not a file")

// sizeOf is how long a file or a link is.
func sizeOf(root, path string) (int64, error) {
	top, err := os.OpenRoot(root)
	if err != nil {
		return 0, err
	}
	defer top.Close()
	info, err := top.Lstat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// readFile is the start of a file, or where a link leads. It is read within the root, and no link is
// followed.
func readFile(root, path string, limit int64) ([]byte, error) {
	top, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer top.Close()
	info, err := top.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := top.Readlink(path)
		return []byte(target), err
	}
	if !info.Mode().IsRegular() {
		return nil, errNoText
	}
	f, err := top.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}
