package chat

import (
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"strconv"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// joined reads the parts of files that a conversation is made of as one. What the user took back
// by going to an earlier message is not among them. Codex goes on in another file then, and of the
// one before only the start still counts. Claude goes on in the same file.
type joined struct {
	files []*os.File
	parts []part
	size  int64
}

type part struct {
	f     *os.File
	inode uint64
	span
}

// maxParts bounds how often a conversation can have been gone back in.
const maxParts = 200

func openJoined(file File) (_ *joined, err error) {
	j := &joined{}
	defer func() {
		if err != nil {
			err = errors.Join(err, j.Close())
		}
	}()
	for path, end := file.Path, int64(-1); path != ""; {
		if len(j.files) == maxParts {
			return nil, fmt.Errorf("chat: %s goes on with too many files", file.Path)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		j.files = append(j.files, f)
		info, err := f.Stat()
		if err != nil {
			return nil, err
		}
		inode := inodeOf(info)
		if file.written {
			j.parts = []part{{f, inode, span{0, info.Size()}}}
			break
		}
		if file.Format != runtime.TranscriptFormatCodex {
			taken, end, err := takenBack(f)
			if err != nil {
				return nil, err
			}
			start := int64(0)
			for _, s := range taken {
				j.parts = append(j.parts, part{f, inode, span{start, s.start}})
				start = s.end
			}
			j.parts = append(j.parts, part{f, inode, span{start, end}})
			break
		}
		if end < 0 {
			end = info.Size()
		}
		j.parts = append([]part{{f, inode, span{0, end}}}, j.parts...)
		base, _, err := runtime.CodexBaseOf(path)
		if err != nil {
			return nil, err
		}
		path, end = base.Path, base.End
	}
	for _, p := range j.parts {
		j.size += p.end - p.start
	}
	return j, nil
}

// name tells it from any other, also from itself before the user went back. It stays the same
// while the last part grows.
func (j *joined) name() string {
	h := fnv.New64a()
	for i, p := range j.parts {
		end := p.end
		if i == len(j.parts)-1 {
			end = 0
		}
		fmt.Fprintln(h, p.inode, p.start, end)
	}
	return strconv.FormatUint(h.Sum64(), 16)
}

func (j *joined) ReadAt(p []byte, offset int64) (n int, err error) {
	for _, part := range j.parts {
		size := part.end - part.start
		if offset >= size {
			offset -= size
			continue
		}
		want := min(int64(len(p)-n), size-offset)
		got, err := part.f.ReadAt(p[n:n+int(want)], part.start+offset)
		if n += got; n == len(p) || int64(got) < want {
			return n, err
		}
		offset = 0
	}
	return n, io.EOF
}

// partStart is the first logical byte of the same transcript part as offset.
func (j *joined) partStart(offset int64) int64 {
	var start int64
	for _, part := range j.parts {
		end := start + part.end - part.start
		if offset < end {
			return start
		}
		start = end
	}
	return start
}

func (j *joined) Close() error {
	var errs []error
	for _, f := range j.files {
		errs = append(errs, f.Close())
	}
	return errors.Join(errs...)
}
