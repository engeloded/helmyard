// Package conversations finds what the agents have talked about on this machine, also in
// conversations that the app never started.
//
// The agents can keep thousands of files. A search reads the start and the end of each, once while
// it does not change, and stops after a moment: the answer then says how many are left, and the
// next search goes on. No error and no log line of this package holds a text of a conversation.
package conversations

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// Conversation is one that an agent can go on with.
type Conversation struct {
	ID string
	chat.Outline
	UpdatedAt time.Time
}

// Found is the answer to a search, the last used first.
type Found struct {
	Items []Conversation
	// More says that others match too.
	More bool
	// Unread is how many files were not looked at yet: the same search again goes on with them.
	Unread int
}

// listFor is how long a listing of the folders stands.
const listFor = time.Second

// Index remembers what it read. It is safe for concurrent use, and reads for one caller at a time.
type Index struct {
	mu     sync.Mutex
	places map[place]*shelf
	// indexes are Codex's lists of names by folder, and asked when the conversations of those
	// got their first message, by file.
	indexes map[string]index
	asked   map[string]time.Time
	// readFor and maxReads bound the reading of one search.
	readFor  time.Duration
	maxReads int
}

type place struct {
	harness store.Harness
	dir     string
}

// index is Codex's list of names as it was read.
type index struct {
	size    int64
	written time.Time
	names   map[string]harness.CodexName
}

// shelf is what is known of one agent's folder.
type shelf struct {
	listed time.Time
	files  []harness.TranscriptFile
	read   map[string]known // by path
	names  map[string]harness.CodexName
}

type known struct {
	size    int64
	written time.Time
	ok      bool
	outline chat.Outline
}

// New returns an empty Index.
func New() *Index {
	return &Index{places: map[place]*shelf{}, indexes: map[string]index{}, asked: map[string]time.Time{},
		readFor: time.Second, maxReads: 1000}
}

// Find returns the conversations that hold each word of the query in their name, folder, branch or
// messages, or whose id begins with it. Without a query it returns the last ones.
func (x *Index) Find(ctx context.Context, h store.Harness, dir, query string, limit int) (Found, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	s, err := x.shelf(place{h, dir}, false)
	if err != nil {
		return Found{}, err
	}
	words := strings.Fields(strings.ToLower(query))
	var out Found
	until, reads := time.Now().Add(x.readFor), 0
	for _, f := range s.files {
		if err := ctx.Err(); err != nil {
			return Found{}, err
		}
		if !s.knows(f) {
			if reads >= x.maxReads || time.Now().After(until) {
				out.Unread++
				continue
			}
			reads++
			s.look(h, f)
		}
		c, ok := s.conversation(f)
		if !ok || !matches(c, words) {
			continue
		}
		if len(out.Items) == limit {
			out.More, out.Unread = true, 0
			break
		}
		out.Items = append(out.Items, c)
	}
	return out, nil
}

// Get returns the conversation of that id as it is now, false when there is none to go on with.
func (x *Index) Get(h store.Harness, dir, id string) (Conversation, bool, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	s, err := x.shelf(place{h, dir}, true)
	if err != nil {
		return Conversation{}, false, err
	}
	for _, f := range s.files {
		if f.ID != id {
			continue
		}
		if !s.knows(f) {
			s.look(h, f)
		}
		c, ok := s.conversation(f)
		return c, ok, nil
	}
	return Conversation{}, false, nil
}

// shelf lists the folder again when the last listing is old, and forgets the files that are gone.
func (x *Index) shelf(at place, anew bool) (*shelf, error) {
	s := x.places[at]
	if s != nil && !anew && time.Since(s.listed) < listFor {
		return s, nil
	}
	files, err := harness.Transcripts(at.harness, at.dir)
	if err != nil {
		return nil, err
	}
	next := &shelf{listed: time.Now(), files: files, read: make(map[string]known, len(files))}
	if s != nil {
		for _, f := range files {
			if k, ok := s.read[f.Path]; ok {
				next.read[f.Path] = k
			}
		}
	}
	if at.harness == store.HarnessCodex {
		if next.names, err = x.codexNames(at.dir); err != nil {
			return nil, err
		}
	}
	x.places[at] = next
	return next, nil
}

func (s *shelf) knows(f harness.TranscriptFile) bool {
	k, ok := s.read[f.Path]
	return ok && k.size == f.Size && k.written.Equal(f.Written)
}

// look reads a file. One that cannot be read does not keep the others from being found, and is
// tried again with the next search.
func (s *shelf) look(h store.Harness, f harness.TranscriptFile) {
	outline, ok, err := chat.ReadOutline(chat.File{ID: f.ID, Path: f.Path, Format: harness.FormatOf(h)})
	if err != nil {
		delete(s.read, f.Path)
		return
	}
	s.read[f.Path] = known{size: f.Size, written: f.Written, ok: ok, outline: outline}
}

func (s *shelf) conversation(f harness.TranscriptFile) (Conversation, bool) {
	k := s.read[f.Path]
	k.outline.Title = cmp.Or(chat.OneLine(s.names[f.ID].Text), k.outline.Title)
	return Conversation{ID: f.ID, Outline: k.outline, UpdatedAt: f.Written}, k.ok
}

func matches(c Conversation, words []string) bool {
	if len(words) == 0 || len(words) == 1 && strings.HasPrefix(c.ID, words[0]) {
		return true
	}
	all := strings.ToLower(strings.Join([]string{c.Title, c.First, c.Last, c.Cwd, c.Branch}, "\n"))
	for _, word := range words {
		if !strings.Contains(all, word) {
			return false
		}
	}
	return true
}

// codexNames is Codex's list of names, read again when the file changed.
func (x *Index) codexNames(dir string) (map[string]harness.CodexName, error) {
	info, err := os.Stat(harness.CodexIndex(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if last, ok := x.indexes[dir]; ok && last.size == info.Size() && last.written.Equal(info.ModTime()) {
		return last.names, nil
	}
	names, err := harness.CodexNames(dir)
	if err != nil {
		return nil, err
	}
	x.indexes[dir] = index{info.Size(), info.ModTime(), names}
	return names, nil
}
