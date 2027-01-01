package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	doctorPrompt = "Reply with the word ready. Do nothing else."
	cleanupTime  = 45 * time.Second
	notAsked     = "runs another conversation than the one asked for: the program does not pass --session-id through"
)

// Timing bounds one agent's run. A zero value is the usual one.
type Timing struct {
	// Poll is how often the daemon is asked.
	Poll time.Duration
	// Show is how long to wait for an answer before the agent's screen is shown.
	Show time.Duration
	// Limit is the most an agent gets to answer.
	Limit time.Duration
	// Alive is how long a resumed agent has to stay.
	Alive time.Duration
}

func (t Timing) filled() Timing {
	fill := func(d *time.Duration, usual time.Duration) {
		if *d == 0 {
			*d = usual
		}
	}
	fill(&t.Poll, 500*time.Millisecond)
	fill(&t.Show, 15*time.Second)
	fill(&t.Limit, 2*time.Minute)
	fill(&t.Alive, 6*time.Second) // recovery's own rule is 5
	return t
}

type session struct {
	ID          string      `json:"id"`
	SessionID   string      `json:"session_id"`
	State       store.State `json:"state"`
	AgentExited bool        `json:"agent_exited"`
}

func (s session) ended() bool { return s.AgentExited || s.State == store.StateDead }

type sessionAnswer struct {
	Session       session `json:"session"`
	AttachCommand string  `json:"attach_command"`
}

func sessionPath(id, more string) string { return "/api/sessions/" + url.PathEscape(id) + more }

// unusedDefault says that the default agent cannot be started, so that another one is chosen.
func (r *run) unusedDefault(name string) {
	if name != "" {
		r.add(Check{"default agent", Warn, "the default agent " + name + " cannot be used", "see the check of agent " + name})
	}
}

// versions names the version of each agent's program, and warns of one that is newer than those
// that SessionBay was tested with. Such a one starts as any other does.
func (r *run) versions(all []AgentVersion) {
	for _, v := range all {
		if r.o.Agent != "" && !slices.Contains(v.Agents, r.o.Agent) {
			continue
		}
		area := "version of " + string(v.Harness)
		if !v.Newer {
			r.add(Check{Area: area, Level: OK, Message: v.Program + " is " + v.Version + ", last tested " + v.Tested})
			continue
		}
		r.add(Check{area, Warn, v.Program + " is " + v.Version + ", newer than " + v.Tested + ", the last tested with this SessionBay: Chat may misread it",
			"look for a newer SessionBay with sessionbay update; Terminal works as before"})
	}
}

// agents reports each configured agent and, when allowed, runs it once and resumes it.
func (r *run) agents(ctx context.Context, all []AgentState) {
	if r.o.Agent != "" {
		all = slices.DeleteFunc(slices.Clone(all), func(a AgentState) bool { return a.Name != r.o.Agent })
		if len(all) == 0 {
			r.add(Check{"agent " + r.o.Agent, Fail, "the daemon knows no such agent", "name one of the configuration's agents"})
			return
		}
	}
	var ready []AgentState
	other := slices.ContainsFunc(all, func(a AgentState) bool { return a.ProgramError == "" && !a.Pending })
	for _, a := range all {
		area := "agent " + a.Name
		switch {
		case a.Pending:
			r.add(Check{area, Warn, "the daemon has not loaded it yet", "restart SessionBay to use it"})
		case a.ProgramError != "" && other && r.o.Config != nil && !r.o.Config.Names(a.Name):
			r.add(Check{Area: area, Level: OK, Message: "not installed, and not needed: another agent is found"})
		case a.ProgramError != "":
			r.add(Check{area, Fail, a.ProgramError, "install it, or set its command to the program's full path"})
		case a.KeyError != "":
			r.add(Check{area, Fail, "its key cannot be read: " + a.KeyError, "set api_key so that the daemon can read it"})
		default:
			ready = append(ready, a)
		}
	}
	allowed, why := r.allowed(ctx, len(ready))
	for _, a := range ready {
		switch {
		case !allowed:
			r.add(Check{"agent " + a.Name, Warn, "found, but not run: " + why, "sessionbay doctor --yes"})
		case ctx.Err() != nil:
			r.add(Check{Area: "agent " + a.Name, Level: Fail, Message: "interrupted"})
		default:
			r.add(r.try(ctx, a.Name))
		}
	}
}

func (r *run) allowed(ctx context.Context, n int) (bool, string) {
	switch {
	case n == 0:
		return false, ""
	case r.o.NoAgents:
		return false, "--no-agents"
	}
	r.say("Each of %d agents is now started and resumed once, in this folder. That uses a few tokens per agent.", n)
	if r.o.Confirm == nil {
		return false, "nobody was asked"
	}
	yes, err := r.o.Confirm(ctx)
	switch {
	case err != nil:
		return false, err.Error()
	case !yes:
		return false, "declined"
	}
	return true, ""
}

// try launches the agent, waits for its answer, stops it and resumes it. Whatever happens,
// its session is stopped and deleted.
func (r *run) try(ctx context.Context, name string) (check Check) {
	t := r.o.Timing.filled()
	fail := func(format string, args ...any) Check {
		message := fmt.Sprintf(format, args...)
		if ctx.Err() != nil {
			message = "interrupted"
		}
		return Check{"agent " + name, Fail, message, "sessionbay doctor --agent " + name + " after mending it"}
	}
	r.say("agent %s: starting it", name)
	// Not cut off by Ctrl-C: the id of what was started is needed to remove it.
	var started sessionAnswer
	raw, err := r.o.API.Do(context.WithoutCancel(ctx), http.MethodPost, "/api/sessions", map[string]string{
		"agent": name, "label": "doctor", "recovery": "off", "permission_mode": "ask", "cwd": r.o.Cwd, "prompt": doctorPrompt,
	})
	if err == nil {
		err = json.Unmarshal(raw, &started)
	}
	if err != nil {
		var refused *client.Refusal
		if errors.As(err, &refused) && refused.SessionID != "" {
			r.remove(ctx, refused.SessionID)
		}
		return fail("cannot be started: %v", err)
	}
	id := started.Session.ID
	defer r.remove(ctx, id)

	conversation, problem := r.awaitAnswer(ctx, t, started)
	if problem != "" {
		return fail("%s", problem)
	}
	// The answer can be of another conversation that the daemon learned of only after it told the
	// id. It looks once more before it stops the session, so what it says then counts.
	stopped, err := r.stop(ctx, id)
	switch {
	case err != nil:
		return fail("cannot be stopped: %v", err)
	case started.Session.SessionID != "" && stopped.SessionID != conversation:
		return fail(notAsked)
	}
	conversation = stopped.SessionID
	if err := r.call(ctx, http.MethodPost, sessionPath(id, "/resume"), nil, nil); err != nil {
		return fail("cannot be resumed: %v", err)
	}
	const dropped = "resumed in another conversation: the program does not pass --resume through"
	for since := time.Now(); time.Since(since) < t.Alive; {
		var got sessionAnswer
		if err := r.pause(ctx, t.Poll); err != nil {
			return fail("interrupted")
		}
		if err := r.call(ctx, http.MethodGet, sessionPath(id, ""), nil, &got); err != nil {
			return fail("%v", err)
		}
		if got.Session.SessionID != conversation {
			return fail(dropped)
		}
		if got.Session.ended() {
			r.screen(ctx, id)
			return fail("the resumed agent ended at once")
		}
	}
	// The daemon looks for the conversation once more before it stops the session.
	after, err := r.stop(ctx, id)
	switch {
	case err != nil:
		return fail("cannot be stopped: %v", err)
	case after.SessionID != conversation:
		return fail(dropped)
	}
	return Check{Area: "agent " + name, Level: OK, Message: "answered and was resumed in the same conversation"}
}

// awaitAnswer waits until the conversation is known and its file has an answer. It never
// answers what an agent asks: it shows it and waits.
func (r *run) awaitAnswer(ctx context.Context, t Timing, started sessionAnswer) (conversation, problem string) {
	id, chosen := started.Session.ID, started.Session.SessionID // none for a Codex agent
	var got sessionAnswer
	var file Transcript
	shown := false
	for since := time.Now(); ; {
		if err := r.call(ctx, http.MethodGet, sessionPath(id, ""), nil, &got); err != nil {
			return "", err.Error()
		}
		if chosen != "" && got.Session.SessionID != chosen {
			return "", notAsked
		}
		if err := r.call(ctx, http.MethodGet, sessionPath(id, "/transcript"), nil, &file); err != nil {
			return "", err.Error()
		}
		switch {
		case got.Session.SessionID != "" && file.Answered:
			return got.Session.SessionID, ""
		case got.Session.ended():
			r.screen(ctx, id)
			return "", "ended before it answered"
		}
		if !shown && time.Since(since) >= t.Show {
			shown = true
			r.screen(ctx, id)
			r.say("No answer yet. If it asks for trust or a login, answer it in another terminal; doctor waits.\n  %s", started.AttachCommand)
		}
		if time.Since(since) >= t.Limit {
			break
		}
		if err := r.pause(ctx, t.Poll); err != nil {
			return "", "interrupted"
		}
	}
	// Stopping makes the daemon look for the conversation, which can be another one.
	if after, err := r.stop(ctx, id); err == nil && chosen != "" && after.SessionID != chosen {
		return "", notAsked
	}
	why := "its session file has no answer"
	switch {
	case got.Session.SessionID == "":
		why = "no conversation id is known"
	case !file.Found:
		why = "its session file was not found"
	}
	return "", fmt.Sprintf("no answer within %s and %s; it may wait for trust or a login", t.Limit, why)
}

func (r *run) pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// screen shows the end of what the agent's terminal shows, if it has one. The daemon took out
// what looks like a key: only it knows the agent's own.
func (r *run) screen(ctx context.Context, id string) {
	var got ScreenText
	if r.call(ctx, http.MethodGet, sessionPath(id, "/screen"), nil, &got) != nil {
		return
	}
	for _, line := range got.Lines {
		r.say("  | %s", line)
	}
}

// stop ends the session and returns it as it is then.
func (r *run) stop(ctx context.Context, id string) (session, error) {
	var got struct {
		sessionAnswer
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
	}
	err := r.call(ctx, http.MethodPost, sessionPath(id, "/kill"), nil, &got)
	if err == nil && got.Outcome != "completed" {
		err = fmt.Errorf("it is still stopping: %s", got.Reason)
	}
	return got.Session, err
}

// remove stops the session and takes it out of the ledger, also after Ctrl-C.
func (r *run) remove(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTime)
	defer cancel()
	var err error
	for {
		_, _ = r.stop(ctx, id) // the delete says what is wrong
		if err = r.call(ctx, http.MethodDelete, sessionPath(id, ""), nil, nil); err == nil {
			return
		}
		if r.pause(ctx, time.Second) != nil {
			break
		}
	}
	r.add(Check{"cleanup", Warn, "the session " + id + " of the check is left: " + err.Error(), "sessionbay stop " + id})
}
