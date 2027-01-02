package chat

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"sync"
	"syscall"

	"github.com/engeloded/sessionbay/internal/guard"
)

// When the user goes back to an earlier message, Claude goes on in the same file. The next message
// then has the same parent as the one it takes the place of, and all from there on was taken back.
// Two that resumed one conversation leave the same, until the first goes on from its own message:
// then nothing was taken back.

// span is a part of a file, up to but without end.
type span struct{ start, end int64 }

// goneBack is what a file says about that, as far as it was read.
type goneBack struct {
	sync.Mutex
	goneBackState
}

type goneBackState struct {
	inode uint64
	read  int64
	// messages are the starts of the user's messages that still count, by their parent.
	messages map[string]int64
	taken    []span // in order, and none within another
	// within are the lines that were taken back, each with the start of its span.
	within map[string]int64
	// shared says that two write into the file, so what stands after a message can be of either.
	shared bool
}

// maxGoneBack bounds the files it is remembered of. To read a long one takes a moment.
const maxGoneBack = 32

var gone = struct {
	sync.Mutex
	files map[string]*goneBack
	order []string // the latest last
}{files: map[string]*goneBack{}}

func goneBackOf(path string) *goneBack {
	gone.Lock()
	defer gone.Unlock()
	known := gone.files[path]
	if known == nil {
		known = &goneBack{}
		gone.files[path] = known
	}
	gone.order = append(slices.DeleteFunc(gone.order, func(p string) bool { return p == path }), path)
	if len(gone.order) > maxGoneBack {
		delete(gone.files, gone.order[0])
		gone.order = gone.order[1:]
	}
	return known
}

// takenBack are the parts of an open Claude transcript that no longer count, up to its end now.
func takenBack(f *os.File) (taken []span, end int64, err error) {
	known := goneBackOf(f.Name())
	known.Lock()
	defer known.Unlock()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	inode := inodeOf(info)
	if known.inode != inode || known.read > info.Size() {
		known.goneBackState = goneBackState{inode: inode, messages: map[string]int64{}, within: map[string]int64{}}
	}
	if err := known.readOn(f, info.Size()); err != nil {
		return nil, 0, err
	}
	return slices.Clone(known.taken), info.Size(), nil
}

func inodeOf(info os.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Ino
	}
	return 0
}

func (g *goneBackState) readOn(f io.ReaderAt, end int64) error {
	lines := bufio.NewReaderSize(io.NewSectionReader(f, g.read, end-g.read), 256<<10)
	for {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return nil // what is left is still being written
		}
		if err != nil {
			return err
		}
		err = guard.Do("reading a line for what was taken back", func() error { return g.add(line, f) })
		if err != nil && !guard.IsCrash(err) {
			return err
		}
		g.read += int64(len(line))
	}
}

var (
	lineID     = regexp.MustCompile(`"uuid":"([^"]+)"`)
	lineParent = regexp.MustCompile(`"parentUuid":"([^"]+)"`)
)

// add looks at the line that starts where it has read to.
func (g *goneBackState) add(line []byte, f io.ReaderAt) error {
	if len(g.within) > 0 {
		if m := lineParent.FindSubmatch(line); m != nil {
			if start, ok := g.within[string(m[1])]; ok {
				g.shared = true
				g.taken = slices.DeleteFunc(g.taken, func(s span) bool { return s.start == start })
			}
		}
	}
	// Few lines are messages, and to parse all of a long file takes seconds.
	if g.shared || !bytes.Contains(line, []byte(`"type":"user"`)) && !bytes.Contains(line, []byte(`"queued_command"`)) || bytes.Contains(line, []byte(`"type":"tool_result"`)) {
		return nil
	}
	if !slices.ContainsFunc(parseClaude(line).entries, func(e Entry) bool { return e.Kind == KindUser }) {
		return nil
	}
	var l struct {
		Parent json.RawMessage `json:"parentUuid"` // null for the first one
	}
	if json.Unmarshal(line, &l) != nil || l.Parent == nil {
		return nil
	}
	of := string(l.Parent)
	if start, ok := g.messages[of]; ok {
		if err := g.take(span{start, g.read}, f); err != nil {
			return err
		}
	}
	g.messages[of] = g.read
	return nil
}

func (g *goneBackState) take(back span, f io.ReaderAt) error {
	stretch := make([]byte, back.end-back.start)
	if _, err := f.ReadAt(stretch, back.start); err != nil {
		return err
	}
	for _, m := range lineID.FindAllSubmatch(stretch, -1) {
		g.within[string(m[1])] = back.start
	}
	for parent, at := range g.messages {
		if at >= back.start {
			delete(g.messages, parent)
		}
	}
	g.taken = slices.DeleteFunc(g.taken, func(s span) bool { return s.start >= back.start })
	g.taken = append(g.taken, back)
	return nil
}
