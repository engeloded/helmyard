package daemon

import (
	"context"
	"errors"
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

var errLookBroke = errors.New("the look for what it has running broke")

// leftLook is what was last found running in a session.
type leftLook struct {
	conversation string
	left         supervisor.Left
	asked, told  time.Time // when it was looked for, and when that last worked
	commands     bool      // whether commands were looked for
	err          error
}

// background says which sessions have a live subagent or command. Only the watcher's goroutine uses it.
type background struct {
	look   func(context.Context, store.Session, bool) (supervisor.Left, error)
	claude func(sessionID, conversation string) harness.ClaudeProcess
	now    func() time.Time

	ctx  context.Context // of the look under way
	rows map[string]store.Session
	last map[string]leftLook
}

func newBackground(look func(context.Context, store.Session, bool) (supervisor.Left, error),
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
func (b *background) of(session watcher.Session) (since time.Time, running bool, err error) {
	row, ok := b.rows[session.ID]
	if !ok || row.State != store.StateRunning || row.Harness.IsShell() {
		return time.Time{}, false, nil
	}
	var claude harness.ClaudeProcess
	if row.Harness == store.HarnessClaude {
		claude = b.claude(row.ID, session.Conversation)
	}
	// A busy Claude shows as running whatever its commands do, and on macOS each look for them costs an lsof.
	left, err := b.left(row, claude.Status != "busy")
	// The end of a subagent can stay unrecorded. A Claude says that it is busy while one works.
	subagent := left.Subagent && claude.Status != "idle"
	switch {
	case subagent:
		return time.Time{}, true, nil
	case !left.Command && claude.Status != "shell":
		return time.Time{}, false, err
	case claude.Status == "idle" || claude.Status == "shell":
		return claude.StatusSince(), true, nil
	case claude.Status != "": // it works itself, or asks
		return time.Time{}, true, nil
	default:
		return left.Since, true, nil
	}
}

// left is what the session has running, looked for at most every leftEvery. The error says that
// nobody knows: no look has worked for leftStands.
func (b *background) left(row store.Session, commands bool) (supervisor.Left, error) {
	now := b.now()
	was := b.last[row.ID]
	if was.conversation != row.ConversationID {
		was = leftLook{conversation: row.ConversationID}
	}
	if now.Sub(was.asked) >= leftEvery || was.commands != commands {
		was.asked, was.commands = now, commands
		// A look that panics leaves this.
		failed := was.err
		was.err = errLookBroke
		b.last[row.ID] = was
		left, err := b.look(b.ctx, row, commands)
		if err == nil {
			was.left, was.told = left, now
		} else if failed == nil {
			log.Printf("session %s: what it has running: %v", row.ID, err)
		}
		was.err = err
		b.last[row.ID] = was
	}
	if was.err != nil && now.Sub(was.told) >= leftStands {
		return supervisor.Left{}, was.err
	}
	return was.left, nil
}
