package overview

import (
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// What depends on the projects and their tickets.

// RulesFor are the rules for one pass over the sessions. find says which project with tickets a folder is of, such as
// tracker.Projects.Finder, and pattern finds the keys where it says none. They are for one goroutine and one pass, since
// what was asked once is kept.
func RulesFor(groupBy []string, pattern *regexp.Regexp, find func(folder string) (tracker.Project, bool)) Rules {
	rules := Rules{GroupBy: groupBy, Pattern: func(folder string) *regexp.Regexp {
		if p, ok := find(folder); ok {
			return p.Pattern
		}
		return pattern
	}}
	// One view asks for the same key again and again.
	known := map[[3]string]tracker.Home{}
	rules.Ticket = func(key, folder, project string) tracker.Home {
		at := [3]string{key, folder, project}
		home, ok := known[at]
		if !ok {
			if p, ok := find(folder); ok && (project == "" || project == p.Name) {
				home, _ = p.Home("", key, folder)
			}
			known[at] = home
		}
		return home
	}
	return rules
}

// Renamed are the keys that the group of a ticket or an epic can have now, if its key was old before each project had
// its own tickets: "ticket:AB-1" is "ticket:shop/AB-1" in project shop. There is more than one if several projects can
// have that ticket, and foreign says of which it is none of their own. There is none for any other key, and none while a session is in a group that has the old one: a
// project without tickets still names its groups so.
func (v *View) Renamed(old string, projects []tracker.Project, foreign func(name, key string) bool) []string {
	kind, key, ok := strings.Cut(old, ":")
	// No source of that time had a key with a slash, and every key of today's form has one.
	if !ok || Kind(kind) != KindTicket && Kind(kind) != KindEpic || key == "" || strings.Contains(key, "/") || len(projects) == 0 {
		return nil
	}
	var out []string
	for id := range v.rows {
		group := v.GroupOf(id)
		if group.Key == old {
			return nil
		}
		// Some sources know their tickets only of sessions in their folders.
		if group.Kind == Kind(kind) && group.TicketKey == key && group.Project != "" {
			out = append(out, group.Key)
		}
	}
	for _, p := range projects {
		if !p.IsKey(key) || foreign(p.Name, key) {
			continue
		}
		if home, _ := p.Home("", key, ""); home.Board != "" {
			out = append(out, ticketGroup(Kind(kind), home, key, "", "").Key)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
