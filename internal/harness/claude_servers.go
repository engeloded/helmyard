package harness

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The pages of Claude's /mcp menu, as Claude Code 2.1.358 draws them. A page that is higher than the
// screen is cut anywhere, and a narrow screen puts a value below its label, at the edge of the page:
// then nothing tells a part of a command from any other text. So the card has only words that are
// known here, names and numbers.
var claudeServers = ServerPages{Command: "/mcp", Page: claudeServersPage}

const (
	allSessions     = "Counts for all sessions on this computer."
	projectSessions = "Also counts for other sessions in this project."
	saysMore        = "The agent says more about this in Terminal."
	nameless        = "The name of the server is out of sight, so nothing can be chosen here. Open Terminal for that, or make it larger."
	cutAlike        = "Some names are cut off alike on the agent’s screen, so nobody can tell those apart here. Open them in Terminal, or make it wider."
)

var (
	claudeServerCount = regexp.MustCompile(`^\d+ servers?$`)
	claudeToolCount   = regexp.MustCompile(`^\d+ tools?$`)
	// claudeLabel is a row such as "  Status:   ✔ connected".
	claudeLabel = regexp.MustCompile(`^  ([A-Z][A-Za-z ]*):(?:\s+(\S.*))?$`)
	// claudeLine is a row that the cursor can be on.
	claudeLine       = regexp.MustCompile(`^  (?:❯ |  )(\S.*)$`)
	claudeSigned     = regexp.MustCompile(`^([^\p{L}\p{N}\s]) (\S.*)$`)
	claudeOutOfSight = regexp.MustCompile(`^\s*([↑↓]) (\d+) more$`)
	claudeChoice     = regexp.MustCompile(`^(?:View tools|Reconnect|Authenticate|Re-authenticate|Clear authentication|(?:Disable|Enable)(?: in this project)?)$`)
	claudeHints      = regexp.MustCompile(`\besc to (?:close|go back)\b`)
	claudeViews      = regexp.MustCompile(`^  enter to view\b|· enter to view\b`)
	claudeWaits      = regexp.MustCompile(`^  \S Waiting for you`)
	// claudeAsksAddress is above that field. A small screen can have scrolled all else away.
	claudeAsksAddress = regexp.MustCompile(`^  If the redirect page shows`)
	claudeField       = regexp.MustCompile(`^  >(?: .*)?$`)
	claudeSubmits     = regexp.MustCompile(`^  enter to submit\b`)
	// numberedChoice is in what the agent asks, never in the menu of the servers.
	numberedChoice = regexp.MustCompile(`^\s*[❯›]\s*[1-9]\. `)
	// ownWords is what an agent says of a server or tool in few words of its own.
	ownWords    = regexp.MustCompile(`^(?:\d+ tools?|[a-z][a-z -]{0,40})$`)
	claudeGroup = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} .-]*$`)
	claudeTool  = regexp.MustCompile(`^[\p{L}\p{N}_.-]+…?$`)
	wideGap     = regexp.MustCompile(`\s{2,}`)

	claudeStates = map[string]ServerState{"✔": ServerOn, "✘": ServerFailed, "◯": ServerOff, "…": ServerConnecting}
	// claudeFacts are what is told of a server, each only when it looks as it should. Of an issue
	// that is its name: the rest can be what the server wrote.
	claudeFacts = map[string]*regexp.Regexp{
		"Status":       regexp.MustCompile(`^[^\p{L}\p{N}\s] [a-z][a-z -]{0,40}$`),
		"Auth":         regexp.MustCompile(`^[^\p{L}\p{N}\s] [a-z][a-z -]{0,40}$`),
		"Capabilities": regexp.MustCompile(`^(?:\d+ )?[a-z]+(?:(?:,| ·) (?:\d+ )?[a-z]+)*$`),
		"Issue":        regexp.MustCompile(`^[A-Z]+(?:_[A-Z]+)+\b`),
	}
)

func claudeServersPage(rows []string) *ServersPage {
	if slices.ContainsFunc(rows, numberedChoice.MatchString) {
		return nil
	}
	page := &ServersPage{}
	for _, row := range rows {
		if m := edgeMark.FindStringSubmatch(row); m != nil {
			page.Earlier, page.Later = page.Earlier || m[1] == "↑", page.Later || m[1] == "↓"
		}
	}
	plain := WithoutEdgeMarks(rows)
	page.Cut = !page.Later && !slices.ContainsFunc(plain, claudeHints.MatchString)
	first := slices.IndexFunc(plain, func(row string) bool { return row != "" })
	head, rest := claudeHead(plain)
	last := head[max(0, len(head)-1):]
	name := strings.TrimSpace(joinNames(head[:max(0, len(head)-1)]))
	is := func(row *regexp.Regexp) bool { return slices.ContainsFunc(plain, row.MatchString) }
	server, isTools := strings.CutPrefix(name, "Tools for ")
	switch {
	case is(claudeWaits), is(claudeAsksAddress), is(claudeField) && is(claudeSubmits), len(head) > 0 && strings.HasPrefix(head[0], "Authenticate with "):
		page.Kind = ServersSignIn
		page.Title, _ = strings.CutPrefix(joinNames(head), "Authenticate with ")
		if len(head) == 0 || !strings.HasPrefix(head[0], "Authenticate with ") {
			page.Title = ""
		}
		page.readSignIn(rows)
	case len(last) == 1 && last[0] == "MCP server":
		page.Kind = ServersOne
		if !isMarkedAbove(rows) { // otherwise it can be the end of a name
			page.Title = name
		}
		page.readServer(rest)
	case len(last) == 1 && claudeServerCount.MatchString(last[0]) && (name == "" || name == "MCP servers"):
		page.Kind = ServersList
		page.readList(rest)
	case len(last) == 1 && claudeToolCount.MatchString(last[0]) && (name == "" || isTools):
		page.Kind, page.Title = ServersTools, server
		page.readTools(rest)
	case hasLabel(plain, "Config location"), isMarkedAbove(rows) && hasLabel(plain, "Status") && (hasLabel(plain, "Command") || hasLabel(plain, "URL")):
		page.Kind = ServersOne
		page.readServer(plain)
	case len(head) > 1 && slices.ContainsFunc(plain, func(row string) bool { return strings.HasPrefix(row, "  Full name:") }):
		page.Kind, page.Title = ServersTool, head[0]
		page.readTool(rest)
	case len(head) > 0 && (claudeLine.MatchString(plain[first]) || claudeOutOfSight.MatchString(plain[first])) && is(claudeViews):
		// Only its title is out of sight.
		if page.Kind = ServersTools; slices.ContainsFunc(plain, func(row string) bool {
			m := claudeLine.FindStringSubmatch(row)
			return m != nil && claudeSigned.MatchString(m[1]) && !claudeOutOfSight.MatchString(row)
		}) {
			page.Kind = ServersList
			page.readList(plain)
		} else {
			page.readTools(plain)
		}
	// Its beginning is out of sight, so this can be the middle of a command.
	case isMarkedAbove(rows):
		page.Kind, page.Cut = ServersUnread, false
	default:
		return nil
	}
	page.needsName()
	return page
}

// needsName takes away what can be chosen for a server whose name is out of sight: the page of
// another one can look the same.
func (p *ServersPage) needsName() {
	if p.Title != "" || p.Kind != ServersOne && p.Kind != ServersTools || len(p.Actions)+len(p.Tools) == 0 {
		return
	}
	p.Actions, p.Notes = nil, append(p.Notes, nameless)
	for i := range p.Tools {
		p.Tools[i].Line = ""
	}
}

func hasLabel(rows []string, label string) bool {
	return slices.ContainsFunc(rows, func(row string) bool {
		m := claudeLabel.FindStringSubmatch(row)
		return m != nil && m[1] == label
	})
}

// isMarkedAbove says that the first row in sight has the mark of a page that goes on above it.
func isMarkedAbove(rows []string) bool {
	first := slices.IndexFunc(rows, func(row string) bool { return strings.TrimSpace(row) != "" })
	if first < 0 {
		return false
	}
	m := edgeMark.FindStringSubmatch(rows[first])
	return m != nil && m[1] == "↑"
}

// claudeHead are the rows before the first empty one, which are the title of a page, and what is
// below them. A long name takes more than one.
func claudeHead(rows []string) (head, rest []string) {
	from := slices.IndexFunc(rows, func(row string) bool { return strings.TrimSpace(row) != "" })
	if from < 0 {
		return nil, nil
	}
	end := from
	for end < len(rows) && strings.TrimSpace(rows[end]) != "" {
		head = append(head, strings.TrimSpace(rows[end]))
		end++
	}
	return head, rows[end:]
}

// joinNames puts a name together that a row was too narrow for.
func joinNames(rows []string) string {
	text := ""
	for _, row := range rows {
		if strings.Contains(row, " ") && text != "" && !strings.HasPrefix(row, "-") {
			text += " "
		}
		text += row
	}
	return text
}

// readLines goes through the rows of a list that the cursor can be on.
func (p *ServersPage) readLines(rows []string, add func(line string)) {
	for _, row := range rows {
		if m := claudeOutOfSight.FindStringSubmatch(row); m != nil {
			n, _ := strconv.Atoi(m[2]) // only digits
			if m[1] == "↑" {
				p.Above = n
			} else {
				p.Below = n
			}
		} else if m := claudeLine.FindStringSubmatch(row); m != nil {
			add(m[1])
		}
	}
}

func (p *ServersPage) readList(rows []string) {
	group := ""
	p.readLines(rows, func(line string) {
		m := claudeSigned.FindStringSubmatch(line)
		if m == nil { // the heading of those below it, with the file where they are configured
			if group, _, _ = strings.Cut(line, " ("); !claudeGroup.MatchString(group) {
				group = ""
			}
			return
		}
		s := Server{Group: group, Line: line}
		s.Name, s.Note = columns(m[2])
		if !ownWords.MatchString(s.Note) {
			if s.Note != "" {
				s.Line = "" // it would tell the note
			}
			s.Note = ""
		}
		state, isKnown := claudeStates[m[1]]
		switch {
		case m[1] == "⚠" && s.Note == "needs sign-in":
			s.State, s.Note = ServerSignIn, ""
		case state == ServerOff && s.Note != "": // such as one that nobody has approved yet
		case isKnown:
			s.State = state
		}
		p.Servers = append(p.Servers, s)
	})
	seen := map[string]int{}
	for _, s := range p.Servers {
		seen[s.Line]++
	}
	for i, s := range p.Servers {
		if s.Line != "" && seen[s.Line] > 1 {
			p.Servers[i].Line, p.Notes = "", []string{cutAlike}
		}
	}
}

func (p *ServersPage) readTools(rows []string) {
	p.readLines(rows, func(line string) {
		name, note := columns(line)
		if !claudeTool.MatchString(name) || note != "" && !ownWords.MatchString(note) {
			return
		}
		p.Tools = append(p.Tools, ServerTool{Name: name, Note: note, Line: line})
	})
	seen := map[string]int{}
	for _, t := range p.Tools {
		seen[t.Line]++
	}
	for i, t := range p.Tools {
		if seen[t.Line] > 1 {
			p.Tools[i].Line, p.Notes = "", []string{cutAlike}
		}
	}
}

// readTool takes the page as it is: all of it is what the server tells everybody about its tool.
func (p *ServersPage) readTool(rows []string) {
	var text []string
	for _, row := range rows {
		if !claudeHints.MatchString(row) {
			text = append(text, strings.TrimPrefix(row, "  "))
		}
	}
	p.Notes = []string{strings.Trim(strings.Join(text, "\n"), "\n")}
}

// columns parts a line at its first wide gap.
func columns(line string) (name, note string) {
	parts := wideGap.Split(line, 2)
	if len(parts) == 2 {
		note = parts[1]
	}
	return parts[0], note
}

// readServer takes the facts that are known to be harmless, the choices, and whether the last one
// failed. All other rows stay in the terminal.
func (p *ServersPage) readServer(rows []string) {
	for i, row := range rows {
		if m := claudeLabel.FindStringSubmatch(row); m != nil {
			value := m[2]
			if value == "" && i+1 < len(rows) {
				value = strings.TrimSpace(rows[i+1]) // where the screen is narrow
			}
			if known := claudeFacts[m[1]]; known != nil {
				if told := known.FindString(value); told != "" {
					p.Facts = append(p.Facts, ServerFact{Name: m[1], Value: told})
				}
			}
			continue
		}
		if strings.HasPrefix(row, "  ✘ ") {
			says := saysMore
			if p.Title != "" && strings.HasPrefix(strings.TrimSpace(row), "✘ Couldn't reconnect to ") {
				says = "✘ Couldn't reconnect to " + p.Title
			}
			p.Notes = []string{says}
			continue
		}
		if m := claudeLine.FindStringSubmatch(row); m != nil {
			switch {
			case m[1] == "Back": // the last one, and each page has a button for that
				p.Cut = false
			case claudeChoice.MatchString(m[1]):
				p.Actions = append(p.Actions, claudeAction(m[1]))
			case strings.Contains(row, "❯"):
				p.Notes = []string{saysMore} // a choice that is not known here
			}
		}
	}
}

func claudeAction(line string) ServerAction {
	a := ServerAction{Line: line}
	switch {
	case strings.HasPrefix(line, "Disable"), strings.HasPrefix(line, "Enable"):
		a.Reach = projectSessions
	case line == "Authenticate", line == "Re-authenticate":
		a.Reach = allSessions
	case line == "Clear authentication":
		a.Reach, a.Loses = allSessions, true
	}
	return a
}

func (p *ServersPage) readSignIn(rows []string) {
	goesOn := p.Cut || p.Later
	start := slices.IndexFunc(rows, func(row string) bool { return strings.HasPrefix(row, "http") })
	if start >= 0 {
		end := start
		for end < len(rows) && strings.TrimSpace(rows[end]) != "" {
			end++
		}
		link := strings.Join(rows[start:end], "")
		// Without an empty row below it nobody knows whether that is all of it.
		if u, err := url.Parse(link); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") && end < len(rows) && !strings.ContainsAny(link, " ↑↓") {
			p.Link = link
		}
	}
	field := slices.IndexFunc(rows, claudeField.MatchString)
	p.FieldShown = field >= 0
	p.FieldFull = field >= 0 && strings.TrimSpace(edgeMark.ReplaceAllString(rows[field], "")) != ">"
	p.TakesAddress = p.Link != "" && (p.FieldShown || goesOn) && !p.FieldFull
	p.Cut = p.Link == "" && p.Cut
	if p.Link != "" {
		p.Earlier, p.Later = false, false // all that counts is there, and the daemon finds the field
	}
	if field >= 0 && slices.ContainsFunc(rows[field+1:], func(row string) bool { return strings.HasPrefix(row, "  ✘ ") }) {
		p.Notes = []string{"✘ The agent did not take that address. Terminal says why."}
	}
}
