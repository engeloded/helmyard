package gitview

import (
	"strconv"
	"strings"
	"time"
)

const (
	// maxCounted is how much of the untracked files is read to count their lines, and countTime for how
	// long. The rest are listed without.
	maxCounted = 4 * maxSearched
	countTime  = 2 * time.Second
)

// count reads the output of git diff --raw --numstat -z: the modes of all files, then the numbers of
// lines. A renamed file has its two names in records of their own.
func (r *Repository) count(raw []byte) {
	at := map[string]int{}
	for i, f := range r.Files {
		if f.Change != Untracked {
			at[f.Path] = i
		}
	}
	records := strings.Split(string(raw), "\x00")
	for i := 0; i < len(records); i++ {
		if modes, ok := strings.CutPrefix(records[i], ":"); ok {
			f := strings.Fields(modes) // the modes, the ids and the letter
			if len(f) < 5 {
				continue
			}
			if i++; f[4][0] == 'R' {
				i++
			}
			if i >= len(records) {
				return
			}
			if j, ok := at[records[i]]; ok {
				r.Files[j].modeChanged = f[0] != f[1]
			}
			continue
		}
		f := strings.SplitN(records[i], "\t", 3)
		if len(f) < 3 {
			continue
		}
		path := f[2]
		if path == "" {
			if i += 2; i >= len(records) {
				return
			}
			path = records[i]
		}
		j, ok := at[path]
		if ok && r.Files[j].Secret || IsSecret(path) {
			continue
		}
		added, err := strconv.Atoi(f[0])
		removed, err2 := strconv.Atoi(f[1])
		if err != nil || err2 != nil {
			if ok {
				r.Files[j].Why = WhyBinary
			}
			continue
		}
		r.Added, r.Removed = r.Added+added, r.Removed+removed
		if !ok {
			continue
		}
		if r.Files[j].Why = whyNoLines(r.Files[j], added+removed); r.Files[j].Why == "" {
			r.Files[j].Added, r.Files[j].Removed = &added, &removed
		}
	}
}

// whyNoLines says what changed of a file without any line that did.
func whyNoLines(f File, lines int) Why {
	switch {
	case lines > 0 || f.Change == Conflict:
		return ""
	case f.Change == Renamed:
		return WhyName
	case f.Change == Added || f.Change == Deleted:
		return WhyEmpty
	case f.modeChanged:
		return WhyMode
	}
	return ""
}

// countUntracked counts the lines of the files that git does not know, or says why there are none.
// Those with the name of a secret one are not read.
func (r *Repository) countUntracked() {
	left, until := int64(maxCounted), time.Now().Add(countTime)
	for i := range r.Files {
		f := &r.Files[i]
		if f.Change != Untracked || f.Secret {
			continue
		}
		if strings.HasSuffix(f.Path, "/") {
			f.Why = WhyRepository
			continue
		}
		size, err := sizeOf(r.Root, f.Path)
		if err != nil {
			f.Why = WhyOther
			continue
		}
		if size > maxSearched {
			f.Why = WhyLarge
			continue
		}
		if size > left || time.Now().After(until) {
			continue
		}
		left -= size
		read := readNew(r.Root, f.Path)
		if f.Secret, f.Why = read.secret, read.why; f.Secret || f.Why != "" {
			continue
		}
		added, removed := countLines(read.text), 0
		r.Added += added
		f.Added, f.Removed = &added, &removed
	}
}
