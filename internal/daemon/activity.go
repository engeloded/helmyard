package daemon

import (
	"maps"
	"os"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// holdActivity is how long a session keeps how it stood when nothing tells how it stands now: the
// ledger is behind right after /clear, and what an agent says of itself and what its hooks mark are
// written at slightly different moments.
const holdActivity = 15 * time.Second

// standing is what is known of one session.
type standing struct {
	row        store.Session
	ended      bool             // its agent
	asked      bool             // a question, a dialog or a plan is open
	paused     bool             // by a usage limit
	finished   bool             // the end of a turn waits
	seen       bool             // and the user has seen it
	background bool             // a subagent or a command of it runs
	agent      watcher.Activity // what the agent says of itself, "" when it does not tell
}

// activityOf says how a session stands. What is higher up counts.
func activityOf(in standing) watcher.Activity {
	switch {
	case in.row.State != store.StateRunning || in.row.Harness.IsShell() || in.ended:
		return ""
	case in.asked:
		return watcher.NeedsYou
	case in.paused:
		return watcher.Idle
	case in.background:
		return watcher.Working
	case in.finished && in.seen:
		return watcher.Idle
	case in.finished:
		return watcher.Finished
	default:
		return in.agent
	}
}

// asksAgent says whether to ask the agent: when nothing above what it says settles how the session
// stands, or to know whether a turn of it runs beside what it left running.
func asksAgent(in standing) bool {
	return activityOf(in) == "" || in.background && !in.asked && !in.paused
}

// claudeSays is what a Claude process says of a session without an open ask, "" when it does not
// tell. That it asks something is no more than that: without an ask there is no card to answer.
func claudeSays(p harness.ClaudeProcess) watcher.Activity {
	switch p.Status {
	case "busy", "shell": // "shell" is a turn that is over, with a command that runs on
		return watcher.Working
	case "idle":
		return watcher.Idle
	case "waiting":
		if p.Wait() == harness.ClaudeWaitMenu {
			return watcher.Idle
		}
	}
	return ""
}

// pathEvery is how often it is looked at most in which file a Codex conversation goes on. It is a little less
// than the second between two looks.
const pathEvery = 900 * time.Millisecond

type codexFile struct {
	path     string
	lookedAt time.Time // for the path
	failed   bool      // it could not be looked for
	size     int64
	at       time.Time
	runs     bool
	began    time.Time
	known    bool
}

// activities says how each session stands, by what its agent writes down. It only reads.
type activities struct {
	configDir  func(store.Session) string
	transcript func(store.Session) (string, error)
	claudeNow  func(dir string) map[string]harness.ClaudeProcess
	codexTurn  func(path string) (runs bool, began time.Time, known bool)

	codex map[string]codexFile // by session and conversation
	held  map[string]time.Time // since when nothing told of the session

	mu      sync.Mutex
	last    map[string]watcher.Activity // never changed once it is here
	carried map[string]bool             // never changed once it is here
	left    map[string]bool             // never changed once it is here
}

// leftNow are the sessions of now that work only by what they left running: no turn of theirs runs.
func (a *activities) leftNow() map[string]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.left
}

// heldNow are the sessions of now whose standing is the one of before, as nothing tells it.
func (a *activities) heldNow() map[string]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.carried
}

func newActivities(configDir func(store.Session) string, transcript func(store.Session) (string, error)) *activities {
	return &activities{configDir: configDir, transcript: transcript, claudeNow: harness.ClaudeNow, codexTurn: chat.CodexTurn}
}

// now is how the sessions stand, by their id. The map is not to be changed.
func (a *activities) now() map[string]watcher.Activity {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.last
}

// look says how each session stands and takes what the user has seen out of the snapshot. rows and
// runs belong together.
func (a *activities) look(rows []store.Session, runs []store.Run, snap watcher.Snapshot, seen map[string]store.SeenTurn) watcher.Snapshot {
	byID := make(map[string]store.Session, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	asked, finished, unseen, hidden, open := finishedTurns(snap.Asks, byID, seen)
	snap.Asks = open
	now := map[string]watcher.Activity{}
	codex := map[string]codexFile{}
	held := map[string]time.Time{}
	carried, left := map[string]bool{}, map[string]bool{}
	claude := map[string]map[string]harness.ClaudeProcess{} // by config directory
	last := a.now()
	for i, row := range rows {
		in := standing{row: row, ended: snap.Ended[row.ID], asked: asked[row.ID], finished: finished[row.ID],
			seen: !unseen[row.ID]}
		_, in.background = snap.Background[row.ID]
		_, in.paused = snap.Paused[row.ID]
		status := ""
		if asksAgent(in) && row.State == store.StateRunning && !row.Harness.IsShell() && !in.ended {
			// After a panic it does not tell.
			_ = guard.Do("looking at how a session stands", func() error {
				if row.Harness == store.HarnessCodex {
					in.agent = a.codexSays(row, runs[i], snap.At, codex)
				} else if row.ConversationID != "" {
					dir := a.configDir(row)
					if _, ok := claude[dir]; !ok {
						claude[dir] = a.claudeNow(dir)
					}
					status = claude[dir][row.ConversationID].Status
					in.agent = claudeSays(claude[dir][row.ConversationID])
				}
				return nil
			})
			if in.agent == "" && !in.background {
				since, ok := a.held[row.ID]
				if !ok {
					since = snap.At
				}
				held[row.ID] = since
				if snap.At.Sub(since) < holdActivity {
					previous, was := last[row.ID]
					switch {
					case !was || previous == watcher.NeedsYou:
						previous = watcher.Working
					case previous == watcher.Finished: // of a mark: nothing else of it waits
						previous = watcher.Idle
					}
					in.agent = previous
					carried[row.ID] = true
				}
			}
		}
		activity := activityOf(in)
		left[row.ID] = activity == watcher.Working && (status == "shell" || in.agent == watcher.Idle)
		if was := seen[row.ID]; activity == watcher.Idle && !in.paused && was.Unread && was.ConversationID == row.ConversationID {
			activity = watcher.Finished
			snap.Asks = append(snap.Asks, marked(row, was, hidden[row.ID]))
		}
		if activity != "" {
			now[row.ID] = activity
		}
	}
	a.codex, a.held = codex, held
	a.mu.Lock()
	defer a.mu.Unlock()
	a.carried, a.left = carried, left
	if !maps.Equal(a.last, now) {
		a.last = now
	}
	return snap
}

// finishedTurns hides the completions that the user has seen, and those that were interrupted. hidden are
// these, by session.
func finishedTurns(asks []watcher.Ask, byID map[string]store.Session, seen map[string]store.SeenTurn) (
	asked, finished, unseen map[string]bool, hidden map[string]watcher.Ask, open []watcher.Ask,
) {
	asked, finished, unseen = map[string]bool{}, map[string]bool{}, map[string]bool{}
	hidden = map[string]watcher.Ask{}
	open = make([]watcher.Ask, 0, len(asks))
	for _, ask := range asks {
		if ask.SessionID == "" || ask.Asks != marker.Message {
			if ask.SessionID != "" {
				asked[ask.SessionID] = true
			}
			open = append(open, ask)
			continue
		}
		finished[ask.SessionID] = true
		was, ok := seen[ask.SessionID]
		sameConversation := ok && was.ConversationID == byID[ask.SessionID].ConversationID && was.ConversationID == ask.Conversation
		if ask.Stopped || sameConversation && !ask.TurnEnd.After(was.TurnEndedAt) {
			hidden[ask.SessionID] = ask
			continue
		}
		unseen[ask.SessionID] = true
		open = append(open, ask)
	}
	return asked, finished, unseen, hidden, open
}

// marked is what waits of a session that the user marked unread. last is its finished turn that is hidden,
// if there is one: it waits since that turn, and what the agent said then is said again, unless it was
// interrupted. ID and TurnEnd are of the mark, so that a second mark is a wait of its own.
func marked(row store.Session, was store.SeenTurn, last watcher.Ask) watcher.Ask {
	ask := watcher.Ask{SessionID: row.ID, Conversation: row.ConversationID, Cwd: row.Cwd, Asks: marker.Message,
		ID: was.TurnEndedAt.UTC().Format(time.RFC3339Nano), Since: was.TurnEndedAt, TurnEnd: was.TurnEndedAt, ReadAgain: true}
	if last.Conversation == row.ConversationID {
		if !last.TurnEnd.IsZero() {
			ask.Since = last.TurnEnd
		}
		if !last.Stopped {
			ask.Prompt = last.Prompt
		}
	}
	return ask
}

// codexPath is the file that a conversation goes on in, which was this one. To find one means to look through
// the folders of all days, but it only ever goes on in a later one.
func (a *activities) codexPath(row store.Session, was string) (string, error) {
	if _, err := os.Stat(was); was != "" && err == nil {
		if back, err := harness.CodexWentBack(was); err == nil && !back {
			return was, nil
		}
	}
	return a.transcript(row)
}

// codexSays reads whether a turn runs from the rollout, again only when it changed, and keeps it in
// next.
func (a *activities) codexSays(row store.Session, run store.Run, now time.Time, next map[string]codexFile) watcher.Activity {
	if row.ConversationID == "" {
		return watcher.Idle
	}
	key := row.ID + "|" + row.ConversationID
	file := a.codex[key]
	if now.Sub(file.lookedAt) >= pathEvery {
		path, err := a.codexPath(row, file.path)
		if err == nil && path != file.path {
			file = codexFile{path: path}
		}
		file.lookedAt, file.failed = now, err != nil
	}
	next[key] = file // also that there is none
	if file.failed {
		return ""
	}
	if file.path == "" {
		return watcher.Idle // no turn was written yet
	}
	info, err := os.Stat(file.path)
	if err != nil {
		return ""
	}
	if file.size != info.Size() || !file.at.Equal(info.ModTime()) {
		file.size, file.at = info.Size(), info.ModTime()
		file.runs, file.began, file.known = a.codexTurn(file.path)
	}
	next[key] = file
	switch {
	case !file.known:
		return ""
	case file.runs && !file.began.Before(run.StartedAt):
		return watcher.Working
	default: // one that began before this run was killed in it
		return watcher.Idle
	}
}
