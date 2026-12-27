package harness

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// A Codex conversation is one file, a rollout, until the user goes back to an earlier message.
// From there Codex goes on in a file of its own, a part. Its name has the conversation's id and
// one of the part, and its first line says up to where the file before it still counts. After the
// very first message nothing before it does, and it does not say so.

const codexID = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

var (
	codexRolloutName = regexp.MustCompile(`^rollout-(?:.+-)?(` + codexID + `)(?:_(` + codexID + `))?\.jsonl$`)
	codexWholeID     = regexp.MustCompile(`^` + codexID + `$`)
)

// CodexRolloutName reads the name of a rollout: the conversation it is of, "" when it is none,
// and its own id when it is a part.
func CodexRolloutName(path string) (conversation, part string) {
	m := codexRolloutName.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

// CodexRollout is the file that a conversation goes on in, the last of its parts, "" when there
// is none or no single first one.
func CodexRollout(root, conversation string) (string, error) {
	return codexRollout(root, "", conversation)
}

// CodexWentBack reports that the conversation of a rollout goes on in a later part.
func CodexWentBack(path string) (bool, error) {
	conversation, _ := CodexRolloutName(path)
	if conversation == "" {
		return false, nil
	}
	day := filepath.Dir(path)
	last, err := codexRollout(filepath.Dir(filepath.Dir(filepath.Dir(day))), day, conversation)
	return last != "" && filepath.Base(last) > filepath.Base(path), err
}

// codexRollout looks in the folders of the days from the given one on, or in all of them.
func codexRollout(root, from, conversation string) (string, error) {
	if !codexWholeID.MatchString(conversation) {
		return "", nil
	}
	days, err := filepath.Glob(filepath.Join(root, "*", "*", "*"))
	if err != nil {
		return "", err
	}
	var found []string
	firsts := 0
	for _, day := range days {
		if day < from {
			continue
		}
		files, err := filepath.Glob(filepath.Join(day, "rollout-*-"+conversation+"*.jsonl"))
		if err != nil {
			return "", err
		}
		for _, file := range files {
			id, part := CodexRolloutName(file)
			if id != conversation {
				continue
			}
			if found = append(found, file); part == "" {
				firsts++
			}
		}
	}
	if len(found) == 0 || firsts > 1 {
		return "", nil
	}
	// The names start with the time, and the first file sorts before a part of the same second.
	return slices.MaxFunc(found, func(a, b string) int { return strings.Compare(filepath.Base(a), filepath.Base(b)) }), nil
}

// CodexBase is where a rollout that goes on with another one starts: that file up to End.
type CodexBase struct {
	Path string
	End  int64
}

// CodexWentOn reports that a rollout is not the start of a conversation: the user went back in
// one, or forked it.
func CodexWentOn(path string) (bool, error) {
	if _, part := CodexRolloutName(path); part != "" {
		return true, nil
	}
	_, forked, err := CodexBaseOf(path)
	return forked, err
}

// maxCodexBases bounds the rollouts whose base is remembered.
const maxCodexBases = 1000

// codexBases are what rollouts go on with, by their paths. That never changes, and to find the
// file means to look through all there are.
var codexBases = struct {
	sync.Mutex
	of map[string]CodexBase
}{of: map[string]CodexBase{}}

// CodexBaseOf is what a rollout goes on with, false when it starts by itself. Of a file that is
// gone the path is "".
func CodexBaseOf(path string) (CodexBase, bool, error) {
	codexBases.Lock()
	base, known := codexBases.of[path]
	codexBases.Unlock()
	if known && base.Path == "" {
		return base, true, nil
	}
	if known {
		if _, err := os.Stat(base.Path); err == nil {
			return base, true, nil
		}
	}
	base, ok, err := readCodexBase(path)
	if err != nil || !ok {
		return base, ok, err
	}
	codexBases.Lock()
	defer codexBases.Unlock()
	if len(codexBases.of) >= maxCodexBases {
		clear(codexBases.of)
	}
	codexBases.of[path] = base
	return base, true, nil
}

func readCodexBase(path string) (CodexBase, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return CodexBase{}, false, err
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxCodexMeta)).ReadBytes('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			return CodexBase{}, false, nil // still being written
		}
		return CodexBase{}, false, err
	}
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			Base *struct {
				ID  string `json:"thread_id"`
				End int64  `json:"end_byte_offset"`
			} `json:"history_base"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &meta) != nil || meta.Type != "session_meta" || meta.Payload.Base == nil {
		return CodexBase{}, false, nil
	}
	base := meta.Payload.Base
	if !codexWholeID.MatchString(base.ID) || base.End < 0 {
		return CodexBase{}, false, fmt.Errorf("codex: %s does not say what it goes on with", filepath.Base(path))
	}
	file, err := lookForCodexBase(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(path)))), base.ID)
	if err != nil || file == "" {
		return CodexBase{}, err == nil, err
	}
	info, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return CodexBase{}, true, nil
	}
	if err != nil {
		return CodexBase{}, false, err
	}
	if info.Size() < base.End {
		return CodexBase{}, false, fmt.Errorf("codex: %s is shorter than what goes on with it", filepath.Base(file))
	}
	return CodexBase{Path: file, End: base.End}, true, nil
}

// lookForCodexBase is findCodexBase, but for a test that counts.
var lookForCodexBase = findCodexBase

// findCodexBase finds a rollout by the id of the part, or of the conversation when it is the
// first file, "" when it is gone.
func findCodexBase(root, id string) (string, error) {
	files, err := filepath.Glob(filepath.Join(root, "*", "*", "*", "rollout-*"+id+".jsonl"))
	if err != nil {
		return "", err
	}
	for _, file := range files {
		if conversation, part := CodexRolloutName(file); part == id || part == "" && conversation == id {
			return file, nil
		}
	}
	return "", nil
}
