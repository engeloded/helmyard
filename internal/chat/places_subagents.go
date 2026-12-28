package chat

import (
	"bytes"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	runtime "github.com/engeloded/helmyard/internal/harness"
)

// Bounds of what is read of subagents: their files can be far larger than the conversation.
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
	wrote time.Time
}

// readSubagents adds what the subagents changed, the one that wrote last first. One that cannot be
// read is passed over. cut says that not all of them were read.
func (p *placesFound) readSubagents(root File) (cut bool) {
	words := tellsOfChanges[root.Format]
	mayTell := func(raw []byte) bool {
		return slices.ContainsFunc(words, func(word string) bool { return bytes.Contains(raw, []byte(word)) })
	}
	ids := p.agents
	if root.Format == runtime.TranscriptFormatClaude {
		ids = claudeAgentIDs(root) // one folder holds them all, also those of subagents
	}
	var waiting []subagentOnDisk
	queued, named, left := 0, len(p.agents), int64(maxAllSubagents)
	for {
		for ; queued < len(ids); queued++ {
			file, err := SubagentFile(root, ids[queued])
			if err == nil {
				var info os.FileInfo
				if info, err = os.Stat(file.Path); err == nil {
					waiting = append(waiting, subagentOnDisk{file, info.ModTime()})
				}
			}
			if err != nil && !errors.Is(err, ErrNoEntry) {
				log.Printf("chat: folders of a subagent: %v", err)
			}
		}
		if len(waiting) == 0 {
			return cut
		}
		if len(p.subagents) == maxPlacesSubagents || left <= 0 {
			return true
		}
		slices.SortStableFunc(waiting, func(a, b subagentOnDisk) int { return b.wrote.Compare(a.wrote) })
		next := waiting[0].file
		waiting = waiting[1:]
		if p.isRead[next.Path] {
			continue
		}
		p.isRead[next.Path] = true
		r, err := open(next, pageLimits)
		if err != nil {
			log.Printf("chat: folders of a subagent: %v", err)
			continue
		}
		limit := min(int64(maxSubagentPlaces), left)
		left -= min(r.size, limit)
		isCut, err := p.read(r, limit, mayTell)
		if err := errors.Join(err, r.f.Close()); err != nil {
			log.Printf("chat: folders of a subagent: %v", err)
		}
		p.subagents = append(p.subagents, next.Path)
		cut = cut || isCut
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
