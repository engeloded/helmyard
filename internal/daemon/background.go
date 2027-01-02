package daemon

import (
	"context"
	"log"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/watcher"
)

const (
	// leftEvery is how often it is looked at most what a session has running. It is a little less than
	// the second between two looks.
	leftEvery = 900 * time.Millisecond
	// leftStands is how long the last answer stands while there is no new one.
	leftStands = 5 * time.Second
)

// leftLook is what was last found running in a session.
type leftLook struct {
	conversation string
	left         supervisor.Left
	asked, told  time.Time // when it was looked for, and when that last worked
	failed       bool
}

// background says which sessions have a live subagent or command. Only the watcher's goroutine uses it.
type background struct {
	look   func(context.Context, store.Session) (supervisor.Left, error)
	claude func(sessionID, conversation string) harness.ClaudeProcess
	now    func() time.Time

	ctx  context.Context // of the look under way
	rows map[string]store.Session
	last map[string]leftLook
}

func newBackground(look func(context.Context, store.Session) (supervisor.Left, error),
	claude func(sessionID, conversation string) harness.ClaudeProcess,
) *background {
	return &background{look: look, claude: claude, now: time.Now, last: map[string]leftLook{}}
}

// begin starts a look at these sessions.
func (b *background) begin(ctx context.Context, rows []store.Session) {
	b.ctx, b.rows = ctx, make(map[string]store.Session, len(rows))
	last := make(map[string]leftLook, len(rows))
	for _, row := range rows {
		b.rows[row.ID] = row
		if was, ok := b.last[row.ID]; ok {
			last[row.ID] = was
		}
	}
	b.last = last
}

// of is watcher.Config.Background.
func (b *background) of(session watcher.Session) (since time.Time, running bool) {
	row, ok := b.rows[session.ID]
	if !ok || row.State != store.StateRunning || row.Harness.IsShell() {
		return time.Time{}, false
	}
	left := b.left(row)
	var claude harness.ClaudeProcess
	if row.Harness == store.HarnessClaude {
		claude = b.claude(row.ID, session.Conversation)
	}
	switch {
	case left.Subagent:
		return time.Time{}, true
	case !left.Command && claude.Status != "shell":
		return time.Time{}, false
	case claude.Status == "idle" || claude.Status == "shell":
		return claude.StatusSince(), true
	case claude.Status != "": // it works itself, or asks
		return time.Time{}, true
	default:
		return left.Since, true
	}
}

// left is what the session has running, looked for at most every leftEvery.
func (b *background) left(row store.Session) supervisor.Left {
	now := b.now()
	was := b.last[row.ID]
	if was.conversation != row.ConversationID {
		was = leftLook{conversation: row.ConversationID}
	}
	if now.Sub(was.asked) < leftEvery {
		return was.left
	}
	was.asked = now
	left, err := b.look(b.ctx, row)
	if err == nil {
		was.left, was.told, was.failed = left, now, false
	} else {
		if !was.failed {
			log.Printf("session %s: what it has running: %v", row.ID, err)
		}
		was.failed = true
		if now.Sub(was.told) >= leftStands {
			was.left = supervisor.Left{}
		}
	}
	b.last[row.ID] = was
	return was.left
}
