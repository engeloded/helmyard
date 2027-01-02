package daemon

import (
	"context"
	"log"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// leftEvery is how often it is looked at most what a session has running. It is a little less than
// the second between two looks.
const leftEvery = 900 * time.Millisecond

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
	var claude harness.ClaudeProcess
	if row.Harness == store.HarnessClaude {
		claude = b.claude(row.ID, session.Conversation)
	}
	if claude.Busy() { // that settles it, and on macOS each look costs an lsof
		return time.Time{}, true
	}
	left := b.left(row)
	switch {
	case left.Subagent && claude.Status != "idle": // the end of one can stay unrecorded, but Claude is busy while one works
		return time.Time{}, true
	case claude.Status == "shell" || left.Command && claude.Status == "idle":
		return claude.StatusSince(), true
	case !left.Command:
		return time.Time{}, false
	case claude.Status != "": // it asks
		return time.Time{}, true
	default:
		return left.Since, true
	}
}

// left is what the session has running, looked for at most every leftEvery. When a look fails, what was
// found before stands for holdActivity. After that only what the look did find counts.
func (b *background) left(row store.Session) supervisor.Left {
	now, was := b.now(), b.last[row.ID]
	if was.conversation != row.ConversationID {
		was = leftLook{conversation: row.ConversationID}
	}
	if now.Sub(was.asked) < leftEvery {
		return was.left
	}
	var left supervisor.Left
	err := guard.Do("looking for what a session has running", func() (err error) { left, err = b.look(b.ctx, row); return err })
	switch {
	case err == nil:
		was.left, was.told = left, now
	case now.Sub(was.told) >= holdActivity:
		was.left = left
	case left.Subagent:
		was.left.Subagent = true
	}
	if err != nil && !was.failed {
		log.Printf("session %s: what it has running: %v", row.ID, err)
	}
	was.asked, was.failed = now, err != nil
	b.last[row.ID] = was
	return was.left
}
