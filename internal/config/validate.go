package config

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/tracker/github"
	"github.com/engeloded/sessionbay/internal/tracker/jiracloud"
)

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func (r *reader) name(key *yaml.Node, f field, name string) {
	if !validName.MatchString(name) {
		r.fail(key, f, "a name is of a-z, 0-9, _ and -, at most 64, and starts with a letter or digit")
	}
}

func (r *reader) top(root *yaml.Node, c *Config) {
	r.mapping(root, field{}, keys{
		"agents":        func(n *yaml.Node, f field) { c.Agents = r.agents(n, f) },
		"default_agent": r.into(&c.DefaultAgent),
		"shell":         func(n *yaml.Node, f field) { c.Shell = r.commandLine(n, f) },
		// Old files have the switches that tickets once needed. They have no effect, whatever they say.
		"experimental": func(n *yaml.Node, f field) {
			none := func(*yaml.Node, field) {}
			r.mapping(n, f, keys{"jira": none, "github": none, "tasks": none})
			if n.Kind == yaml.MappingNode && len(n.Content) > 0 {
				r.warnings = append(r.warnings, fmt.Sprintf("%s:%d: experimental: tickets need no switch any more, so you can remove this", r.file, r.at[f.path].Line))
			}
		},
		"tasks":    func(n *yaml.Node, f field) { r.tasks(n, f, &c.OldTasks) },
		"projects": func(n *yaml.Node, f field) { c.Projects, c.ProjectOrder = r.projects(n, f) },
		"actions":  func(n *yaml.Node, f field) { c.Actions = r.actions(n, f) },
		"group_by": func(n *yaml.Node, f field) { c.GroupBy = r.groupBy(n, f) },
		"ticket_pattern": func(n *yaml.Node, f field) {
			c.TicketPattern = r.pattern(n, f)
		},
		"permissions": oneOf(r, &c.Permissions, store.PermissionAsk, store.PermissionAcceptEdits, store.PermissionPlan, store.PermissionAuto, store.PermissionYolo),
		"recovery": func(n *yaml.Node, f field) {
			r.mapping(n, f, keys{
				"default": oneOf(r, &c.Recovery.Default, recoveries...),
				"helpers": oneOf(r, &c.Recovery.Helpers, recovery.HelpersWithParent, recovery.HelpersResume),
				"prompt":  func(n *yaml.Node, f field) { r.recoveryPrompt(n, f, &c.Recovery.Prompt) },
			})
		},
		"alerts": func(n *yaml.Node, f field) {
			r.mapping(n, f, keys{"browser": r.flag(&c.Alerts.Browser), "phone": r.flag(&c.Alerts.Phone), "hide_titles": r.flag(&c.Alerts.HideTitles),
				"seen_within_minutes": r.minutes(&c.Alerts.SeenWithinMinutes),
				"ntfy":                func(n *yaml.Node, f field) { r.ntfy(n, f, &c.Alerts.Ntfy) }})
		},
		"theme": func(n *yaml.Node, f field) {
			r.mapping(n, f, keys{"palette": oneOf(r, &c.Theme.Palette, PaletteChoices...), "clock": r.flag(&c.Theme.Clock)})
		},
		"updates": func(n *yaml.Node, f field) {
			r.mapping(n, f, keys{"check": r.flag(&c.Updates.Check), "codex": r.flag(&c.Updates.Codex)})
		},
		"terminal": func(n *yaml.Node, f field) { r.terminal(n, f, &c.Terminal) },
		"hook_folders": func(n *yaml.Node, f field) {
			r.list(n, f, func(item *yaml.Node, value string) {
				if dir, ok := r.folder(item, f, value); ok {
					c.HookFolders = append(c.HookFolders, dir)
					r.warnMissing(item, f, dir)
				}
			})
		},
		"public_url": r.address(&c.PublicURL),
		"listen": func(n *yaml.Node, f field) {
			value, ok := r.text(n, f)
			if ok && !IsListen(value) {
				r.fail(n, f, "needs an IP address and a port, such as "+DefaultListen+" or 0.0.0.0:7171")
				return
			}
			c.Listen = value
		},
		"allowed_origins": func(n *yaml.Node, f field) {
			r.list(n, f, func(item *yaml.Node, value string) {
				if !isOrigin(value) {
					r.fail(item, f, "needs a scheme and a host only, such as https://example.com")
					return
				}
				c.AllowedOrigins = append(c.AllowedOrigins, value)
			})
		},
		// Old files may still list browser shortcuts. They have no effect.
		"servers": func(_ *yaml.Node, f field) { delete(r.at, f.path) },
	})
}

// IsListen reports whether the daemon can be told to listen there: an IP address, or localhost,
// and a port.
func IsListen(value string) bool {
	host, port, err := net.SplitHostPort(value)
	if err != nil || host != "localhost" && net.ParseIP(host) == nil {
		return false
	}
	number, err := strconv.ParseUint(port, 10, 16)
	return err == nil && number > 0
}

var recoveries = []store.Recovery{store.RecoveryResume, store.RecoveryContinue, store.RecoveryAsk, store.RecoveryOff}

// recoveryPrompt reads one line of text. Without any, the default stays.
func (r *reader) recoveryPrompt(n *yaml.Node, f field, to *string) {
	value, ok := r.text(n, f)
	if !ok {
		return
	}
	switch value = strings.TrimSpace(value); {
	case strings.ContainsFunc(value, unicode.IsControl):
		r.fail(n, f, "must be one line, without control characters")
	case utf8.RuneCountInString(value) > recovery.MaxPrompt:
		r.fail(n, f, "has at most %d characters", recovery.MaxPrompt)
	case value != "":
		*to = value
	}
}

func (r *reader) projects(n *yaml.Node, f field) (map[string]Project, []string) {
	out := map[string]Project{}
	var order []string
	r.entries(n, f, func(name string, _, value *yaml.Node, at field) {
		project := Project{Tasks: Tasks{Mode: TasksOff, MyTickets: defaultMyTickets}}
		var extras []*yaml.Node // one for each of project.Folders
		r.mapping(value, at, keys{
			"folders": func(n *yaml.Node, f field) {
				r.list(n, f, func(item *yaml.Node, value string) {
					if dir, ok := r.folder(item, f, value); ok {
						project.Folders, extras = append(project.Folders, dir), append(extras, item)
						r.warnMissing(item, f, dir)
					}
				})
			},
			"folder": func(n *yaml.Node, f field) {
				if text, ok := r.text(n, f); ok {
					if dir, ok := r.folder(n, f, text); ok {
						project.Folder = dir
						r.warnMissing(n, f, dir)
					}
				}
			},
			"tasks": func(n *yaml.Node, f field) { r.tasks(n, f, &project.Tasks) },
		})
		// Only now: the main folder can come after the others in the file.
		if project.Folder == "" && len(extras) > 0 {
			r.fail(extras[0], at.child("folders"), "needs %s, the main one", at.child("folder").path)
		}
		for i, dir := range project.Folders {
			if dir == project.Folder || slices.Contains(project.Folders[:i], dir) {
				r.fail(extras[i], at.child("folders"), "%s is there twice", dir)
			}
		}
		out[name] = project
		order = append(order, name)
	})
	return out, order
}

func (r *reader) warnMissing(n *yaml.Node, f field, dir string) {
	info, err := os.Stat(dir)
	if (err == nil && info.IsDir()) || (err != nil && !errors.Is(err, fs.ErrNotExist)) {
		return // there, or not to be judged
	}
	r.warnings = append(r.warnings, fmt.Sprintf("%s:%d: %s: there is no folder %s", r.file, n.Line, f.path, dir))
}

func (r *reader) groupBy(n *yaml.Node, f field) (out []string) {
	allowed := []string{"epic", "ticket", "parent_session"}
	r.list(n, f, func(item *yaml.Node, value string) {
		switch {
		case value == "folder": // an older file has it: a folder is no longer a group
		case !slices.Contains(allowed, value):
			r.fail(item, f, "%q is not one of %s", value, strings.Join(allowed, ", "))
		case slices.Contains(out, value):
			r.fail(item, f, "%q is given twice", value)
		default:
			out = append(out, value)
		}
	})
	return out
}

func (r *reader) pattern(n *yaml.Node, f field) *regexp.Regexp {
	text, ok := r.text(n, f)
	if !ok {
		return nil
	}
	pattern, err := regexp.Compile(text)
	if err != nil {
		r.fail(n, f, "is not a regular expression: %v", err)
		return nil
	}
	if pattern.MatchString("") {
		r.fail(n, f, "must not match empty text")
	}
	return pattern
}

// webURL accepts an absolute URL of one of the schemes that holds no user info.
func webURL(value string, schemes ...string) (*url.URL, bool) {
	u, err := url.Parse(value)
	if err != nil || !slices.Contains(schemes, u.Scheme) || u.Host == "" || u.User != nil {
		return nil, false
	}
	return u, true
}

func isOrigin(value string) bool {
	u, ok := webURL(value, "http", "https")
	return ok && value == u.Scheme+"://"+u.Host
}

func (r *reader) tasks(n *yaml.Node, f field, t *Tasks) {
	r.mapping(n, f, keys{
		"mode":       oneOf(r, &t.Mode, TasksOff, TasksJira, TasksGitHub, TasksBuiltin),
		"site":       r.into(&t.Site),
		"cloud_id":   r.into(&t.CloudID),
		"email":      r.into(&t.Email),
		"token":      func(n *yaml.Node, f field) { t.Token = r.secret(n, f) },
		"my_tickets": r.into(&t.MyTickets),
		"boards": func(n *yaml.Node, f field) {
			r.list(n, f, func(item *yaml.Node, value string) {
				if slices.Contains(t.Boards, value) {
					r.fail(item, f, "%q is there twice", value)
					return
				}
				t.Boards = append(t.Boards, value)
			})
		},
		"write":              r.flag(&t.Write),
		"start_moves_ticket": r.flag(&t.StartMoves),
		"ticket_pattern":     func(n *yaml.Node, f field) { t.Pattern = r.pattern(n, f) },
	})
}

// check is what only shows once the whole file is read.
func (r *reader) check(c *Config) {
	known := func(name string) bool {
		return slices.ContainsFunc(c.Agents, func(a Agent) bool { return a.Name == name })
	}
	if r.at["default_agent"] == nil && len(c.Agents) > 0 {
		c.DefaultAgent = c.Agents[0].Name
	} else if at := r.at["default_agent"]; at != nil && !known(c.DefaultAgent) {
		r.fail(at, field{path: "default_agent"}, "no agent %q", c.DefaultAgent)
	}
	for _, action := range c.Actions {
		if at := r.at["actions."+action.Name+".agent"]; at != nil && !known(action.Agent) {
			r.fail(at, field{path: "actions." + action.Name + ".agent"}, "no agent %q", action.Agent)
		}
	}
	if c.Alerts.Ntfy.Enabled && c.Alerts.Ntfy.Topic == "" {
		r.fail(r.at["alerts.ntfy.enabled"], field{path: "alerts.ntfy.topic"}, "ntfy needs it")
	}
	for _, a := range c.Agents {
		if other := otherHarness(a); other != "" {
			r.warnings = append(r.warnings, fmt.Sprintf("%s: agents.%s: its command runs %s, but its program is set to %s; set harness: %s", r.file, a.Name, other, a.Harness, other))
		}
	}
	r.checkTasks(c)
}

// noStartMove says why no ticket moves when a session is started from it, although that is on.
func noStartMove(block field, t Tasks) string {
	switch {
	case !t.StartMoves:
		return ""
	case t.Mode == TasksGitHub:
		return "GitHub issues have no status for work in progress, so this does nothing"
	case t.Mode == TasksJira && !t.Write:
		return "it does nothing in Jira without " + block.child("write").path + ": true"
	}
	return ""
}

// maxBoards is how many boards can be named: each one is asked about when the page opens.
const maxBoards = 20

// checkTasks looks at the source of each project.
func (r *reader) checkTasks(c *Config) {
	if at := r.at["tasks"]; at != nil {
		c.OldTasksWarning = fmt.Sprintf("%s:%d: tasks: each project has its own tickets now, so this does nothing; give each project whose tickets you want its own projects.NAME.tasks, with boards: [KEY] for its project in Jira", r.file, at.Line)
		r.warnings = append(r.warnings, c.OldTasksWarning)
	}
	folders := map[string]string{} // the project with tickets that has each real folder
	for _, name := range c.ProjectOrder {
		p := c.Projects[name]
		at := field{path: "projects"}.child(name)
		if p.Tasks.Mode != TasksOff {
			r.checkSource(c, at, &p.Tasks)
			if p.Folder == "" {
				r.fail(r.at[at.path], at.child("folder"), "tickets need it: it says which sessions are of this project")
				c.Projects[name] = p
				continue
			}
			for i, folder := range p.All() {
				key := at.child("folder")
				if i > 0 {
					key = at.child("folders")
				}
				switch real := tracker.RealFolder(folder); folders[real] {
				case "":
					folders[real] = name
				case name:
				default:
					r.fail(r.at[key.path], key, "is the folder of project %q too, and only one of them can have tickets", folders[real])
				}
			}
		}
		c.Projects[name] = p
	}
	r.warnShared(c, folders)
	if !c.HasTasks() && len(c.Actions) > 0 {
		r.warnings = append(r.warnings, r.file+": actions: they are for tickets, and no project has any: see projects.NAME.tasks")
	}
}

// warnShared says of a folder that is in several projects which of them its sessions belong to: the one with tickets,
// which ticketed names, else the first of the file.
func (r *reader) warnShared(c *Config, ticketed map[string]string) {
	in := map[string][]string{}
	var order []string
	for _, name := range c.ProjectOrder {
		for _, folder := range c.Projects[name].All() {
			// A worktree that is a folder of its own project keeps its sessions, so only links are followed.
			real, err := filepath.EvalSymlinks(folder)
			if err != nil {
				real = folder
			}
			if in[real] == nil {
				order = append(order, real)
			}
			if !slices.Contains(in[real], name) {
				in[real] = append(in[real], name)
			}
		}
	}
	for _, real := range order {
		// Two with tickets are an error already.
		withTickets := 0
		for _, name := range in[real] {
			if c.Projects[name].Tasks.Mode != TasksOff {
				withTickets++
			}
		}
		if len(in[real]) > 1 && withTickets < 2 {
			r.warnings = append(r.warnings, fmt.Sprintf("%s: projects: %s is a folder of %s: sessions there belong to %s",
				r.file, real, strings.Join(in[real], " and "), cmp.Or(ticketed[tracker.RealFolder(real)], in[real][0])))
		}
	}
}

// inBoards holds a query to some projects of Jira, so that others take no room in the answer.
func inBoards(boards []string, jql string) string {
	what, order := jql, ""
	quote := byte(0)
	for i := 0; i < len(jql); i++ {
		switch c := jql[i]; {
		case c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case (i == 0 || strings.ContainsRune(" \t\r\n)\"'", rune(jql[i-1]))) && orderBy.MatchString(jql[i:]):
			what, order = jql[:i], " "+jql[i:]
			i = len(jql)
		}
	}
	out := `project in ("` + strings.Join(boards, `", "`) + `")`
	if what = strings.TrimSpace(what); what != "" {
		out += " AND (" + what + ")"
	}
	return out + order
}

var orderBy = regexp.MustCompile(`(?i)^order\s+by\s`)

func (r *reader) checkSource(c *Config, project field, t *Tasks) {
	block := project.child("tasks")
	f := block.child("boards")
	at := r.at[f.path]
	pattern := c.TicketPattern
	if why := noStartMove(block, *t); why != "" {
		r.warnings = append(r.warnings, r.file+": "+block.child("start_moves_ticket").path+": "+why)
	}
	valid, shape := jiracloud.ValidProject, "is not the key of a project, such as AB"
	switch t.Mode {
	case TasksBuiltin:
		if len(t.Boards) > 0 {
			r.warnings = append(r.warnings, r.file+": "+f.path+": with builtin, the boards are those of sessionbay taskctl in the project's folders, so this does nothing")
		}
		valid = nil
	case TasksJira:
		r.checkJira(block, t)
		// Also with a query of the user's own: of what it finds, only the tickets of these boards are shown.
		t.OnlyBoards = len(t.Boards) > 0
		if t.OnlyBoards {
			t.MyTickets = inBoards(t.Boards, t.MyTickets)
		}
	case TasksGitHub:
		valid, shape = github.ValidRepo, "is not a repository, such as owner/repo"
		t.OnlyBoards = true
		pattern = regexp.MustCompile(github.Pattern)
		if len(t.Boards) == 0 {
			r.fail(r.at[block.child("mode").path], f, "github needs the repositories of this project, such as owner/repo")
		}
	}
	if t.Pattern == nil {
		t.Pattern = pattern
	}
	if valid == nil {
		return
	}
	for _, board := range t.Boards {
		if !valid(board) {
			r.fail(at, f, "%q %s", board, shape)
		}
	}
	if len(t.Boards) > maxBoards {
		r.fail(at, f, "has more than %d", maxBoards)
	}
}

// otherHarness is the harness that an agent's command names when it is not the agent's own,
// by running its program or by "--harness", else "".
func otherHarness(a Agent) string {
	other := store.HarnessCodex
	if a.Harness == store.HarnessCodex {
		other = store.HarnessClaude
	}
	for i, word := range a.Command {
		switch {
		case i == 0 && filepath.Base(word) == string(other),
			word == "--harness="+string(other),
			word == "--harness" && i+1 < len(a.Command) && a.Command[i+1] == string(other):
			return string(other)
		}
	}
	return ""
}

var validCloudID = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func (r *reader) checkJira(block field, t *Tasks) {
	site, token, id := block.child("site"), block.child("token"), block.child("cloud_id")
	for _, need := range []struct {
		key   field
		given bool
	}{{site, t.Site != ""}, {block.child("email"), t.Email != ""}, {token, r.at[token.path] != nil}} {
		if !need.given {
			r.fail(r.at[block.child("mode").path], need.key, "jira needs it")
		}
	}
	if t.Site != "" {
		t.Site = strings.TrimSuffix(t.Site, "/")
		if _, ok := webURL(t.Site, "https"); !ok {
			r.fail(r.at[site.path], site, "needs an https URL")
		} else if !isOrigin(t.Site) {
			r.fail(r.at[site.path], site, "needs a scheme and a host only, such as https://company.atlassian.net")
		}
	}
	if t.CloudID != "" && !validCloudID.MatchString(t.CloudID) {
		r.fail(r.at[id.path], id, "has letters, digits and - only")
	}
}
