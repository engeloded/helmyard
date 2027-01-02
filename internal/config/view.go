package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/store"
)

// Settings is the configuration with its defaults filled in, for a page that shows it. The
// names are those of the file. Agents, projects and actions are lists here, in the file's order,
// since the order counts. Of a secret it has the reference and never the value.
type Settings struct {
	Agents         []AgentSettings      `json:"agents"`
	DefaultAgent   string               `json:"default_agent"`
	Shell          []string             `json:"shell"`
	Projects       []ProjectSettings    `json:"projects"`
	Actions        []ActionSettings     `json:"actions"`
	GroupBy        []string             `json:"group_by"`
	TicketPattern  string               `json:"ticket_pattern"`
	Permissions    store.PermissionMode `json:"permissions"`
	Recovery       RecoverySettings     `json:"recovery"`
	Alerts         AlertSettings        `json:"alerts"`
	Theme          ThemeSettings        `json:"theme"`
	Updates        UpdateSettings       `json:"updates"`
	Terminal       TerminalSettings     `json:"terminal"`
	HookFolders    []string             `json:"hook_folders"`
	Listen         string               `json:"listen"`
	AllowedOrigins []string             `json:"allowed_origins"`
	PublicURL      string               `json:"public_url"`
}

// AgentSettings is one agent.
type AgentSettings struct {
	Name    string          `json:"name"`
	Harness store.Harness   `json:"harness"`
	Command []string        `json:"command"`
	Models  []string        `json:"models"`
	BaseURL string          `json:"base_url"`
	APIKey  *SecretSettings `json:"api_key"`
}

// SecretSettings says where a secret is. One field is set.
type SecretSettings struct {
	Env     string   `json:"env,omitempty"`
	File    string   `json:"file,omitempty"`
	Command []string `json:"command,omitempty"`
}

// TaskSettings says where tickets come from.
type TaskSettings struct {
	Mode      string          `json:"mode"`
	Site      string          `json:"site"`
	CloudID   string          `json:"cloud_id"`
	Email     string          `json:"email"`
	Token     *SecretSettings `json:"token"`
	MyTickets string          `json:"my_tickets"`
	Boards    []string        `json:"boards"`
	Write     bool            `json:"write"`
	// StartMoves moves a ticket when a session is started from it.
	StartMoves bool `json:"start_moves_ticket"`
	// TicketPattern is null while the project has no tickets and the file names none.
	TicketPattern *string `json:"ticket_pattern"`
}

// ProjectSettings is a folder to work in, with the source of its tickets.
type ProjectSettings struct {
	Name    string       `json:"name"`
	Folder  string       `json:"folder"`
	Folders []string     `json:"folders"`
	Tasks   TaskSettings `json:"tasks"`
}

// ActionSettings is one action.
type ActionSettings struct {
	Name        string                   `json:"name"`
	Label       string                   `json:"label"`
	For         MatchSettings            `json:"for"`
	Prompt      map[store.Harness]string `json:"prompt"`
	Agent       string                   `json:"agent"`
	AfterReboot store.Recovery           `json:"after_reboot"`
}

// MatchSettings says which tickets an action is for.
type MatchSettings struct {
	Type    []string `json:"type"`
	Project []string `json:"project"`
	Label   []string `json:"label"`
	Status  []string `json:"status"`
}

// RecoverySettings is what happens after a reboot.
type RecoverySettings struct {
	Default store.Recovery   `json:"default"`
	Helpers recovery.Helpers `json:"helpers"`
	Prompt  string           `json:"prompt"`
}

// AlertSettings is how the user is told.
type AlertSettings struct {
	Browser           bool `json:"browser"`
	Phone             bool `json:"phone"`
	HideTitles        bool `json:"hide_titles"`
	SeenWithinMinutes int  `json:"seen_within_minutes"`
	Ntfy              Ntfy `json:"ntfy"`
}

// ThemeSettings is how the pages look.
type ThemeSettings struct {
	Palette string `json:"palette"`
	Clock   bool   `json:"clock"`
}

// UpdateSettings is whether the app looks for its own new releases, and Codex for those of itself.
type UpdateSettings struct {
	Check bool `json:"check"`
	Codex bool `json:"codex"`
}

// TerminalSettings is how the sessions' terminals work.
type TerminalSettings struct {
	View         TerminalView `json:"view"`
	HistoryLimit int          `json:"history_limit"`
	AgentScreen  AgentScreen  `json:"agent_screen"`
}

// some is a copy that JSON shows as a list, also when it is empty.
func some(list []string) []string { return append([]string{}, list...) }

func (s SecretRef) settings() *SecretSettings {
	if s.Env == "" && s.File == "" && len(s.Command) == 0 {
		return nil
	}
	return &SecretSettings{Env: s.Env, File: s.File, Command: slices.Clone(s.Command)}
}

func (t Tasks) settings() TaskSettings {
	out := TaskSettings{Mode: t.Mode, Site: t.Site, CloudID: t.CloudID, Email: t.Email, Token: t.Token.settings(), MyTickets: t.MyTickets, Boards: some(t.Boards), Write: t.Write, StartMoves: t.StartMoves}
	if t.Pattern != nil {
		out.TicketPattern = new(t.Pattern.String())
	}
	return out
}

// Settings is the configuration as a page shows it.
func (c *Config) Settings() Settings {
	out := Settings{
		Agents: []AgentSettings{}, DefaultAgent: c.DefaultAgent, Shell: some(c.Shell), Projects: []ProjectSettings{}, Actions: []ActionSettings{},
		GroupBy: some(c.GroupBy), TicketPattern: c.TicketPattern.String(), Permissions: c.Permissions,
		Recovery: RecoverySettings(c.Recovery), Alerts: AlertSettings(c.Alerts), Theme: ThemeSettings(c.Theme), Updates: UpdateSettings(c.Updates),
		Terminal:    TerminalSettings(c.Terminal),
		HookFolders: some(c.HookFolders), Listen: c.Listen, AllowedOrigins: some(c.AllowedOrigins), PublicURL: c.PublicURL,
	}
	for _, a := range c.Agents {
		one := AgentSettings{Name: a.Name, Harness: a.Harness, Command: some(a.Command), Models: some(a.Models), BaseURL: a.BaseURL}
		if len(one.Command) == 0 {
			one.Command = []string{string(a.Harness)}
		}
		if a.APIKey != nil {
			one.APIKey = a.APIKey.settings()
		}
		out.Agents = append(out.Agents, one)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Projects)) {
		out.Projects = append(out.Projects, ProjectSettings{name, c.Projects[name].Folder, some(c.Projects[name].Folders), c.Projects[name].Tasks.settings()})
	}
	for _, a := range c.Actions {
		out.Actions = append(out.Actions, ActionSettings{
			Name: a.Name, Label: a.Label, Prompt: maps.Clone(a.Prompt), Agent: a.Agent, AfterReboot: a.AfterReboot,
			For: MatchSettings{some(a.For.Type), some(a.For.Project), some(a.For.Label), some(a.For.Status)},
		})
	}
	return out
}

// Changed names the settings at the top of the file that differ between two configurations,
// sorted. Comments and defaults that are written out make no difference.
func Changed(a, b *Config) ([]string, error) {
	var parts [2]map[string]json.RawMessage
	for i, c := range []*Config{a, b} {
		raw, err := json.Marshal(c.Settings())
		if err == nil {
			err = json.Unmarshal(raw, &parts[i])
		}
		if err != nil {
			return nil, fmt.Errorf("config: compare: %w", err)
		}
	}
	out := []string{}
	for _, key := range slices.Sorted(maps.Keys(parts[0])) {
		if !bytes.Equal(parts[0][key], parts[1][key]) {
			out = append(out, key)
		}
	}
	return out, nil
}
