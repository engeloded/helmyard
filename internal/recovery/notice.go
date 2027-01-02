package recovery

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/engeloded/sessionbay/internal/store"
)

// maxNamed keeps the notice short. It is passed as one argument of the agent's program.
const maxNamed = 50

const (
	noticeStart = "The host rebooted and this session was reopened. Everything it had running has ended."

	// DefaultPrompt is what the agent is asked to do where the configuration says nothing else.
	DefaultPrompt = "Check what was finished, start again only what is missing, and go on. If you were waiting for an answer from the user, repeat the question and wait."
	// MaxPrompt is how many characters a configured prompt has at most.
	MaxPrompt = 2000
)

// notice is what a session is told that is to go on by itself. It begins with what happened, so
// that no configured prompt can be read as a command of the agent's program.
func (r *Recovery) notice(ctx context.Context, item store.BootRecovery) (string, error) {
	ended, err := r.endedHelpers(ctx, item)
	if err != nil {
		return "", err
	}
	if len(ended) == 0 {
		return noticeStart + " " + r.cfg.Prompt, nil
	}
	var b strings.Builder
	b.WriteString(noticeStart + " These helper sessions ended too and were not reopened:\n")
	for _, row := range ended[:min(len(ended), maxNamed)] {
		ticket := row.TicketKey
		if ticket == store.NoTicket {
			ticket = ""
		}
		fmt.Fprintf(&b, "- %q (session %s)\n", cmp.Or(row.Label, ticket, row.Agent), row.ID)
	}
	if more := len(ended) - maxNamed; more > 0 {
		fmt.Fprintf(&b, "- and %d more\n", more)
	}
	b.WriteString(r.cfg.Prompt)
	return b.String(), nil
}

// endedHelpers lists the helpers below the session that the same reboot closed and that do
// not come back by themselves. One that does looks after its own helpers.
func (r *Recovery) endedHelpers(ctx context.Context, top store.BootRecovery) ([]store.Session, error) {
	items, err := r.cfg.Store.BootRecoveries(ctx)
	if err != nil {
		return nil, err
	}
	below := map[string][]store.Session{}
	for _, item := range items {
		comesBack := item.Follows == "" && (item.State == store.RecoveryWaiting || item.State == store.RecoveryBack)
		if item.BootID != top.BootID || comesBack {
			continue
		}
		row, err := r.cfg.Store.GetSession(item.SessionID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if row.State == store.StateDead { // else the user opened it meanwhile
			below[row.ParentSessionID] = append(below[row.ParentSessionID], row)
		}
	}
	var out []store.Session
	seen := map[string]bool{top.SessionID: true}
	for queue := []string{top.SessionID}; len(queue) > 0; queue = queue[1:] {
		for _, row := range below[queue[0]] {
			if !seen[row.ID] {
				seen[row.ID] = true
				out, queue = append(out, row), append(queue, row.ID)
			}
		}
	}
	return out, nil
}
