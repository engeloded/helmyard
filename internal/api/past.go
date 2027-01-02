package api

import (
	"log"
	"os"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

// Past is a session with what became of it.
type Past struct {
	Session
	// End is how its latest run ended, absent while that goes on.
	End *End `json:"end,omitempty"`
	// LastMessage is the end of the last thing its agent said.
	LastMessage string `json:"last_message,omitempty"`
}

// End is how a run ended.
type End struct {
	Outcome  store.Outcome `json:"outcome"`
	ExitCode *int          `json:"exit_code,omitempty"`
	At       time.Time     `json:"at"`
}

func toEnd(end *store.RunEnd) *End {
	if end == nil {
		return nil
	}
	return &End{Outcome: end.Outcome, ExitCode: end.ExitCode, At: end.At}
}

// past adds to each session how it ended and what its agent said last.
func (s *Server) past(rows []store.Session, view *overview.View) ([]Past, error) {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	runs, err := s.cfg.Store.LastRuns(ids)
	if err != nil {
		return nil, err
	}
	out := make([]Past, 0, len(rows))
	for _, row := range rows {
		out = append(out, Past{Session: s.toSession(row, view), End: toEnd(runs[row.ID].End), LastMessage: s.lastMessage(row)})
	}
	return out, nil
}

// missingFor is how long a conversation that was not found is not looked for again: that reads folders.
const missingFor = time.Minute

// maxSaid bounds how many conversations' last messages are remembered.
const maxSaid = 1000

// said remembers the last message of each conversation while its file does not change, so that a list
// of sessions reads none of them twice.
type said struct {
	mu   sync.Mutex
	last map[string]lastSaid
}

type lastSaid struct {
	path string
	// missed is when its file was not found, while path is "".
	missed time.Time
	size   int64
	at     time.Time
	text   string
}

// lastMessage is "" when there is none, or none that can be read: Chat says why to whoever opens it.
func (s *Server) lastMessage(row store.Session) string {
	if row.Harness.IsShell() || row.ConversationID == "" {
		return ""
	}
	s.said.mu.Lock()
	defer s.said.mu.Unlock()
	key := transcriptKey(row)
	one := s.said.last[key]
	if one.path == "" {
		if s.now().Sub(one.missed) < missingFor {
			return ""
		}
		path, err := s.cfg.Supervisor.TranscriptPath(row)
		if err != nil {
			log.Printf("api: session %s: its conversation: %v", row.ID, err)
		}
		if err != nil || path == "" {
			s.said.keep(key, lastSaid{missed: s.now()})
			return ""
		}
		one.path = path
	}
	info, err := os.Stat(one.path)
	if err != nil {
		s.said.keep(key, lastSaid{missed: s.now()})
		return ""
	}
	if info.Size() == one.size && info.ModTime().Equal(one.at) {
		return one.text
	}
	text, err := chat.ReadLastMessage(chat.File{Path: one.path, Format: harness.FormatOf(row.Harness)})
	if err != nil {
		s.said.keep(key, one)
		return one.text
	}
	one.size, one.at, one.text = info.Size(), info.ModTime(), text
	s.said.keep(key, one)
	return text
}

// keep needs the lock.
func (s *said) keep(key string, one lastSaid) {
	if s.last == nil || len(s.last) >= maxSaid {
		s.last = map[string]lastSaid{}
	}
	s.last[key] = one
}
