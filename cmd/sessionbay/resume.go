package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/chat"
)

// maxSearches bounds how often a search is asked again until all conversations were read.
const maxSearches = 120

// person is whoever can answer a question, nil when the input is no terminal.
var person = func() io.Reader {
	if !isTerminal(os.Stdin.Fd()) {
		return nil
	}
	return os.Stdin
}

// resumeCommand resumes a session by its id. Without one, or with --agent, it is about the
// conversations that an agent keeps on this machine.
func resumeCommand() func([]string, io.Writer, io.Writer) int {
	var agent, search, permissions, model, effort *string
	return sessionCommand("resume", func(f *flag.FlagSet) {
		agent = f.String("agent", "", "`NAME` of the agent whose conversations; the ID is then a conversation's")
		search = f.String("search", "", "`WORDS` of its name, folder, branch or messages")
		model = f.String("model", "", "`MODEL` to go on with, listed below; by default a session keeps its own")
		effort = f.String("effort", "", effortHelp)
		permissions = f.String("permissions", "", "permission `MODE` of a new session, with --agent: "+permissionHelp+"; a session that is resumed keeps its own")
	}, func(c *call) error {
		if len(c.tail) > 0 || len(c.args) > 1 {
			return errUsage
		}
		with := map[string]string{}
		for key, value := range map[string]string{"model": *model, "effort": *effort} {
			if value != "" {
				with[key] = value
			}
		}
		if len(c.args) == 0 {
			return c.chooseConversation(*agent, *search, *permissions, with)
		}
		id, err := c.one()
		if err != nil || *search != "" || *agent == "" && *permissions != "" {
			return errUsage
		}
		if *agent != "" {
			return c.resumeConversation(id, *agent, *permissions, with)
		}
		if len(with) == 0 {
			with = nil
		}
		_, err = c.resumed(sessionPath(id, "/resume"), with)
		return err
	})
}

// resumed returns the permission mode that the session has.
func (c *call) resumed(path string, body map[string]string) (string, error) {
	var got answer
	var in any // no body for no choice
	if body != nil {
		in = body
	}
	if err := c.do("POST", path, in, &got); err != nil {
		return "", err
	}
	switch {
	case got.AlreadyRunning && body["model"]+body["effort"] != "":
		fmt.Fprintln(c.stdout, "it runs already, so its model and effort were not changed")
	case got.AlreadyRunning:
		fmt.Fprintln(c.stdout, "it runs already")
	}
	fmt.Fprintln(c.stdout, got.AttachCommand)
	return string(got.Session.PermissionMode), nil
}

func (c *call) resumeConversation(id, agent, permissions string, with map[string]string) error {
	body := maps.Clone(with)
	body["agent"], body["permission_mode"] = agent, permissions
	mode, err := c.resumed("/api/conversations/"+url.PathEscape(id)+"/resume", body)
	if err == nil && permissions == "" && mode != "" {
		fmt.Fprintln(c.stdout, "permissions:", mode) // of the session, or the usual one
	}
	return err
}

// chooseConversation lists what matches. On a terminal the user then chooses one or searches on.
func (c *call) chooseConversation(agent, search, permissions string, with map[string]string) error {
	from := person()
	if *c.json {
		from = nil
	}
	var lines *bufio.Scanner
	if from != nil {
		lines = bufio.NewScanner(from)
		var err error
		if agent == "" {
			if agent, err = c.chooseAgent(lines); err != nil || agent == "" {
				return err
			}
		}
	}
	for {
		found, err := c.findConversations(agent, search)
		if err != nil {
			return err
		}
		c.listConversations(found.Items, found.More)
		if lines == nil {
			return nil
		}
		fmt.Fprint(c.stdout, "Number to resume, words to search for, or Enter to leave: ")
		if !lines.Scan() {
			return lines.Err()
		}
		text := strings.TrimSpace(lines.Text())
		if text == "" {
			return nil
		}
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(found.Items) {
			return c.resumeConversation(found.Items[n-1].ID, found.Agent, permissions, with)
		}
		search = text
	}
}

// chooseAgent asks which of the agents on this machine, when there are several. It is "" when the
// user leaves.
func (c *call) chooseAgent(lines *bufio.Scanner) (string, error) {
	var agents struct {
		Default string `json:"default"`
		Items   []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if _, err := c.ask("GET", "/api/agents", nil, &agents); err != nil {
		return "", err
	}
	switch len(agents.Items) {
	case 0:
		return "", errors.New("no agent is found on this machine")
	case 1:
		return agents.Items[0].Name, nil
	}
	for i, a := range agents.Items {
		fmt.Fprintf(c.stdout, "%d  %s\n", i+1, a.Name)
	}
	for {
		fmt.Fprintf(c.stdout, "Which agent? [%s] ", agents.Default)
		if !lines.Scan() {
			return "", lines.Err()
		}
		text := cmp.Or(strings.TrimSpace(lines.Text()), agents.Default)
		for i, a := range agents.Items {
			if text == a.Name || text == strconv.Itoa(i+1) {
				return a.Name, nil
			}
		}
	}
}

type foundConversations struct {
	Agent  string             `json:"agent"`
	Items  []api.Conversation `json:"items"`
	More   bool               `json:"more"`
	Unread int                `json:"unread"`
}

// findConversations asks until the daemon has looked at all of them.
func (c *call) findConversations(agent, search string) (found foundConversations, err error) {
	path := "/api/conversations?" + url.Values{"agent": {agent}, "q": {search}}.Encode()
	var raw json.RawMessage
	for range maxSearches {
		found = foundConversations{}
		if raw, err = c.ask("GET", path, nil, &found); err != nil {
			return found, err
		}
		if found.Unread == 0 {
			break
		}
	}
	return found, c.printJSON(raw)
}

// listConversations cleans every text again, since it goes to a terminal.
func (c *call) listConversations(items []api.Conversation, more bool) {
	if len(items) == 0 {
		fmt.Fprintln(c.stdout, "no conversation matches")
	}
	for i, one := range items {
		fmt.Fprintf(c.stdout, "%2d  %s  %s\n", i+1, one.UpdatedAt.In(time.Local).Format("2006-01-02 15:04"), shorten(chat.OneLine(cmp.Or(one.Title, one.First, one.Last))))
		place := chat.OneLine(one.Cwd)
		if one.Branch != "" {
			place += " (" + chat.OneLine(one.Branch) + ")"
		}
		fmt.Fprintf(c.stdout, "    %s%s\n    %s\n", place, stands(one), chat.OneLine(one.ID))
		if one.Title != "" && one.First != "" {
			fmt.Fprintf(c.stdout, "    first: %s\n", shorten(chat.OneLine(one.First)))
		}
		if one.Last != "" {
			fmt.Fprintf(c.stdout, "    last:  %s\n", shorten(chat.OneLine(one.Last)))
		}
	}
	if more {
		fmt.Fprintln(c.stdout, "and others: search for words to find them")
	}
}

// stands says what keeps a conversation from being resumed, or who has it.
func stands(one api.Conversation) string {
	switch {
	case one.Session != nil && one.Session.Live:
		return ", runs in session " + one.Session.ID
	case one.OpenElsewhere:
		return ", open in another terminal"
	case one.FolderGone:
		return ", its folder is gone"
	case one.Session != nil && one.Session.KeepsMode != "":
		return ", resumes with permissions " + string(one.Session.KeepsMode)
	}
	return ""
}

const shownText = 100

func shorten(text string) string {
	if runes := []rune(text); len(runes) > shownText {
		return string(runes[:shownText]) + "…"
	}
	return text
}
