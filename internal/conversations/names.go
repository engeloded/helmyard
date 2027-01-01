package conversations

import (
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// Names returns what the agent keeps of the names of these conversations, as they are now. One
// that is absent is not known: it has no file, or it was not read yet, which a later call does. A
// name that is empty is known to be none.
//
// For Claude only the title that the user or a hook gave is in the file, so it counts as the user's.
func (x *Index) Names(h store.Harness, dir string, ids []string) (map[string]harness.Name, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if h == store.HarnessCodex {
		return x.ofCodex(dir, ids)
	}
	s, err := x.shelf(place{h, dir}, true)
	if err != nil {
		return nil, err
	}
	// The files are the last written first, so of one conversation in two projects the first counts.
	files := make(map[string]harness.TranscriptFile, len(s.files))
	for _, f := range s.files {
		if _, seen := files[f.ID]; !seen {
			files[f.ID] = f
		}
	}
	out := map[string]harness.Name{}
	until, reads := time.Now().Add(x.readFor), 0
	for _, id := range ids {
		f, ok := files[id]
		if !ok {
			continue
		}
		if !s.knows(f) {
			if reads >= x.maxReads || time.Now().After(until) {
				continue
			}
			reads++
			s.look(h, f)
		}
		if k := s.read[f.Path]; k.ok && k.outline.NameKnown {
			out[id] = harness.Name{}
			if k.outline.Named != "" {
				out[id] = harness.Name{Text: k.outline.Named, Origin: harness.NameByUser}
			}
		}
	}
	return out, nil
}

// ofCodex looks at the list of names only. The list of the files, which can be long, is not needed.
func (x *Index) ofCodex(dir string, ids []string) (map[string]harness.Name, error) {
	names, err := x.codexNames(dir)
	if err != nil {
		return nil, err
	}
	out := make(map[string]harness.Name, len(ids))
	for _, id := range ids {
		out[id] = names[id]
	}
	return out, nil
}
