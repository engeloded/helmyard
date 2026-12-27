package chat

import (
	"maps"
	"sync"
	"time"
)

// follower keeps what the lines of each transcript came to so far, and reads only what was added.
type follower[T any] struct {
	mu   sync.Mutex
	seen map[string]*readSoFar[T]
}

// readSoFar is locked while its file is read, which takes a moment the first time and keeps no
// other file waiting.
type readSoFar[T any] struct {
	sync.Mutex
	state T
	files string
	end   int64     // all lines before it were read
	asked time.Time // under the lock of the follower
}

// read takes in what is new in a file, as far as it searches back in a long one, and shows the
// state to look. Nobody else changes it meanwhile.
func (s *follower[T]) read(file File, first func() T, next func(T, []byte) T, look func(T)) error {
	at := s.of(file.Path)
	at.Lock()
	defer at.Unlock()
	f, err := openJoined(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if at.files != f.name() || at.end > f.size {
		at.state, at.end, at.files = first(), max(0, f.size-maxPlanSearch), f.name()
	}
	if at.end, err = linesFrom(f, at.end, f.size, func(line []byte) { at.state = next(at.state, line) }); err != nil {
		return err
	}
	look(at.state)
	return nil
}

// of is what is known of a file. It forgets those that nobody asks for any more.
func (s *follower[T]) of(path string) *readSoFar[T] {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(s.seen, func(_ string, known *readSoFar[T]) bool { return now.Sub(known.asked) >= sideFileAge })
	at := s.seen[path]
	if at == nil {
		at = &readSoFar[T]{}
		if s.seen == nil {
			s.seen = map[string]*readSoFar[T]{}
		}
		s.seen[path] = at
	}
	at.asked = now
	return at
}
