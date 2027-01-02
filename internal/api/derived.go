package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// Live is a session in the snapshot.
type Live struct {
	Session
	// HelperOf is the live session that looks after this one.
	HelperOf string `json:"helper_of,omitempty"`
	// Under is the nearest live session above this one, under which the lists show it.
	Under string `json:"under,omitempty"`
	// Project is the name of the configured project it belongs to, that of its group's lead for all in one.
	Project string `json:"project,omitempty"`
	// BoardProject is the one with tickets that its folder is in: it can only be about a ticket of that one.
	BoardProject string     `json:"board_project,omitempty"`
	LastActivity *time.Time `json:"last_activity,omitempty"`
	// Latest is what the agent did or said last, a line of it.
	Latest *chat.Glance `json:"latest,omitempty"`
	// Paused is the usage limit that stopped the agent, nil while it can work.
	Paused *harness.Limit `json:"paused,omitempty"`
	// Activity is how the session stands, absent when nobody can tell.
	Activity watcher.Activity `json:"activity,omitempty"`
	// ActivityHeld says that Activity is how the session stood a moment ago and nothing tells
	// how it stands now: what must be sure of the state takes it as unknown.
	ActivityHeld bool `json:"activity_held,omitempty"`
	// LeftRunning says that it is "working" only by a subagent or command that it left running: no turn
	// of its agent runs, so what stops or ends a turn is not meant for it.
	LeftRunning bool `json:"left_running,omitempty"`
	// SeenEndKey is there while the session can be marked unread, and is what marking it names.
	SeenEndKey string `json:"seen_end_key,omitempty"`
	// Quota is how much of its usage limits a running Codex last wrote is used.
	Quota []harness.QuotaWindow `json:"quota,omitempty"`
	// Mail is what waits to be delivered to it, in order.
	Mail []Message `json:"mail,omitempty"`
}

// Snapshot is what the dashboard shows: the sessions that have not ended, what waits for
// the user and the groups.
type Snapshot struct {
	Sessions []Live           `json:"sessions"`
	NeedsYou []notifier.Wait  `json:"needs_you"`
	Groups   []overview.Group `json:"groups"`
	// Progress is what is reported of these groups, the latest first.
	Progress []Progress `json:"progress"`
	// Projects are those of the configuration that have a folder, in the order of the file.
	Projects         []ProjectFolder `json:"projects,omitempty"`
	RecoveryCount    int             `json:"recovery_count"`
	UnparseableCount int             `json:"unparseable_count"`
	UpdatedAt        time.Time       `json:"updated_at"`
	// TicketsUpdatedAt moves when the tickets changed; the page then reads them again.
	TicketsUpdatedAt *time.Time  `json:"tickets_updated_at,omitempty"`
	Pulls            *PullCounts `json:"pulls,omitempty"`
}

func emptySnapshot() Snapshot {
	return Snapshot{Sessions: []Live{}, NeedsYou: []notifier.Wait{}, Groups: []overview.Group{}, Progress: []Progress{}}
}

// feed holds the last snapshot and hands each change to the listeners.
type feed struct {
	mu        sync.Mutex
	snapshot  Snapshot
	said      string // the snapshot as last sent, without its time
	listeners map[chan []byte]struct{}
	// transcripts holds what is known of the conversations' files. Only Refresh uses it.
	transcripts map[string]transcript
}

// transcript is a conversation's file. Looking for it reads folders, so its path is kept.
type transcript struct {
	path   string
	at     time.Time // of its last change, as it was at tookAt
	tookAt time.Time
	// latest was read when the file was last changed at readOf.
	latest *chat.Glance
	// quota was read with it, of a Codex's file.
	quota  []harness.QuotaWindow
	readOf time.Time
	readAt time.Time
}

// latestEvery is how often the end of a conversation's file is read at most, while it grows.
const latestEvery = 3 * time.Second

// changedEvery is how often the time of a file's last change is taken at most. It is in the snapshot, so
// each new one is a message to every page. It is a little less than the second between two looks.
const changedEvery = 900 * time.Millisecond

func (f *feed) current() Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshot
}

func (f *feed) publish(snapshot Snapshot) {
	at := snapshot.UpdatedAt
	snapshot.UpdatedAt = time.Time{}
	said, err := json.Marshal(snapshot)
	snapshot.UpdatedAt = at
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshot = snapshot
	if err != nil || string(said) == f.said {
		return
	}
	f.said = string(said)
	message := derivedMessage(snapshot)
	for listener := range f.listeners {
		// Each message is all there is, so the newest takes the place of one that was not read yet. Only
		// this sends, with the lock held, so there is room then.
		select {
		case <-listener:
		default:
		}
		listener <- message
	}
}

func derivedMessage(snapshot Snapshot) []byte {
	message, err := json.Marshal(map[string]any{"type": "derived", "data": snapshot})
	if err != nil {
		log.Printf("api: snapshot: %v", err)
	}
	return message
}

// subscribe gives the current snapshot at once and then the newest whenever it changed. Who is slow misses
// those between.
func (f *feed) subscribe() (<-chan []byte, func()) {
	listener := make(chan []byte, 1)
	f.mu.Lock()
	defer f.mu.Unlock()
	listener <- derivedMessage(f.snapshot)
	if f.listeners == nil {
		f.listeners = map[chan []byte]struct{}{}
	}
	f.listeners[listener] = struct{}{}
	return listener, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.listeners[listener]; ok {
			delete(f.listeners, listener)
			close(listener)
		}
	}
}

// Refresh builds the snapshot anew and tells the listeners when it changed. unparseable is
// what the watcher could not read. One goroutine calls it at a time.
func (s *Server) Refresh(unparseable int) error {
	rows, view, err := s.view()
	if err != nil {
		return err
	}
	offered, err := s.cfg.Recovery.List(context.Background())
	if err != nil {
		return err
	}
	out := emptySnapshot()
	out.UnparseableCount, out.RecoveryCount, out.UpdatedAt = unparseable, len(offered), time.Now().UTC()
	out.Pulls = s.pullCounts()
	out.TicketsUpdatedAt = s.ticketsChanged()
	waits := s.needsYou(&out, view)
	paused := map[string]harness.Limit{}
	if s.cfg.Paused != nil {
		paused = s.cfg.Paused()
	}
	activity := s.activities()
	mail, err := s.waitingMail()
	if err != nil {
		return err
	}
	var members []overview.Member
	seen := map[string]transcript{}
	var live []store.Session
	var sessions []Session
	exited := map[string]bool{}
	for _, row := range rows {
		if row.State == store.StateDead {
			continue
		}
		session := s.toSession(row, view)
		live, sessions = append(live, row), append(sessions, session)
		exited[row.ID] = session.AgentExited
	}
	held, left, find := s.activitiesHeld(), s.leftRunning(), s.cfg.Tickets.Finder()
	for i, row := range live {
		under, helperOf := view.Above(row.ID, exited)
		one := Live{Session: sessions[i], HelperOf: helperOf, Under: under, Mail: mail[row.ID], Activity: activity[row.ID], ActivityHeld: held[row.ID], LeftRunning: left[row.ID], Project: s.projectOf(row.Cwd)}
		if p, ok := find(row.Cwd); ok {
			one.BoardProject = p.Name
		}
		if file := s.readTranscript(row); file.path != "" {
			seen[transcriptKey(row)] = file
			one.LastActivity, one.Latest = &file.at, file.latest
			if !one.AgentExited {
				one.Quota = file.quota
			}
		}
		if limit, ok := paused[row.ID]; ok {
			one.Paused = &limit
		}
		// Marking is the user's own reminder: any idle conversation in which something was written takes it.
		if one.Activity == watcher.Idle && !one.AgentExited && one.Paused == nil && row.ConversationID != "" && one.LastActivity != nil {
			one.SeenEndKey = notifier.UnreadKey(row.ConversationID)
		}
		out.Sessions = append(out.Sessions, one)
		member := overview.Member{ID: row.ID, Waits: waits[row.ID]}
		if one.LastActivity != nil {
			member.LastActivity = *one.LastActivity
		}
		members = append(members, member)
	}
	out.Groups = view.Groups(members)
	gatherProjects(out.Sessions, out.Groups)
	out.Projects = s.projectFolders()
	if out.Progress, err = s.progressOf(out, view); err != nil {
		return err
	}
	s.feed.transcripts = seen
	s.feed.publish(out)
	return nil
}

// ticketsChanged is when some tickets changed, nil where none did.
func (s *Server) ticketsChanged() *time.Time {
	if at := s.cfg.Tickets.Changed(); !at.IsZero() {
		return &at
	}
	return nil
}

// needsYou adds to the snapshot what waits for the user, and returns how many of each session's
// waits need an answer.
func (s *Server) needsYou(out *Snapshot, view *overview.View) map[string]int {
	waits := map[string]int{}
	for _, w := range s.cfg.Waits() {
		if w.LedgerID != "" {
			if w.Asks != marker.Message { // a group counts what needs an answer
				waits[w.LedgerID]++
			}
			w.GroupKey = view.GroupOf(w.LedgerID).Key
		}
		out.NeedsYou = append(out.NeedsYou, w)
	}
	return waits
}

func (s *Server) activitiesHeld() map[string]bool {
	if s.cfg.ActivityHeld == nil {
		return nil
	}
	return s.cfg.ActivityHeld()
}

func (s *Server) leftRunning() map[string]bool {
	if s.cfg.LeftRunning == nil {
		return nil
	}
	return s.cfg.LeftRunning()
}

func (s *Server) activities() map[string]watcher.Activity {
	if s.cfg.Activity == nil {
		return nil
	}
	return s.cfg.Activity()
}

func transcriptKey(row store.Session) string { return row.ID + "|" + row.ConversationID }

// readTranscript is what the session's file says now, without a path when there is none. Of a file
// that changed, only the end is read.
func (s *Server) readTranscript(row store.Session) transcript {
	file := s.feed.transcripts[transcriptKey(row)]
	if file.path == "" {
		path, err := s.cfg.Supervisor.TranscriptPath(row)
		if err != nil || path == "" {
			return transcript{}
		}
		file.path = path
	}
	info, err := os.Stat(file.path)
	if err != nil {
		return transcript{}
	}
	now := s.now()
	if at := info.ModTime().UTC(); !at.Equal(file.at) && now.Sub(file.tookAt) >= changedEvery {
		file.at, file.tookAt = at, now
	}
	if !file.at.Equal(file.readOf) && now.Sub(file.readAt) >= latestEvery {
		file.readOf, file.readAt = file.at, now
		// Without an answer, what was said before stands. An error is not logged: it comes back
		// with every change, and Chat says it to whoever opens the conversation.
		if latest, err := chat.ReadGlance(chat.File{Path: file.path, Format: harness.FormatOf(row.Harness)}); err == nil && latest != nil {
			file.latest = latest
		}
		if harness.FormatOf(row.Harness) == harness.TranscriptFormatCodex {
			if quota, err := harness.ReadQuota(file.path); err == nil && quota != nil {
				file.quota = quota
			}
		}
	}
	return file
}

func (s *Server) derived(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.feed.current())
}
