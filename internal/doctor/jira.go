package doctor

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// keyDigits is how long the numbers of the keys are that the pattern is tried with.
const keyDigits = 7

// jira has the daemon try the login, lists the ticket types and names the actions that can
// never match.
func (r *run) jira(ctx context.Context) {
	var state JiraState
	if err := r.call(ctx, http.MethodPost, "/api/diagnostics/jira", nil, &state); err != nil {
		r.add(Check{Area: "jira", Level: Fail, Message: err.Error()})
		return
	}
	switch {
	case state.Mode != config.TasksJira:
		r.add(Check{Area: "jira", Level: OK, Message: "tasks are off"})
	case state.Problem != "":
		r.add(Check{"jira", Fail, state.Problem, "check tasks.email and tasks.token in the configuration, then " + r.o.Host.restart()})
		return
	default:
		r.add(Check{Area: "jira", Level: OK, Message: "logged in; ticket types: " + strings.Join(state.Types, ", ")})
	}
	if r.o.Config != nil {
		r.add(neverMatch(r.o.Config, &state)...)
	}
}

// tickets has the daemon ask the source for its boards, as the page does.
func (r *run) tickets(ctx context.Context) {
	var told struct {
		Source tracker.About   `json:"source"`
		Boards []tracker.Board `json:"boards"`
	}
	if err := r.call(ctx, http.MethodGet, "/api/tasks", nil, &told); err != nil {
		r.add(Check{Area: "tickets", Level: Fail, Message: err.Error()})
		return
	}
	names := []string{}
	for _, b := range told.Boards {
		if b.Problem != "" {
			r.add(Check{Area: "tickets", Level: Warn, Message: b.Name + ": " + b.Problem})
			continue
		}
		names = append(names, b.Name)
	}
	r.add(Check{Area: "tickets", Level: OK, Message: told.Source.Name + "; boards: " + cmp.Or(strings.Join(names, ", "), "none")})
	r.add(neverMatch(r.o.Config, nil)...)
}

// neverMatch names the parts of actions that no ticket can meet. A label cannot be judged
// while tasks are on. state is nil when only tasks off can be judged.
func neverMatch(cfg *config.Config, state *JiraState) []Check {
	var out []Check
	for _, action := range cfg.Actions {
		var dead, odd []string
		judge := func(what string, values []string, known func(string) bool) {
			unknown := slices.DeleteFunc(slices.Clone(values), known)
			if len(unknown) == 0 {
				return
			}
			said := what + " " + strings.Join(unknown, ", ")
			if len(unknown) == len(values) {
				dead = append(dead, said)
			} else {
				odd = append(odd, said)
			}
		}
		among := func(names []string) func(string) bool {
			return func(v string) bool {
				return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, v) })
			}
		}
		switch {
		case cfg.Tasks.Mode == config.TasksOff:
			for what, values := range map[string][]string{"type": action.For.Type, "status": action.For.Status, "label": action.For.Label} {
				if len(values) > 0 {
					dead = append(dead, what+" (tasks are off, so no ticket has one)")
				}
			}
			slices.Sort(dead)
		case state != nil:
			judge("the site has no type", action.For.Type, among(state.Types))
			judge("the site has no status", action.For.Status, among(state.Statuses))
		}
		if cfg.Tasks.Mode != config.TasksBuiltin { // there it can also be a project's name
			judge("ticket_pattern matches no key of project", action.For.Project, func(project string) bool { return matchesKeys(cfg, project) })
		}
		area := "action " + action.Name
		switch {
		case len(dead) > 0:
			out = append(out, Check{area, Warn, "can never match: " + strings.Join(append(dead, odd...), "; "), "change actions." + action.Name + ".for"})
		case len(odd) > 0:
			out = append(out, Check{area, Warn, strings.Join(odd, "; "), "change actions." + action.Name + ".for"})
		}
	}
	return out
}

// matchesKeys reports that the pattern takes some key of the project.
func matchesKeys(cfg *config.Config, project string) bool {
	if cfg.TicketPattern == nil {
		return false
	}
	for digits := 1; digits <= keyDigits; digits++ {
		number, _ := strconv.Atoi("1234567"[:digits])
		for _, key := range []string{strings.ToUpper(project) + "-" + strconv.Itoa(number), project + "#" + strconv.Itoa(number)} {
			if cfg.TicketPattern.FindString(key) == key {
				return true
			}
		}
	}
	return false
}
