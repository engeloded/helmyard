// Package overview arranges sessions for the user: which ticket each is about, which session
// looks after which, and which of them belong together. It only reads what it is given.
package overview

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
)

// Kind is what holds the sessions of a group together.
type Kind string

const (
	KindEpic   Kind = "epic"
	KindTicket Kind = "ticket"
	KindName   Kind = "name"
	KindParent Kind = "parent_session"
	KindFolder Kind = "folder"
)

// The values of group_by.
const (
	byEpic   = "epic"
	byTicket = "ticket"
	byName   = "name"
	byParent = "parent_session"
	byFolder = "folder"
)

// Rules are the parts of the configuration that decide how sessions are arranged.
type Rules struct {
	GroupBy []string
	// Pattern finds the keys of tickets in the names of sessions in the folder; nil finds none.
	Pattern func(folder string) *regexp.Regexp
	// Ticket is what the source of the tickets knows of a key that a session in the folder is
	// about; nil knows nothing of any. project is the one that the session was linked in, if somebody did:
	// the folder can belong to another one by now, where the key is another ticket.
	Ticket func(key, folder, project string) tracker.Home
}

// Group is sessions that belong together.
type Group struct {
	Key       string   `json:"key"`
	Kind      Kind     `json:"kind"`
	Title     string   `json:"title"`
	TicketKey string   `json:"ticket_key,omitempty"`
	Project   string   `json:"project,omitempty"` // of the ticket, with its board
	Board     string   `json:"board,omitempty"`
	URL       string   `json:"url,omitempty"`
	Sessions  []string `json:"session_ids"`
	Live      int      `json:"live"`
	NeedsYou  int      `json:"needs_you"`
	// LastActivity is nil while nothing is known of any of them.
	LastActivity *time.Time `json:"last_activity"`
}

// Member is what a group counts of one of its sessions.
type Member struct {
	ID           string
	Waits        int
	LastActivity time.Time
}

// View is all sessions of the ledger seen together.
type View struct {
	rules   Rules
	rows    map[string]store.Session
	helped  map[string]bool // has a session that it started
	cut     map[string]bool // stands alone although it has a parent: the oldest of a circle
	ordered []string
}

// New returns the view of rows, which should be all sessions: an ended parent still says
// where its helpers belong.
func New(rows []store.Session, rules Rules) *View {
	v := &View{rules: rules, rows: make(map[string]store.Session, len(rows)), helped: map[string]bool{}, cut: map[string]bool{}}
	for _, row := range rows {
		v.rows[row.ID] = row
	}
	for _, row := range rows {
		if _, ok := v.rows[row.ParentSessionID]; ok {
			v.helped[row.ParentSessionID] = true
		}
	}
	for _, row := range rows {
		if oldest := v.circle(row.ID); oldest != "" {
			v.cut[oldest] = true
		}
	}
	v.ordered = groupOrder(rules.GroupBy)
	return v
}

// groupOrder puts a group's own name, which the user or a skill chose, before the grouping
// by parent, else before the folder, else last.
func groupOrder(by []string) []string {
	order := slices.DeleteFunc(slices.Clone(by), func(s string) bool { return s == byName })
	at := slices.Index(order, byParent)
	if at < 0 {
		at = slices.Index(order, byFolder)
	}
	if at < 0 {
		at = len(order)
	}
	return slices.Insert(order, at, byName)
}

// circle is the oldest session of the circle that id is part of, "" when it is in none.
func (v *View) circle(id string) string {
	seen := []string{id}
	for next := v.rows[id].ParentSessionID; ; next = v.rows[next].ParentSessionID {
		if _, ok := v.rows[next]; !ok {
			return ""
		}
		if next == id {
			return slices.MinFunc(seen, func(a, b string) int {
				return cmp.Or(v.rows[a].CreatedAt.Compare(v.rows[b].CreatedAt), strings.Compare(a, b))
			})
		}
		if slices.Contains(seen, next) {
			return "" // it leads into a circle and is not part of it
		}
		seen = append(seen, next)
	}
}

// Name is what the user calls the session. One that has no name of its own is told from the others
// of its folder by the start of its id.
func Name(row store.Session) string {
	return cmp.Or(row.Label, "session in "+filepath.Base(row.Cwd)+" #"+row.ID[:min(4, len(row.ID))])
}

// Ticket is the key of the ticket the session is about: the one it was started for or linked to,
// else a group name that is a key, else the first key in its label.
func (v *View) Ticket(row store.Session) string {
	switch {
	case row.TicketKey == store.NoTicket:
		return ""
	case row.TicketKey != "":
		return row.TicketKey
	case v.isTicket(row.Cwd, row.GroupName):
		return row.GroupName
	}
	return v.keyIn(row.Cwd, row.Label)
}

func (v *View) pattern(folder string) *regexp.Regexp {
	if v.rules.Pattern == nil {
		return nil
	}
	return v.rules.Pattern(folder)
}

// isTicket reports that the whole text is the key of a ticket that a session in the folder can be about.
func (v *View) isTicket(folder, text string) bool {
	pattern := v.pattern(folder)
	return pattern != nil && text != "" && pattern.FindString(text) == text
}

// keyIn is the first key in the text that has no letter or digit beside it.
func (v *View) keyIn(folder, text string) string {
	pattern := v.pattern(folder)
	if pattern == nil {
		return ""
	}
	for _, at := range pattern.FindAllStringIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:at[0]])
		after, _ := utf8.DecodeRuneInString(text[at[1]:])
		if !wordRune(before) && !wordRune(after) {
			return text[at[0]:at[1]]
		}
	}
	return ""
}

// wordRune is false for the rune that stands for "no rune".
func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// About is the key of the session's ticket and what the source knows of it. The key is "" without one.
func (v *View) About(row store.Session) (key string, home tracker.Home) {
	key = v.Ticket(row)
	if key != "" && v.rules.Ticket != nil {
		home = v.rules.Ticket(key, row.Cwd, row.TicketProject)
	}
	return key, home
}

// HelperOf is the outermost live session above this one, "" when there is none or when the
// sessions above started each other in a circle. exited holds the sessions whose agent has
// ended, which are not live although their pane may run on.
func (v *View) HelperOf(id string, exited map[string]bool) string {
	seen, found := map[string]bool{id: true}, ""
	for next := v.rows[id].ParentSessionID; ; next = v.rows[next].ParentSessionID {
		row, ok := v.rows[next]
		if !ok {
			return found
		}
		if seen[next] {
			return ""
		}
		seen[next] = true
		if row.State != store.StateDead && !exited[next] {
			found = next
		}
	}
}

// GroupOf is the group the session belongs to, without members. Its key is "" when nothing
// in group_by applies.
func (v *View) GroupOf(id string) Group {
	row, ok := v.rows[id]
	if !ok {
		return Group{}
	}
	for _, by := range v.ordered {
		switch by {
		case byEpic:
			if _, home := v.About(row); home.Epic.Key != "" {
				return ticketGroup(KindEpic, home, home.Epic.Key, home.Epic.Title, home.Epic.URL)
			}
		case byTicket:
			if key, home := v.About(row); key != "" {
				return ticketGroup(KindTicket, home, key, home.Ticket.Title, home.Ticket.URL)
			}
		case byName:
			if row.GroupName != "" && !v.isTicket(row.Cwd, row.GroupName) {
				return Group{Key: "name:" + row.GroupName, Kind: KindName, Title: row.GroupName}
			}
		case byParent:
			// A helper is where its parent is.
			if _, ok := v.rows[row.ParentSessionID]; ok && !v.cut[id] {
				return v.GroupOf(row.ParentSessionID)
			}
			if v.helped[id] {
				return Group{Key: "parent_session:" + id, Kind: KindParent, Title: Name(row)}
			}
		case byFolder:
			return Group{Key: "folder:" + row.Cwd, Kind: KindFolder, Title: filepath.Base(row.Cwd)}
		}
	}
	return Group{}
}

// ticketGroup keeps two tickets with the same key apart, if they are in different spaces.
func ticketGroup(kind Kind, home tracker.Home, key, title, url string) Group {
	in := ""
	if home.Space != "" {
		in = home.Space + "/"
	}
	return Group{Key: string(kind) + ":" + in + key, Kind: kind, Title: cmp.Or(title, key), TicketKey: key, Project: home.Project, Board: home.Board, URL: url}
}

// Groups collects the members into their groups, the one with the latest activity first.
func (v *View) Groups(members []Member) []Group {
	found := map[string]*Group{}
	for _, m := range members {
		group := v.GroupOf(m.ID)
		if group.Key == "" {
			continue
		}
		g := found[group.Key]
		if g == nil {
			g = &group
			found[group.Key] = g
		}
		g.Sessions = append(g.Sessions, m.ID)
		if v.rows[m.ID].State != store.StateDead {
			g.Live++
		}
		g.NeedsYou += m.Waits
		if !m.LastActivity.IsZero() && (g.LastActivity == nil || m.LastActivity.After(*g.LastActivity)) {
			g.LastActivity = &m.LastActivity
		}
	}
	out := make([]Group, 0, len(found))
	for _, g := range found {
		out = append(out, *g)
	}
	at := func(g Group) time.Time {
		if g.LastActivity == nil {
			return time.Time{}
		}
		return *g.LastActivity
	}
	slices.SortFunc(out, func(a, b Group) int { return cmp.Or(at(b).Compare(at(a)), strings.Compare(a.Key, b.Key)) })
	return out
}
