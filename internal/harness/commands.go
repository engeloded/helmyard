package harness

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/store"
)

// Command is something the user can call by its name in a message.
type Command struct {
	// Name starts with the sign it is called with, such as "/compact".
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Hint says what can follow the name.
	Hint string `json:"hint,omitempty"`
	// Skill says that it is no part of the program.
	Skill bool `json:"skill,omitempty"`
	// Rule, Loses and Shows are how Chat treats it, see CommandRules.
	Rule  CommandRule `json:"rule,omitempty"`
	Loses bool        `json:"loses,omitempty"`
	Shows bool        `json:"shows,omitempty"`
}

// Query asks an agent's own program for something, in the directory it runs in. It asks no model.
type Query[T any] struct {
	Argv []string
	// Input is all the program has to be told. It ends when its input does.
	Input string
	// Read looks for the answer in one line of its output.
	Read func(line []byte) (answer T, found bool, err error)
}

// CommandQuery asks which commands the program has.
type CommandQuery = Query[[]Command]

// Commands is how to ask an agent for its commands.
func Commands(h store.Harness) *CommandQuery {
	if h == store.HarnessCodex {
		return codexCommands()
	}
	return claudeCommands()
}

// claudeCommands asks for what the user can type, built-in commands and skills only the user may
// call included. Hooks and MCP servers are left out: they have none, and take time.
func claudeCommands() *CommandQuery {
	return &CommandQuery{Argv: claudeQuery, Input: claudeInitialize, Read: readClaudeCommands}
}

// claudeAsk runs Claude for its answers about itself, claudeQuery without the user's hooks, and
// claudeInitialize asks what it offers.
var (
	claudeAsk = []string{"claude", "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--no-session-persistence", "--strict-mcp-config"}
	claudeQuery = append(slices.Clone(claudeAsk), "--settings", `{"disableAllHooks":true}`)
)

const claudeInitialize = `{"type":"control_request","request_id":"commands","request":{"subtype":"initialize"}}` + "\n"

func readClaudeCommands(line []byte) ([]Command, bool, error) {
	var answer struct {
		Type     string `json:"type"`
		Response struct {
			Error    string `json:"error"`
			Response struct {
				Commands []struct {
					Name         string `json:"name"`
					Description  string `json:"description"`
					ArgumentHint string `json:"argumentHint"`
					Builtin      bool   `json:"builtin"`
				} `json:"commands"`
			} `json:"response"`
		} `json:"response"`
	}
	if err := json.Unmarshal(line, &answer); err != nil {
		return nil, false, fmt.Errorf("harness: claude's commands: %w", err)
	}
	if answer.Type != "control_response" {
		return nil, false, nil
	}
	if answer.Response.Error != "" {
		return nil, false, fmt.Errorf("harness: claude's commands: %s", answer.Response.Error)
	}
	commands := []Command{}
	for _, c := range answer.Response.Response.Commands {
		if c.Name == "" || strings.HasPrefix(c.Name, "__") { // its own
			continue
		}
		commands = append(commands, Command{Name: "/" + c.Name, Description: c.Description, Hint: c.ArgumentHint, Skill: !c.Builtin})
	}
	return commands, true, nil
}

// codexCommands asks for the skills. Codex does not tell its built-in commands.
func codexCommands() *CommandQuery {
	return &CommandQuery{
		Argv:  []string{"codex", "app-server"},
		Input: codexInitialize + `{"id":2,"method":"skills/list","params":{}}` + "\n",
		Read:  readCodexCommands,
	}
}

// codexInitialize comes before any other question to Codex's server.
const codexInitialize = `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"sessionbay","version":"0"}}}` + "\n" +
	`{"method":"initialized"}` + "\n"

func readCodexCommands(line []byte) ([]Command, bool, error) {
	var answer struct {
		ID    json.RawMessage `json:"id"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result struct {
			Data []struct {
				Skills []struct {
					Name        string `json:"name"`
					Description string `json:"description"`
					Enabled     bool   `json:"enabled"`
				} `json:"skills"`
			} `json:"data"`
		} `json:"result"`
	}
	if err := json.Unmarshal(line, &answer); err != nil {
		return nil, false, fmt.Errorf("harness: codex's skills: %w", err)
	}
	if answer.Error != nil {
		return nil, false, fmt.Errorf("harness: codex's skills: %s", answer.Error.Message)
	}
	if string(answer.ID) != "2" {
		return nil, false, nil
	}
	commands := []Command{}
	for _, d := range answer.Result.Data {
		for _, s := range d.Skills {
			if s.Enabled {
				commands = append(commands, Command{Name: "$" + s.Name, Description: s.Description, Skill: true})
			}
		}
	}
	return commands, true, nil
}
