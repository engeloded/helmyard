package chat

import (
	"bytes"
	"cmp"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// Setup is what a conversation tells of how its agent runs.
type Setup struct {
	runtime.Setup
	Context *Context `json:"context,omitempty"`
	window  windowSearch
}

// windowSearch is how far the search for the model's window has come, while that is not known.
type windowSearch int

const (
	windowSought windowSearch = iota
	// windowUnsaid means that nobody says it: the agent changed the model by itself, or has none
	// with two windows.
	windowUnsaid
	// windowAsLaunched means that nothing has changed since the agent was started.
	windowAsLaunched
)

// Context is how full the conversation is.
type Context struct {
	// Tokens is what the agent's last request had, 0 when it was summed up since.
	Tokens int64 `json:"tokens"`
	// The limit is not known when Limit is 0.
	runtime.ContextLimit
	// Model is the one that it was with, by its readable name.
	Model string `json:"model,omitempty"`
}

// fill adds what an earlier line told. A model comes with its effort: what is not said of it is
// not known. A stale line is from before the agent was started again, which can run with something
// else by now. The conversation is as long as it was.
func (s *Setup) fill(earlier Setup, stale bool) {
	if s.Window == "" && s.window == windowSought && earlier.Model != "" && !stale {
		if s.Model == "" || s.Model == earlier.Model {
			s.Window, s.window = earlier.Window, earlier.window
		} else {
			s.window = windowUnsaid
		}
	}
	if s.Model == "" && !stale {
		effort := s.Effort
		s.Model, s.ModelID, s.Effort = earlier.Model, earlier.ModelID, cmp.Or(effort, earlier.Effort)
	}
	if s.Mode == "" && !stale {
		s.Mode, s.Permissions = earlier.Mode, earlier.Permissions
	}
	if s.Context == nil && earlier.Context != nil {
		context := *earlier.Context
		s.Context = &context
	}
	if s.Context != nil && s.Context.Model == "" {
		s.Context.Model = earlier.Model
	}
}

// fromLaunch notes that nothing before counts for the window of the model, only how the agent was
// started.
func (s *Setup) fromLaunch(launched runtime.Setup) {
	if s.Window != "" || s.window != windowSought {
		return
	}
	s.window = windowAsLaunched
	if s.Model != "" && s.Model == launched.Model {
		s.Window = launched.Window
	}
}

func (s Setup) complete() bool {
	return (s.Window != "" || s.window != windowSought) && s.Model != "" && s.Effort != "" && s.Mode != "" && s.Context != nil && s.Context.Model != ""
}

// setupReach is how far before the page the end of a conversation is read for its setup, which
// Codex writes only at the start of a turn.
const setupReach = 2 << 20

// take adds what a line before the others told. stale says that it is from before the agent was
// started.
func (r *reading) take(setup *Setup, line parsed) (stale bool) {
	old := line.isBefore(r.started)
	setup.fill(line.setup, old)
	if stale = old && line.at != nil; stale {
		setup.fromLaunch(r.launched)
	}
	return stale
}

// setupBefore looks for what is still missing in the lines before that place.
func (r *reading) setupBefore(end int64, setup *Setup) error {
	var buf []byte
	stale := false // from there on back only the size of the context counts
	for start, left := end, min(setupReach, r.left); !setup.complete() && !(stale && setup.Context != nil); {
		nl := bytes.LastIndexByte(buf[:max(0, len(buf)-1)], '\n')
		if nl >= 0 || start == 0 && len(buf) > 0 {
			line := r.parse(bytes.TrimSpace(buf[nl+1:]))
			stale = r.take(setup, line)
			buf = buf[:nl+1]
			continue
		}
		size := min(r.lim.chunk, start, left)
		if size <= 0 {
			if start == 0 {
				setup.fromLaunch(r.launched)
			}
			break
		}
		chunk, err := r.readAt(start-size, size)
		if err != nil {
			return err
		}
		start, left = start-size, left-size
		buf = append(chunk, buf...)
	}
	return nil
}
