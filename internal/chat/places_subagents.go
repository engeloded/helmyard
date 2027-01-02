package chat

import (
	"bytes"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// Bounds of what is read of subagents: their files can be far larger than the conversation. A
// change that only an older file, or the start of a longer one, tells of is missed.
const (
	maxPlacesSubagents = 20
	maxSubagentPlaces  = 8 << 20
	maxAllSubagents    = 64 << 20
)

// tellsOfChanges sorts out, before it is parsed, a line of a subagent that says neither what it
// changed nor which subagents it started.
var tellsOfChanges = map[runtime.TranscriptFormat][]string{
	runtime.TranscriptFormatClaude: {`"toolUseResult"`},
	runtime.TranscriptFormatCodex:  {`"FileChange"`, `"SubAgentActivity"`, `"CollabAgentToolCall"`},
}

type subagentOnDisk struct {
	file  File
	size  int64
	wrote time.Time
}

// maxKeptSubagents bounds the files whose places are remembered.
const maxKeptSubagents = 1000

// subagentPlaces remembers what files of subagents said, so that only one that changed is read
// again: most of them ended long ago.
var subagentPlaces = struct {
	sync.Mutex
	of map[string]keptPlaces
}{of: map[string]keptPlaces{}}

type keptPlaces struct {
	size, limit int64
	wrote       time.Time
	found       *placesFound // not changed once it is kept
}

// placesOfSubagent reads the last limit bytes of a subagent's file. Unlike open it reads nothing
// of the file besides: a subagent is never taken back to an earlier message.
func placesOfSubagent(one subagentOnDisk, limit int64, mayTell func([]byte) bool) (*placesFound, error) {
	path := one.file.Path
	subagentPlaces.Lock()
	kept, ok := subagentPlaces.of[path]
	subagentPlaces.Unlock()
	if ok && kept.size == one.size && kept.wrote.Equal(one.wrote) && min(kept.size, kept.limit) == min(one.size, limit) {
		return kept.found, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	found := newPlacesFound()
	if _, err := found.read(f, one.size, one.file.parser(), limit, mayTell); err != nil {
		return nil, err
	}
	subagentPlaces.Lock()
	defer subagentPlaces.Unlock()
	if len(subagentPlaces.of) >= maxKeptSubagents {
		clear(subagentPlaces.of)
	}
	subagentPlaces.of[path] = keptPlaces{one.size, limit, one.wrote, found}
	return found, nil
}

// add takes in what one subagent's file said.
func (p *placesFound) add(other *placesFound) {
	// The oldest first, so that of two of one time the same stays the later one.
	for _, folder := range slices.Backward(other.edited.ordered()) {
		p.edited.add(folder, other.edited[folder].at)
	}
	for _, id := range other.agents {
		if !p.isKnownAgent[id] {
			p.isKnownAgent[id] = true
			p.agents = append(p.agents, id)
		}
	}
}

// readSubagents adds what the subagents changed, the one that wrote last first. One that cannot be
// read is passed over.
func (p *placesFound) readSubagents(root File) {
	words := tellsOfChanges[root.Format]
	mayTell := func(raw []byte) bool {
		return slices.ContainsFunc(words, func(word string) bool { return bytes.Contains(raw, []byte(word)) })
	}
	ids := p.agents
	if root.Format == runtime.TranscriptFormatClaude {
		ids = claudeAgentIDs(root) // one folder holds them all, also those of subagents
	}
	var waiting []subagentOnDisk
	isRead := map[string]bool{}
	queued, named, left := 0, len(p.agents), int64(maxAllSubagents)
	for {
		for ; queued < len(ids); queued++ {
			file, err := SubagentFile(root, ids[queued])
			if err == nil {
				var info os.FileInfo
				if info, err = os.Stat(file.Path); err == nil {
					waiting = append(waiting, subagentOnDisk{file, info.Size(), info.ModTime()})
				}
			}
			if err != nil && !errors.Is(err, ErrNoEntry) {
				log.Printf("chat: folders of a subagent: %v", err)
			}
		}
		if len(waiting) == 0 || len(p.subagents) == maxPlacesSubagents || left <= 0 {
			return
		}
		slices.SortStableFunc(waiting, func(a, b subagentOnDisk) int { return b.wrote.Compare(a.wrote) })
		next := waiting[0]
		waiting = waiting[1:]
		if isRead[next.file.Path] {
			continue
		}
		isRead[next.file.Path] = true
		limit := min(int64(maxSubagentPlaces), left)
		left -= min(next.size, limit)
		found, err := placesOfSubagent(next, limit, mayTell)
		if err != nil {
			log.Printf("chat: folders of a subagent: %v", err)
			continue
		}
		p.add(found)
		p.subagents = append(p.subagents, next.file.Path)
		// Codex's subagents are known only from their starter's own file.
		if root.Format == runtime.TranscriptFormatCodex {
			ids, named = append(ids, p.agents[named:]...), len(p.agents)
		}
	}
}

func claudeAgentIDs(root File) (ids []string) {
	entries, err := os.ReadDir(claudeAgents(root))
	if err != nil {
		return nil // none, or none that can be read
	}
	for _, entry := range entries {
		id, isAgent := strings.CutPrefix(entry.Name(), "agent-")
		if id, isTalk := strings.CutSuffix(id, ".jsonl"); isAgent && isTalk {
			ids = append(ids, id)
		}
	}
	return ids
}

// Beside says how many files of subagents a conversation has and how long they are together, so
// that one can tell whether they grew. read are those that ReadPlaces gave: Codex's are found
// only there.
func Beside(root File, read []string) (count int, size int64) {
	paths := read
	if root.Format == runtime.TranscriptFormatClaude {
		paths = nil
		for _, id := range claudeAgentIDs(root) {
			if file, err := claudeSubagentFile(root, id); err == nil {
				paths = append(paths, file.Path)
			}
		}
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil {
			count, size = count+1, size+info.Size()
		}
	}
	return count, size
}
