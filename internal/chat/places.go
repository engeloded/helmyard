package chat

import (
	"bufio"
	"cmp"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Places are the folders that a conversation names, the latest first in each.
type Places struct {
	// Edited are those of the files that the agent changed.
	Edited []string
	// Visited are those that it was in, or that a command of its went to.
	Visited []string
	// Cut says that only the end of a very long conversation was looked at.
	Cut bool
}

const maxPlacesRead = 64 << 20

// goesTo finds the folder that a command goes to, when it is written out in full. One with a
// variable or a pattern is left out: nothing here guesses.
var goesTo = regexp.MustCompile(`(?:^|[\s;&|(])(?:cd|git\s+-C)\s+(?:"(/[^"$` + "`" + `\\]*)"|'(/[^']*)'|(/[^\s;&|()<>"'$` + "`" + `\\*?\[{~]*))($|[\s;&|)])`)

// ReadPlaces looks through a conversation for the folders that the agent works in.
func ReadPlaces(file File) (Places, error) {
	r, err := open(file, pageLimits)
	if err != nil {
		return Places{}, err
	}
	defer r.f.Close()
	return r.places(maxPlacesRead)
}

func (r *reading) places(limit int64) (Places, error) {
	start := max(0, r.size-limit)
	out := Places{Cut: start > 0}
	lines := bufio.NewReaderSize(io.NewSectionReader(r.f, start, r.size-start), 256<<10)
	if out.Cut {
		if _, err := lines.ReadBytes('\n'); err != nil && !errors.Is(err, io.EOF) {
			return Places{}, err
		}
	}
	cwd := ""
	edited, visited := latest{}, latest{}
	for {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			break // what is left is still being written
		}
		if err != nil {
			return Places{}, err
		}
		said := r.parse(line)
		if cwd = cmp.Or(said.cwd, cwd); cwd != "" {
			visited.add(cwd)
		}
		for _, e := range said.entries {
			if e.Tool != nil && e.Tool.Verb == VerbRun {
				for command := cmp.Or(e.Tool.Input, e.Tool.Target); ; {
					m := goesTo.FindStringSubmatchIndex(command)
					if m == nil {
						break
					}
					end := len(m) - 2 // the last group
					for i := 2; i < end; i += 2 {
						if m[i] >= 0 {
							visited.add(filepath.Clean(command[m[i]:m[i+1]]))
						}
					}
					// What ends one can begin the next: "cd /a;cd /b".
					command = command[m[end]:]
				}
			}
			if e.Result == nil {
				continue
			}
			for _, c := range e.Result.Changes {
				path, _, _ := strings.Cut(c.Path, " → ")
				if path != "" && !filepath.IsAbs(path) && cwd != "" {
					path = filepath.Join(cwd, path)
				}
				if filepath.IsAbs(path) {
					edited.add(filepath.Dir(path))
				}
			}
		}
	}
	out.Edited, out.Visited = edited.first(), visited.first()
	return out, nil
}

// latest counts when a folder was named last.
type latest map[string]int

func (l latest) add(folder string) { l[folder] = l.next() }

func (l latest) next() int {
	n := l[""] + 1
	l[""] = n
	return n
}

func (l latest) first() []string {
	delete(l, "")
	out := make([]string, 0, len(l))
	for folder := range l {
		out = append(out, folder)
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Compare(l[b], l[a]) })
	return out
}
