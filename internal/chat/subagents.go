package chat

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// SubagentState is how a subagent stands.
type SubagentState string

const (
	SubagentRunning SubagentState = "running"
	SubagentDone    SubagentState = "done"
	SubagentFailed  SubagentState = "failed" // or stopped
	// SubagentLeft is one that had not ended when its session did.
	SubagentLeft SubagentState = "left"
)

// Subagent is an agent that the agent of a conversation started within itself.
type Subagent struct {
	// ID is empty while its own conversation is not known.
	ID string `json:"id,omitempty"`
	// Call is the entry's tool call that started it.
	Call  string        `json:"call"`
	Title string        `json:"title"`
	State SubagentState `json:"state"`
	// Depth is 0 for one that the main agent started, 1 for one that such a one started.
	Depth     int        `json:"depth,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

// Bounds of the list. Both agents allow fewer levels.
const (
	maxSubagents     = 200
	maxSubagentDepth = 5
)

// subagentReader is what differs between the agents. root is the main conversation.
type subagentReader struct {
	// mayTell sorts out, before it is parsed, a line that says nothing about subagents.
	mayTell func(raw []byte) bool
	// file is the conversation of a subagent, ErrNoEntry when root has none with that id.
	file func(root File, id string) (File, error)
	// notes reads what stands beside the conversations, nil when nothing does.
	notes func(s *Subagents, root File) (*agentNotes, error)
	// settle corrects what the calls of one agent say with what only the subagents' own files and
	// the notes have, and leaves out those that are not its own. by is "" for the main agent.
	settle func(s *Subagents, root File, notes *agentNotes, by string, calls []agentCall) ([]agentCall, error)
}

var subagentReaders = map[runtime.TranscriptFormat]subagentReader{
	runtime.TranscriptFormatClaude: {mayTell: claudeTellsOfAgents, file: claudeSubagentFile, notes: claudeNotes, settle: settleClaude},
	runtime.TranscriptFormatCodex:  {mayTell: codexTellsOfAgents, file: codexSubagentFile, notes: func(*Subagents, File) (*agentNotes, error) { return nil, nil }, settle: settleCodex},
}

// agentCall is one start of a subagent, as its starter's conversation tells it.
type agentCall struct {
	call, id, title string
	state           SubagentState
	started, ended  *time.Time
	// woken is when it last began to work, nil when that is when it started.
	woken *time.Time
}

// agentLog is what one conversation says about subagents, and about its own turn.
type agentLog struct {
	calls []agentCall
	turn  Turn
	at    *time.Time // of the last line that said something about the turn
	// isStopped says that its last turn was broken off.
	isStopped bool
	// asked is when the user last wrote.
	asked *time.Time
}

// Subagents lists the subagents of conversations. It remembers how far it has read.
type Subagents struct {
	logs  follower[agentLog]
	metas claudeMetas
}

// agentNotes says who started whom.
type agentNotes struct {
	of       map[string]claudeAgentMeta // by the id of the subagent
	byCall   map[string]string
	starters map[string]bool
	// strays work, but nobody knows yet who started them.
	strays []agentCall
}

// startsNone reports that a subagent is known to have started none, so nobody has to read its file.
func (n *agentNotes) startsNone(id string) bool { return n != nil && !n.starters[id] }

// SubagentFile is the conversation of a subagent that belongs to the one in root.
func SubagentFile(root File, id string) (File, error) {
	reader, ok := subagentReaders[root.Format]
	if !ok {
		return File{}, ErrNoEntry
	}
	return reader.file(root, id)
}

// List has the subagents of a conversation, each below the one that started it. One is listed while
// it or one below it works, and from then until the user's next message. alive is since when the
// agent's program runs, zero when it does not: what was running before that is not any more.
func (s *Subagents) List(root File, alive time.Time) ([]Subagent, error) {
	reader, ok := subagentReaders[root.Format]
	if !ok {
		return nil, nil
	}
	main, err := s.log(root, reader.mayTell)
	if err != nil {
		return nil, fmt.Errorf("chat: subagents: %w", err)
	}
	notes, err := reader.notes(s, root)
	if err != nil {
		return nil, fmt.Errorf("chat: subagents: %w", err)
	}
	w := agentWalk{Subagents: s, reader: reader, root: root, notes: notes, alive: alive, walked: map[string]bool{}}
	if main.asked != nil {
		w.asked = *main.asked
	}
	found, err := w.below("", withStrays(main.calls, notes), 0)
	if err != nil {
		return nil, fmt.Errorf("chat: subagents: %w", err)
	}
	return found.list[:min(len(found.list), maxSubagents)], nil
}

// withStrays shows with the main agent's own those of which nobody knows the starter. While one of
// its own calls has no subagent yet, a stray is most likely that one.
func withStrays(calls []agentCall, notes *agentNotes) []agentCall {
	if notes == nil {
		return calls
	}
	known := map[string]bool{}
	for _, c := range calls {
		id := cmp.Or(c.id, notes.byCall[c.call])
		if id == "" && c.state == SubagentRunning {
			return calls
		}
		known[id] = true
	}
	strays := slices.DeleteFunc(slices.Clone(notes.strays), func(c agentCall) bool { return known[c.id] })
	return append(calls, strays...)
}

// agentWalk goes once through the subagents of a conversation.
type agentWalk struct {
	*Subagents
	reader subagentReader
	root   File
	notes  *agentNotes
	alive  time.Time
	asked  time.Time // the user's last message
	walked map[string]bool
}

// agentBranch is what some calls and all below them come to.
type agentBranch struct {
	list  []Subagent
	works bool
	ended time.Time // the last of them
}

func (w *agentWalk) below(by string, calls []agentCall, depth int) (out agentBranch, err error) {
	if calls, err = w.reader.settle(w.Subagents, w.root, w.notes, by, calls); err != nil {
		return out, err
	}
	last := map[string]int{}
	for i, c := range calls {
		last[c.id] = i
	}
	for i, c := range calls {
		// One that was called again is the same one.
		if c.id != "" && (last[c.id] != i || w.walked[c.id]) {
			continue
		}
		branch, err := w.branch(c, depth)
		if err != nil {
			return out, err
		}
		if branch.works || branch.ended.After(w.asked) {
			out.list = append(out.list, branch.list...)
		}
		out.works = out.works || branch.works
		out.ended = later(out.ended, branch.ended)
	}
	return out, nil
}

// branch is one subagent with all below it.
func (w *agentWalk) branch(c agentCall, depth int) (out agentBranch, err error) {
	var file File
	if c.id != "" {
		w.walked[c.id] = true
		if file, err = w.reader.file(w.root, c.id); err != nil && !errors.Is(err, ErrNoEntry) {
			return out, err
		}
	}
	if c, err = w.settled(c, file); err != nil {
		return out, err
	}
	if file.Path != "" && depth+1 < maxSubagentDepth && !w.notes.startsNone(c.id) {
		log, err := w.log(file, w.reader.mayTell)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return out, err
		}
		if out, err = w.below(c.id, log.calls, depth+1); err != nil {
			return out, err
		}
	}
	out.works = out.works || c.state == SubagentRunning
	if c.ended != nil {
		out.ended = later(out.ended, *c.ended)
	}
	self := Subagent{ID: c.id, Call: c.call, Title: c.title, State: c.state, Depth: depth, StartedAt: c.started, EndedAt: c.ended}
	out.list = append([]Subagent{self}, out.list...)
	return out, nil
}

// settled says when a call ended, also one that ended with the program of the agent. Where nobody
// noted that, it was after the subagent last wrote something.
func (w *agentWalk) settled(c agentCall, file File) (agentCall, error) {
	if c.woken == nil {
		c.woken = c.started
	}
	if c.state == SubagentRunning {
		c.ended = nil
		if !w.alive.IsZero() && (c.woken == nil || !c.woken.Before(w.alive)) {
			return c, nil
		}
		c.state = SubagentLeft
		if !w.alive.IsZero() {
			c.ended = &w.alive
			return c, nil
		}
	}
	if c.ended != nil {
		return c, nil
	}
	c.ended = c.woken
	if file.Path == "" {
		return c, nil
	}
	info, err := os.Stat(file.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("conversation of a subagent: %w", err)
	}
	wrote := info.ModTime().UTC()
	c.ended = &wrote
	return c, nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// log is a copy of what a conversation says by now.
func (s *Subagents) log(file File, mayTell func([]byte) bool) (out agentLog, err error) {
	parse := file.parser()
	err = s.logs.read(file, func() agentLog { return agentLog{} }, func(at agentLog, raw []byte) agentLog {
		if !mayTell(raw) {
			return at
		}
		return at.with(parse(raw))
	}, func(at agentLog) {
		out = at
		out.calls = slices.Clone(at.calls[max(0, len(at.calls)-maxSubagents):])
	})
	return out, err
}

// with takes in one more line. It changes the calls in place: only the follower has them.
func (l agentLog) with(line parsed) agentLog {
	if line.turn != "" {
		l.turn, l.at = line.turn, line.at
		l.isStopped = slices.ContainsFunc(line.entries, func(e Entry) bool { return e.Kind == KindInterrupted })
	}
	for _, e := range line.entries {
		if e.Kind == KindUser {
			l.asked = e.At
		}
		if e.Tool != nil && e.Tool.Verb == VerbAgent {
			l.calls = append(l.calls, agentCall{call: e.Tool.ID, title: e.Tool.Target, state: SubagentRunning, started: e.At})
		}
		if e.Result != nil {
			l.take(*e.Result, e.At)
		}
	}
	return l
}

// take notes what came of a call. An agent that was called again has the same id, so the last
// one counts.
func (l agentLog) take(r Result, at *time.Time) {
	for i, c := range slices.Backward(l.calls) {
		if (r.For == "" || r.For != c.call) && (r.Task == "" || r.Task != c.id) {
			continue
		}
		c.id = cmp.Or(c.id, r.Task)
		switch r.Status {
		case StatusDone:
			c.state, c.ended = SubagentDone, at
		case StatusFailed:
			c.state, c.ended = SubagentFailed, at
		case StatusRunning:
			c.state = SubagentRunning
		}
		l.calls[i] = c
		return
	}
}
