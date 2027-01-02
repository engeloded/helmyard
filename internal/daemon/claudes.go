package daemon

import (
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// claudes is what the Claude processes say of themselves, read once in a look for each config directory.
type claudes struct {
	configDir func(store.Session) string
	read      func(dir string) map[string]harness.ClaudeProcess

	dirs map[string]string // by session
	said map[string]map[string]harness.ClaudeProcess
	// there are the conversations that a process was in at the last look, by session.
	there map[string]string
}

// begin starts a look at these sessions.
func (c *claudes) begin(rows []store.Session) {
	c.dirs, c.said = map[string]string{}, map[string]map[string]harness.ClaudeProcess{}
	for _, row := range rows {
		if row.Harness == store.HarnessClaude {
			c.dirs[row.ID] = c.configDir(row)
		}
	}
}

func (c *claudes) in(dir string) map[string]harness.ClaudeProcess {
	said, ok := c.said[dir]
	if !ok {
		said = c.read(dir)
		c.said[dir] = said
	}
	return said
}

// of is the process that is in a session's conversation, zero when there is none.
func (c *claudes) of(sessionID, conversation string) harness.ClaudeProcess {
	dir, ok := c.dirs[sessionID]
	if !ok {
		return harness.ClaudeProcess{}
	}
	return c.in(dir)[conversation]
}

// left reports that a session's Claude has gone out of its conversation since the last look: the user
// went to another one with /clear or /resume, or it has ended.
func (c *claudes) left(rows []store.Session) bool {
	now, left := map[string]string{}, false
	for _, row := range rows {
		if row.State != store.StateRunning || row.ConversationID == "" {
			continue
		}
		if c.of(row.ID, row.ConversationID).PID != 0 {
			now[row.ID] = row.ConversationID
		} else if c.there[row.ID] == row.ConversationID {
			left = true
		}
	}
	c.there = now
	return left
}
