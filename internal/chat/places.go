package chat

import (
	"bufio"
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Places are the folders that a conversation names, the latest first in each.
type Places struct {
	// Edited are those of the files that the agent changed.
	Edited []string
	// Visited are those that it was in, or that a command of its went to.
	Visited []string
	// Ran are those that a tool of its ran in, as the session file says, without what a command's
	// text names.
	Ran []string
	// Subagents are the files of subagents that were read for Edited.
	Subagents []string
	// Cut says that not all of a very long conversation, or of its subagents', was looked at.
	Cut bool
}

const maxPlacesRead = 64 << 20

// goesTo finds the folder that a command goes to, when it is written out in full. One with a
// variable or a pattern is left out: nothing here guesses.
var goesTo = regexp.MustCompile(`(?:^|[\s;&|(])(?:cd|git\s+-C)\s+(?:"(/[^"$` + "`" + `\\]*)"|'(/[^']*)'|(/[^\s;&|()<>"'$` + "`" + `\\*?\[{~]*))($|[\s;&|)])`)

// ReadPlaces looks through a conversation for the folders that the agent works in, and through
// those of its subagents for the files that they changed.
func ReadPlaces(file File) (Places, error) {
	r, err := open(file, pageLimits)
	if err != nil {
		return Places{}, err
	}
	defer r.f.Close()
	found := newPlacesFound()
	cut, err := found.read(r, maxPlacesRead, nil)
	if err != nil {
		return Places{}, err
	}
	beside := found.readSubagents(file)
	out := found.places()
	out.Cut = cut || beside
	return out, nil
}

func (r *reading) places(limit int64) (Places, error) {
	found := newPlacesFound()
	cut, err := found.read(r, limit, nil)
	if err != nil {
		return Places{}, err
	}
	out := found.places()
	out.Cut = cut
	return out, nil
}

// placesFound is what has been seen so far, in one conversation or several.
type placesFound struct {
	edited               edits
	visited, ran         latest
	agents               []string // the subagents that a conversation names
	subagents            []string // the files of those that were read
	isKnownAgent, isRead map[string]bool
}

func newPlacesFound() *placesFound {
	return &placesFound{edited: edits{}, visited: latest{}, ran: latest{}, isKnownAgent: map[string]bool{}, isRead: map[string]bool{}}
}

// read takes in the last limit bytes of a conversation, and says whether that left out its start.
// A subagent's is read for its changes only, and of its lines only those that mayTell lets through.
func (p *placesFound) read(r *reading, limit int64, mayTell func([]byte) bool) (cut bool, err error) {
	start := max(0, r.size-limit)
	cut = start > 0
	lines := bufio.NewReaderSize(io.NewSectionReader(r.f, start, r.size-start), 256<<10)
	if cut {
		if _, err := lines.ReadBytes('\n'); err != nil && !errors.Is(err, io.EOF) {
			return false, err
		}
	}
	isMain := mayTell == nil
	cwd := ""
	var at time.Time // a line without a time counts as of the one before
	for {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return cut, nil // what is left is still being written
		}
		if err != nil {
			return false, err
		}
		if !isMain && !mayTell(line) {
			continue
		}
		said := r.parse(line)
		if said.at != nil {
			at = *said.at
		}
		if cwd = cmp.Or(said.cwd, cwd); cwd != "" && isMain {
			p.visited.add(cwd)
		}
		for _, e := range said.entries {
			if isMain && said.cwd != "" && (e.Tool != nil || e.Result != nil) {
				p.ran.add(said.cwd)
			}
			if isMain && e.Tool != nil && e.Tool.Verb == VerbRun {
				p.goes(cmp.Or(e.Tool.Input, e.Tool.Target))
			}
			if e.Result == nil {
				continue
			}
			if id := e.Result.Task; id != "" && !p.isKnownAgent[id] {
				p.isKnownAgent[id] = true
				p.agents = append(p.agents, id)
			}
			for _, c := range e.Result.Changes {
				path, moved, isMoved := strings.Cut(c.Path, " → ")
				if isMoved {
					path = moved
				}
				if path != "" && !filepath.IsAbs(path) && cwd != "" {
					path = filepath.Join(cwd, path)
				}
				// What a subagent changed in a folder that is gone, such as a worktree of its own,
				// says nothing about where the work is.
				if filepath.IsAbs(path) && (isMain || isFolder(filepath.Dir(path))) {
					p.edited.add(filepath.Dir(path), at)
				}
			}
		}
	}
}

// goes notes the folders that a command names.
func (p *placesFound) goes(command string) {
	for {
		m := goesTo.FindStringSubmatchIndex(command)
		if m == nil {
			return
		}
		end := len(m) - 2 // the last group
		for i := 2; i < end; i += 2 {
			if m[i] >= 0 {
				p.visited.add(filepath.Clean(command[m[i]:m[i+1]]))
			}
		}
		// What ends one can begin the next: "cd /a;cd /b".
		command = command[m[end]:]
	}
}

func (p *placesFound) places() Places {
	return Places{Edited: p.edited.first(), Visited: p.visited.first(), Ran: p.ran.first(), Subagents: p.subagents}
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// edits are when a file was last changed in each folder.
type edits map[string]edit

type edit struct {
	at time.Time
	n  int // tells apart two of one time: the one that was read later is the later one
}

func (e edits) add(folder string, at time.Time) {
	n := e[""].n + 1
	e[""] = edit{n: n}
	if had, ok := e[folder]; !ok || !at.Before(had.at) {
		e[folder] = edit{at, n}
	}
}

func (e edits) first() []string {
	delete(e, "")
	out := make([]string, 0, len(e))
	for folder := range e {
		out = append(out, folder)
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(e[b].at.Compare(e[a].at), cmp.Compare(e[b].n, e[a].n)) })
	return out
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
