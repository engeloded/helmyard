package doctor

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// keyDigits is how long the numbers of the keys are that the pattern is tried with.
const keyDigits = 7

// tasks looks at the source of each project's tickets, and names the actions that can never match.
func (r *run) tasks(ctx context.Context) {
	cfg := r.o.Config
	jira, others := 0, []string{}
	for _, name := range cfg.ProjectOrder {
		switch cfg.Projects[name].Tasks.Mode {
		case config.TasksOff:
		case config.TasksJira:
			jira++
		default:
			others = append(others, name)
		}
	}
	if !cfg.HasTasks() {
		if r.jiraOn() {
			r.add(Check{Area: "jira", Level: OK, Message: "no project has its tickets in Jira"})
			r.add(neverMatch(cfg, nil)...)
		}
		return
	}
	var sites *JiraState
	if jira > 0 {
		sites = r.jira(ctx)
	}
	for _, name := range others {
		r.tickets(ctx, name)
	}
	// Types and statuses can be judged only where those of every project are known.
	if len(others) > 0 {
		sites = nil
	}
	r.add(neverMatch(cfg, sites)...)
}

// jira has the daemon try each login and lists the ticket types. It returns those of all sites
// together, nil if one of them did not answer.
func (r *run) jira(ctx context.Context) *JiraState {
	var states []JiraState
	path := "/api/diagnostics/jira"
	if r.o.FreshLogin {
		path += "?fresh=true"
	}
	if err := r.call(ctx, http.MethodPost, path, nil, &states); err != nil {
		r.add(Check{Area: "jira", Level: Fail, Message: err.Error()})
		return nil
	}
	all := &JiraState{}
	for _, state := range states {
		if state.Problem != "" {
			at := "projects." + state.Project + ".tasks"
			r.add(Check{"jira", Fail, state.Project + ": " + state.Problem, "check " + at + ".email and " + at + ".token in the configuration, then " + r.o.Host.restart()})
			all = nil
			continue
		}
		r.add(Check{Area: "jira", Level: OK, Message: state.Project + ": logged in; ticket types: " + strings.Join(state.Types, ", ")})
		if all != nil {
			all.Types, all.Statuses = append(all.Types, state.Types...), append(all.Statuses, state.Statuses...)
		}
	}
	return all
}

// tickets has the daemon ask the project's source for its boards, as the page does.
func (r *run) tickets(ctx context.Context, project string) {
	var told struct {
		Source tracker.About   `json:"source"`
		Boards []tracker.Board `json:"boards"`
	}
	if err := r.call(ctx, http.MethodGet, "/api/tasks?project="+url.QueryEscape(project), nil, &told); err != nil {
		r.add(Check{Area: "tickets", Level: Fail, Message: project + ": " + err.Error()})
		return
	}
	names := []string{}
	for _, b := range told.Boards {
		if b.Problem != "" {
			r.add(Check{Area: "tickets", Level: Warn, Message: project + ": " + b.Name + ": " + b.Problem})
			continue
		}
		names = append(names, b.Name)
	}
	r.add(Check{Area: "tickets", Level: OK, Message: project + ": " + told.Source.Name + "; boards: " + cmp.Or(strings.Join(names, ", "), "none")})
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
		case !cfg.HasTasks():
			for what, values := range map[string][]string{"type": action.For.Type, "status": action.For.Status, "label": action.For.Label} {
				if len(values) > 0 {
					dead = append(dead, what+" (no project has tickets, so none has one)")
				}
			}
			slices.Sort(dead)
		case state != nil:
			judge("no site has the type", action.For.Type, among(state.Types))
			judge("no site has the status", action.For.Status, among(state.Statuses))
		}
		judge("no ticket is of project", action.For.Project, func(project string) bool {
			return cfg.Projects[project].Tasks.Pattern != nil || matchesKeys(cfg, project)
		})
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

// matchesKeys reports that some project can have a ticket with such a key, or a board of that name.
func matchesKeys(cfg *config.Config, project string) bool {
	patterns := []*regexp.Regexp{}
	for _, one := range cfg.Projects {
		switch one.Tasks.Mode {
		case config.TasksOff:
		case config.TasksBuiltin:
			return true // its boards have names that only the engine knows
		default:
			patterns = append(patterns, one.Tasks.Pattern)
		}
	}
	if len(patterns) == 0 && cfg.TicketPattern != nil {
		patterns = append(patterns, cfg.TicketPattern)
	}
	for digits := 1; digits <= keyDigits; digits++ {
		number, _ := strconv.Atoi("1234567"[:digits])
		for _, key := range []string{strings.ToUpper(project) + "-" + strconv.Itoa(number), project + "#" + strconv.Itoa(number)} {
			if slices.ContainsFunc(patterns, func(p *regexp.Regexp) bool { return p.FindString(key) == key }) {
				return true
			}
		}
	}
	return false
}
