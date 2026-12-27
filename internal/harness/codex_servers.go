package harness

import (
	"regexp"
	"slices"
	"strings"
)

// Codex 0.180.0 has no menu for its servers. /mcp writes them on the screen, "verbose" with tools.
var codexServers = ServerPages{Answer: codexServersAnswer}

const codexAllServers = "/mcp verbose"

var (
	// It is all that /mcp writes until every server has answered or failed, and goes then. Its sign
	// blinks, and something else can be printed below it.
	codexLoading = regexp.MustCompile(`^[•◦] Loading MCP inventory…$`)
	codexServer  = regexp.MustCompile(`^  • (.+): (.+?) \((\d+ tools?)\)$`)
	codexTools   = regexp.MustCompile(`^    • Tools: (.+)$`)
	codexAnyRow  = regexp.MustCompile(`^  (?:  )?• `)
	codexStates  = map[string]ServerState{"connected": ServerOn, "failed": ServerFailed, "authentication required": ServerSignIn, "disabled": ServerOff}
)

func codexServersAnswer(command, text string) *ServersPage {
	if command != "/mcp" {
		return nil
	}
	if slices.ContainsFunc(strings.Split(text, "\n"), codexLoading.MatchString) {
		return &ServersPage{Kind: ServersLoading}
	}
	page := &ServersPage{Kind: ServersList}
	// current is the server whose tools come next. One that has lost its name, or is written in a
	// way that is not known, has none here.
	current, isVerbose := -1, false
	rows := codexRows(text)
	for _, row := range rows {
		if m := codexServer.FindStringSubmatch(row); m != nil {
			s := Server{Name: strings.ReplaceAll(m[1], " ", ""), State: codexStates[m[2]]}
			switch s.State {
			case "":
				if ownWords.MatchString(m[2]) {
					s.Note = m[2]
				}
			case ServerOn:
				s.Note = m[3]
			}
			page.Servers = append(page.Servers, s)
			current = len(page.Servers) - 1
			continue
		}
		if !strings.HasPrefix(row, "    • ") {
			if strings.HasPrefix(row, "  • ") {
				current = -1
			}
			continue
		}
		isVerbose = true
		if m := codexTools.FindStringSubmatch(row); m != nil && current >= 0 && m[1] != "(none)" {
			page.Servers[current].addTools(m[1])
		}
	}
	if len(page.Servers) == 0 {
		// Such a list that cannot be read may have commands and addresses in it.
		if slices.ContainsFunc(rows, codexAnyRow.MatchString) {
			return &ServersPage{Kind: ServersUnread}
		}
		return nil
	}
	if !isVerbose {
		page.More = codexAllServers
	}
	for _, s := range page.Servers {
		if s.State == ServerSignIn {
			page.Notes = []string{"Codex signs in with a browser on the computer that it runs on, and shows no link here. In a terminal there, “codex mcp login " + s.Name + "” shows one. The sign-in counts for all sessions."}
			break
		}
	}
	return page
}

// codexRows are the rows of the answer. One that was too long for the screen goes on at its edge.
func codexRows(text string) []string {
	var rows []string
	for _, row := range strings.Split(text, "\n") {
		last := len(rows) - 1
		if last >= 0 && codexAnyRow.MatchString(rows[last]) && row != "" && !strings.HasPrefix(row, " ") {
			rows[last] += " " + row
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *Server) addTools(names string) {
	for _, name := range strings.Split(names, ",") {
		// No name has a blank: there it was too long for a row.
		if name = strings.ReplaceAll(name, " ", ""); name != "" {
			s.Tools = append(s.Tools, name)
		}
	}
}
