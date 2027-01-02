// Package watcher decides which conversations wait for the user. The hooks' markers say what
// was asked; the transcripts say whether that still stands. It reads only.
package watcher

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

// markerAge is how long the marker of a session that is gone is kept.
const markerAge = 7 * 24 * time.Hour

// Session is a session of the app whose agent may run.
type Session struct {
	ID           string
	Conversation string // the current one, "" while unknown
	Cwd          string
	ConfigDir    string // where its agent keeps its files
	RunStarted   time.Time
	Ended        bool // its agent has ended
}

// Ask is one thing a conversation waits for.
type Ask struct {
	Conversation string
	SessionID    string // the app's session, "" for one outside it
	Cwd          string
	// ID tells one wait of the conversation from the next.
	ID          string
	Asks        marker.Kind
	Prompt      string
	PlanPreview string
	Since       time.Time
	// InTerminal marks what the agent asks before it takes anything from the app. Its hooks do
	// not tell of it, so nothing but the user in the terminal may answer.
	InTerminal bool
	// TurnEnd is when the turn ended whose end it is, for a Message. It does not change when the
	// marker is written again.
	TurnEnd time.Time
	// Stopped marks the end of a turn that the user interrupted: no news to them.
	Stopped bool
	// Unexplained marks a dialog that only the agent's status tells of so far, and not what it is.
	Unexplained bool
	// Request marks what the agent's status tells of, whether a dialog or a plan. Which of them can turn out
	// later, so an alert must not go by it.
	Request bool
	// ReadAgain marks a turn the user deliberately put back in Finished.
	ReadAgain bool
}

// Snapshot is what waits at one time, the longest wait first.
type Snapshot struct {
	Asks []Ask
	// PendingDialogs are Codex permission markers that may be automatic reviews, and markers whose
	// judging panicked, which may ask something. They still
	// hold delivery, but are not user-facing waits. The map is keyed by conversation.
	PendingDialogs map[string]bool
	Unparseable    int // markers and transcripts that could not be understood
	// Ended holds the app's sessions whose agent has ended, though their pane may run on.
	Ended map[string]bool
	// Background holds the app's sessions that have a live subagent or command, whoever works. Claude is
	// called again when that ends, so nothing waits for the user; Codex is not. The time is since when a
	// command alone holds the session, zero with a subagent or an agent that works itself.
	Background map[string]time.Time
	// Unknown holds the app's sessions of which nobody can tell whether anything is left running. The
	// end of a Claude's turn is held then.
	Unknown map[string]bool
	// Paused holds the app's sessions that a usage limit stopped. The daemon fills it in.
	Paused map[string]harness.Limit
	At     time.Time
	// LookAgain is how soon to look again although nothing changes, zero for no such need.
	LookAgain time.Duration
}

// Config is what a Watcher reads.
type Config struct {
	Markers string // their folder
	// Lookup finds the processes that have conversations open, one for each pass;
	// harness.NewLookup by default.
	Lookup func() harness.Lookup
	Now    func() time.Time
	// Screen reads the screen of a session's agent, while it is in that conversation. Without it
	// only the transcript ends a dialog.
	Screen func(sessionID, conversation string) harness.Held
	// Process is what the Claude of a session says of itself, zero when none is in that conversation.
	// Without it only the markers and transcripts tell.
	Process func(sessionID, conversation string) harness.ClaudeProcess
	// Background says whether a session has a live subagent or command, and since when as
	// Snapshot.Background has it. Without it none has. An error says that nobody knows.
	Background func(Session) (since time.Time, running bool, err error)
}

// Watcher keeps what it read of the transcripts. It is not safe for concurrent use.
type Watcher struct {
	cfg   Config
	cache map[string]*facts
	used  map[string]*facts // by the pass under way
	// lookup is that of the pass under way, nil until a marker needs it.
	lookup harness.Lookup
	// dialogs is what the screens told about the open dialog of each conversation.
	dialogs, seen map[string]dialogSight
	// requests is what was seen of what Claude asks by its status, and notices what its hooks said about
	// that in this pass, by conversation.
	requests, requestsSeen map[string]statusSight
	notices                map[string]string
	processes              map[string]processSight // by conversation
	// codex and backs are what was read of Codex's transcripts, by their paths.
	codex, codexUsed map[string]*codexLook
	backs, backsUsed map[string]codexBack
	lookAgain        time.Duration
}

// New returns a Watcher.
func New(cfg Config) *Watcher {
	if cfg.Lookup == nil {
		cfg.Lookup = harness.NewLookup
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Watcher{cfg: cfg, cache: map[string]*facts{}, used: map[string]*facts{}}
}

// Refresh reads the markers and says what waits. sessions are those of the app that have
// not ended.
func (w *Watcher) Refresh(sessions []Session) Snapshot {
	w.lookup = nil
	snap := Snapshot{At: w.cfg.Now(), Ended: map[string]bool{}, Background: map[string]time.Time{}}
	w.seen, w.requestsSeen, w.notices = map[string]dialogSight{}, map[string]statusSight{}, map[string]string{}
	w.codexUsed, w.backsUsed, w.lookAgain = map[string]*codexLook{}, map[string]codexBack{}, 0
	w.readProcesses(sessions, snap.At)
	markers, unparseable := marker.List(w.cfg.Markers)
	snap.Unparseable = unparseable
	w.readBackground(&snap, sessions)
	byConversation := map[string]Session{}
	for _, s := range sessions {
		if s.Ended {
			snap.Ended[s.ID] = true
		}
		if s.Conversation != "" {
			byConversation[s.Conversation] = s
		}
	}
	for _, m := range markers {
		// A marker speaks for a session only if it is of the session's current conversation:
		// an agent started inside a session inherits its id and must not speak for it, and
		// what was started in a session that has ended is gone with it.
		session, own := byConversation[m.Conversation]
		if own && (session.Ended || m.WrittenAt.Before(session.RunStarted)) || !own && m.SessionID != "" {
			continue
		}
		if !w.readMarker(&snap, m, session, own) {
			snap.Unparseable++
		}
	}
	w.addRequests(&snap, sessions)
	w.dialogs, w.requests, w.codex, w.backs = w.seen, w.requestsSeen, w.codexUsed, w.backsUsed
	snap.LookAgain = w.lookAgain
	for _, f := range w.used {
		if f.corrupt {
			snap.Unparseable++
		}
	}
	w.cache, w.used = w.used, map[string]*facts{}
	slices.SortFunc(snap.Asks, func(a, b Ask) int {
		return cmp.Or(a.Since.Compare(b.Since), strings.Compare(a.Conversation, b.Conversation))
	})
	return snap
}

// readBackground asks of each session, with or without a marker, whether it has work left running.
func (w *Watcher) readBackground(snap *Snapshot, sessions []Session) {
	if w.cfg.Background == nil {
		return
	}
	for _, s := range sessions {
		if s.Ended || s.Conversation == "" {
			continue
		}
		err := guard.Do("looking for background work", func() error {
			since, running, err := w.cfg.Background(s)
			if running {
				snap.Background[s.ID] = since
			}
			return err
		})
		if err == nil {
			continue
		}
		if snap.Unknown == nil {
			snap.Unknown = map[string]bool{}
		}
		snap.Unknown[s.ID] = true
		if guard.IsCrash(err) {
			snap.Unparseable++
		}
	}
}

func (s *Snapshot) hold(conversation string) {
	if s.PendingDialogs == nil {
		s.PendingDialogs = map[string]bool{}
	}
	s.PendingDialogs[conversation] = true
}

// readMarker adds what a single marker and its transcript say to the snapshot under construction. It is
// false after a panic.
func (w *Watcher) readMarker(snap *Snapshot, m marker.Marker, session Session, own bool) bool {
	if _, explicit := m.Explicit(); m.Asks == "" && !explicit {
		return true
	}
	if guard.Do("judging what a session waits for", func() error { w.recordWait(snap, m, session, own); return nil }) != nil {
		snap.hold(m.Conversation)
		return false
	}
	return true
}

// unsure reports that a Claude's turn ended, and nobody knows whether it is over for the user.
func (s *Snapshot) unsure(ask Ask, m marker.Marker, session Session) bool {
	return ask.Asks == marker.Message && m.Harness == store.HarnessClaude && s.Unknown[session.ID]
}

// recordWait adds what a marker that may ask something waits for.
func (w *Watcher) recordWait(snap *Snapshot, m marker.Marker, session Session, own bool) {
	if m.Harness == store.HarnessClaude {
		if own && w.overruled(m, session) {
			return
		}
		// One that the app did not start can be a run without a terminal, which waits for nobody.
		if !own && m.Asks == marker.Message && !m.Noticed() {
			return
		}
	}
	_, background := snap.Background[session.ID]
	// One that the app did not start says itself that its command runs on.
	background = background || !own && m.Harness == store.HarnessClaude && m.Asks == marker.Message && commandRuns(m)
	ask, waits := w.judge(m, background, snap.At)
	if !waits {
		return
	}
	if ask.SessionID = session.ID; !own && !w.open(m) {
		return
	}
	if snap.unsure(ask, m, session) {
		snap.hold(m.Conversation)
		return
	}
	if own {
		w.sameRequest(&ask, m, session)
	}
	if ask.SessionID != "" && ask.Asks != marker.Message && w.dialogGone(ask, m.WrittenAt, snap.At) {
		if ask.Asks != marker.Plan || m.Asks != marker.Message {
			return
		}
		// Once Codex's dialog about a plan is gone, its turn has just ended.
		_, f := w.transcript(m)
		ask.Asks, ask.Prompt, ask.TurnEnd = marker.Message, f.last, m.WrittenAt
	}
	if m.Harness == store.HarnessCodex && ask.Asks == marker.Dialog && w.permissionPending(m, snap.At) {
		snap.hold(m.Conversation)
		return
	}
	snap.Asks = append(snap.Asks, ask)
}

// commandRuns reports that the marker's Claude says that it works, or that a command of it runs on.
func commandRuns(m marker.Marker) bool {
	if m.ConfigDir == "" {
		return false
	}
	status := harness.ClaudeNow(m.ConfigDir)[m.Conversation].Status
	return status == "shell" || status == "busy"
}

func (w *Watcher) open(m marker.Marker) bool {
	if w.lookup == nil {
		w.lookup = w.cfg.Lookup()
	}
	pid, err := w.lookup(m.Harness, m.ConfigDir, m.Conversation)
	return err == nil && pid != 0
}

// transcript returns what the marker's transcript says, nothing when it cannot be read.
func (w *Watcher) transcript(m marker.Marker) (string, *facts) {
	path := m.Transcript
	if path == "" {
		path, _ = harness.Transcript(m.Harness, m.ConfigDir, m.Conversation) // none then
	}
	f, err := w.facts(path)
	if err != nil {
		return path, &facts{}
	}
	return path, f
}

// facts reads a file at most once in a pass, and only what is new in it.
func (w *Watcher) facts(path string) (*facts, error) {
	if f, ok := w.used[path]; ok {
		return f, nil
	}
	f, err := readFacts(path, w.cache[path])
	if err != nil {
		return nil, err
	}
	w.used[path] = f
	return f, nil
}

// judge reads the marker's wait: an explicit question until its answer is in the transcript,
// else a dialog that holds the agent or the end of its turn, until the session goes on. The
// end of a turn is no wait while Claude has work left running.
func (w *Watcher) judge(m marker.Marker, background bool, now time.Time) (Ask, bool) {
	ask := Ask{Conversation: m.Conversation, Cwd: m.Cwd, Asks: m.Asks, Since: m.WrittenAt}
	path, f := w.transcript(m)
	if q, ok := m.Explicit(); ok && !f.answered(q) {
		ask.Asks, ask.Prompt, ask.Since = marker.Question, q.Prompt, q.At
		ask.ID = cmp.Or(q.ID, q.At.UTC().Format(time.RFC3339Nano))
		return ask, true
	}
	ask.ID, ask.Prompt = m.WrittenAt.UTC().Format(time.RFC3339Nano), m.Prompt
	if m.Asks != marker.Dialog && m.Asks != marker.Message {
		return ask, false
	}
	if m.Harness == store.HarnessCodex {
		m.Transcript = path
		if !w.codexWaits(m, now) {
			return ask, false
		}
		if m.Asks == marker.Message {
			if plan := w.codexPlan(m); plan.ID != "" {
				ask.Asks, ask.Prompt, ask.PlanPreview = marker.Plan, "", previewOf(plan)
				return ask, true
			}
		}
	} else if f.activity.After(m.WrittenAt) {
		return ask, false
	} else if m.Asks == marker.Dialog && strings.Contains(m.Prompt, claudePlanNotice) {
		ask.Asks, ask.Prompt = marker.Plan, ""
		ask.PlanPreview = f.claudePlanPreview(m, path, now)
	}
	if m.Asks == marker.Message {
		ask.Prompt = f.last
		// Claude is called again when its own background work ends; Codex is not.
		if m.Harness == store.HarnessClaude && background {
			return ask, false
		}
		ask.TurnEnd = m.WrittenAt
		if m.Harness == store.HarnessClaude {
			ask.claudeEnd(m, f)
		}
	}
	return ask, true
}

// claudeEnd fills in which end of a turn it is. The Stop hook names one, which Claude's later notice is of
// too. Without it, or once the user wrote something after it, the last answer tells.
func (ask *Ask) claudeEnd(m marker.Marker, f *facts) {
	if !m.Ended.IsZero() && !f.activity.After(m.Ended) {
		ask.ID, ask.Since, ask.TurnEnd = m.Ended.UTC().Format(time.RFC3339Nano), m.Ended, m.Ended
		if f.lastAt.Before(f.asked) {
			ask.Prompt = "" // the answer is written a moment later: what is there was said before
		}
		return
	}
	ask.Stopped = f.stopped
	switch {
	case f.spoke.After(m.Ended):
		ask.TurnEnd = f.spoke
	case !m.Ended.IsZero():
		ask.TurnEnd = m.Ended
	}
}

// Prune removes old markers of conversations that are neither a session's nor open.
func (w *Watcher) Prune(sessions []Session) int {
	w.lookup = nil
	return marker.Prune(w.cfg.Markers, w.cfg.Now(), markerAge, func(m marker.Marker) bool {
		return slices.ContainsFunc(sessions, func(s Session) bool { return s.Conversation == m.Conversation }) || w.open(m)
	})
}
