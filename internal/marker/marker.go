// Package marker is what the agents' hooks tell the daemon: one small file for each
// conversation that says whether it waits for the user. The hooks write them, the watcher
// reads them.
//
// A hook never clears an explicit question by saying something vaguer. Claude sends a
// notification seconds after it put a question, and another when it has been idle for a
// while; both keep the question beside what they say, and the watcher decides from the
// transcript whether it was answered.
package marker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// Kind is what a session asks of the user. Empty means nothing.
type Kind string

const (
	// Question is an explicit question with a text.
	Question Kind = "question"
	// Dialog holds the agent until the user answers, such as a permission prompt.
	Dialog Kind = "dialog"
	// Plan is the dialog that asks for the approval of a plan. The watcher tells it from the
	// others; no marker has it.
	Plan Kind = "plan"
	// Message means the turn ended and the agent waits for the next message.
	Message Kind = "message"
)

// Asked is an explicit question that a later notice was written over.
type Asked struct {
	ID     string    `json:"id,omitempty"`
	Prompt string    `json:"prompt,omitempty"`
	At     time.Time `json:"at"`
}

// Marker is the latest a conversation's hooks said.
type Marker struct {
	Conversation string        `json:"conversation"`
	Harness      store.Harness `json:"harness"`
	Cwd          string        `json:"cwd"`
	// ConfigDir is the folder the agent keeps its files in.
	ConfigDir string `json:"config_dir"`
	// SessionID is the app's session that the agent runs in, "" for none. An agent started
	// by that session's agent inherits it.
	SessionID  string `json:"session_id,omitempty"`
	Transcript string `json:"transcript,omitempty"`
	Asks       Kind   `json:"asks,omitempty"`
	Prompt     string `json:"prompt,omitempty"`
	// ID is the tool call of a question.
	ID  string `json:"id,omitempty"`
	Ask *Asked `json:"ask,omitempty"`
	// Size is how long a Codex transcript was. What follows tells whether it went on.
	Size      int64     `json:"size,omitempty"`
	WrittenAt time.Time `json:"written_at"`
	// Ended is when Claude's Stop hook said that the turn ended, for a Message. The notice that Claude
	// waits, about a minute later, is of the same end and keeps it. It is zero when only that came.
	Ended time.Time `json:"ended,omitzero"`
}

// Noticed reports that Claude said that it waits, and not only that its turn ended.
func (m Marker) Noticed() bool { return m.Ended.IsZero() || !m.WrittenAt.Equal(m.Ended) }

// Explicit is the question the marker holds, its own or a carried one.
func (m Marker) Explicit() (Asked, bool) {
	if m.Asks == Question {
		return Asked{ID: m.ID, Prompt: m.Prompt, At: m.WrittenAt}, true
	}
	if m.Ask != nil {
		return *m.Ask, true
	}
	return Asked{}, false
}

var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// Dir is the folder of the markers in the app's data folder.
func Dir(dataDir string) string { return filepath.Join(dataDir, "markers") }

func path(dir, conversation string) string { return filepath.Join(dir, conversation+".json") }

func read(file string) (Marker, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return Marker{}, err
	}
	var m Marker
	if err := json.Unmarshal(raw, &m); err != nil {
		return Marker{}, fmt.Errorf("marker: %w", err)
	}
	if !validID.MatchString(m.Conversation) {
		return Marker{}, errors.New("marker: no conversation")
	}
	return m, nil
}

// write replaces the conversation's marker in one step. carry keeps what the new one is written
// over: the question, and when the turn ended whose end both tell.
func write(dir string, m Marker, carry bool) (err error) {
	if carry {
		if old, err := read(path(dir, m.Conversation)); err == nil {
			if asked, ok := old.Explicit(); ok {
				m.Ask = &asked
			}
			if m.Asks == Message && old.Asks == Message {
				m.Ended = old.Ended
			}
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("marker: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("marker: %w", err)
	}
	f, err := os.CreateTemp(dir, ".marker-*") // mode 0600
	if err != nil {
		return fmt.Errorf("marker: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("marker: %w", err)
	}
	return os.Rename(f.Name(), path(dir, m.Conversation))
}

func files(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil // no hook has reported yet
	}
	var out []string
	for _, e := range entries {
		if name := e.Name(); strings.HasSuffix(name, ".json") && !strings.HasPrefix(name, ".") {
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out
}

// List reads every marker. unparseable counts the files that hold none.
func List(dir string) (markers []Marker, unparseable int) {
	for _, file := range files(dir) {
		m, err := read(file)
		switch {
		case err == nil:
			markers = append(markers, m)
		case !errors.Is(err, fs.ErrNotExist):
			unparseable++
		}
	}
	return markers, unparseable
}

// Prune removes the markers older than age that keep does not want, and counts them.
func Prune(dir string, now time.Time, age time.Duration, keep func(Marker) bool) (removed int) {
	for _, file := range files(dir) {
		m, err := read(file)
		if err != nil || now.Sub(m.WrittenAt) <= age || keep(m) {
			continue
		}
		if removeJudged(file, m) {
			removed++
		}
	}
	return removed
}

// removeJudged removes the file only if it still holds the marker that was judged old. A
// hook replaces a marker by renaming over it, so a plain remove could delete a fresh one.
// The file is therefore taken away first, and put back if it is another.
func removeJudged(file string, judged Marker) bool {
	claimed := file + ".prune"
	if os.Rename(file, claimed) != nil {
		return false
	}
	m, err := read(claimed)
	if err == nil && m.WrittenAt.Equal(judged.WrittenAt) {
		return os.Remove(claimed) == nil
	}
	_ = os.Link(claimed, file) // fails when a newer one is there already
	_ = os.Remove(claimed)
	return false
}
