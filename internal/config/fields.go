package config

import (
	"encoding/json"
	"strings"
)

// Field describes one key of the file for a page. A * in the path stands for a name that the
// user chooses.
type Field struct {
	Path string `json:"path"`
	// Type is text, number, choice, flag, list, folder, folders, command, pattern, secret, prompt,
	// servers, or group, which only holds others.
	Type    string   `json:"type"`
	Choices []string `json:"choices,omitempty"`
	// Default is what holds without the key; it is left out where that depends on others, and
	// the description says on what.
	Default     json.RawMessage `json:"default,omitempty"`
	Description string          `json:"description"`
}

var recoveryChoices = []string{"resume", "continue", "ask", "off"}

var fields = []Field{
	{Path: "agents", Type: "group", Description: "What you can start, each under a name of your choice. Without any: plain claude and codex."},
	{Path: "agents.*.harness", Type: "choice", Choices: []string{"claude", "codex"}, Description: "Which program this is, or which one its wrapper starts. Required."},
	{Path: "agents.*.command", Type: "command", Description: "The program and its first arguments, run without a shell. By default the program's own name. Never put a secret here."},
	{Path: "agents.*.models", Type: "list", Description: "The models to choose from; the first is the default."},
	{Path: "agents.*.base_url", Type: "text", Description: "The address of another provider. By default the program's own."},
	{Path: "agents.*.api_key", Type: "secret", Description: "Where the provider's key is, never the key itself. It is read at each launch. A file needs chmod 600."},
	{Path: "default_agent", Type: "text", Description: "Chosen when none is named. By default the first one."},
	{Path: "shell", Type: "command", Description: "What a session without an agent runs. By default your login shell."},
	{Path: "projects", Type: "group", Description: "Folders to start in, each under a short name."},
	{Path: "projects.*.folder", Type: "folder", Description: "The main folder: where its sessions and tickets open."},
	{Path: "projects.*.folders", Type: "folders", Description: "More folders of the same project, such as other repositories. A session in any of them belongs to it."},
	{Path: "projects.*.tasks", Type: "group", Description: "Where the tickets of this project come from. Without it the project has none. It needs the main folder; the folders say which sessions are of the project."},
	{Path: "projects.*.tasks.mode", Type: "choice", Choices: []string{TasksOff, TasksJira, TasksGitHub, TasksBuiltin}, Default: json.RawMessage(`"off"`), Description: "Jira Cloud, GitHub Issues with the login of gh on this machine, or the boards of SessionBay Tasks in the folders of the project."},
	{Path: "projects.*.tasks.site", Type: "text", Description: "Such as https://company.atlassian.net."},
	{Path: "projects.*.tasks.cloud_id", Type: "text", Description: "Only a token with scopes needs it."},
	{Path: "projects.*.tasks.email", Type: "text", Description: "The account that the token is of."},
	{Path: "projects.*.tasks.token", Type: "secret", Description: "Where the token is, never the token itself. A file needs chmod 600."},
	{Path: "projects.*.tasks.my_tickets", Type: "text", Description: "The JQL query that finds them. By default those assigned to you that are not done, in the boards named here if there are any."},
	{Path: "projects.*.tasks.boards", Type: "list", Description: "What the page offers beside your own tickets: keys of Jira projects, such as AB, or repositories, such as owner/repo. GitHub needs at least one."},
	{Path: "projects.*.tasks.write", Type: "flag", Description: "Lets you change tickets, write comments and make new ones in Jira or on GitHub. Off, they are only read. SessionBay Tasks does not need it."},
	{Path: "projects.*.tasks.start_moves_ticket", Type: "flag", Description: "Moves a ticket to In Progress when you start a session from it. In Jira it needs write too. GitHub issues have no such status."},
	{Path: "projects.*.tasks.ticket_pattern", Type: "pattern", Description: "A regular expression that finds a key of this project's tickets. By default owner/repo#12 for GitHub, else the ticket_pattern of the whole file."},
	{Path: "actions", Type: "group", Description: "The buttons of a ticket, each under a name of your choice. The first that matches is the main one."},
	{Path: "actions.*.label", Type: "text", Description: "The button's text. By default the action's name."},
	{Path: "actions.*.for", Type: "group", Description: "Which tickets the action is for: all given conditions must hold. By default every ticket."},
	{Path: "actions.*.for.type", Type: "list", Description: "One of these ticket types."},
	{Path: "actions.*.for.project", Type: "list", Description: "One of these projects, by its name here, by its board, or by the part of the key before the number."},
	{Path: "actions.*.for.label", Type: "list", Description: "One of these labels."},
	{Path: "actions.*.for.status", Type: "list", Description: "One of these statuses."},
	{Path: "actions.*.prompt", Type: "prompt", Description: "You can edit it before the start. It takes {key}, {url}, {type}, {project} and {title}; by default it is {key}. Other people can write a ticket's title and type, so these could steer the agent."},
	{Path: "actions.*.prompt.claude", Type: "text", Description: "The prompt for Claude Code."},
	{Path: "actions.*.prompt.codex", Type: "text", Description: "The prompt for Codex."},
	{Path: "actions.*.agent", Type: "text", Description: "By default the default agent."},
	{Path: "actions.*.after_reboot", Type: "choice", Choices: recoveryChoices, Description: "What its sessions do after a reboot, where that differs from the others."},
	{Path: "group_by", Type: "list", Choices: []string{"epic", "ticket", "parent_session"}, Description: "The first that applies to a session counts."},
	{Path: "ticket_pattern", Type: "pattern", Description: "A regular expression that finds a ticket's key."},
	{Path: "permissions", Type: "choice", Choices: []string{"ask", "accept_edits", "plan", "auto", "yolo"}, Description: "What new agents do without asking. In Auto the agent has its actions reviewed instead of asking. Bypass permissions lets them do everything. Codex has other names for the modes."},
	{Path: "recovery", Type: "group", Description: "What happens to sessions after a reboot."},
	{Path: "recovery.default", Type: "choice", Choices: recoveryChoices, Description: "Resume reopens each session and waits for you. Resume and go on reopens it and tells the agent to carry on, which costs a model turn per session. Ask only offers to reopen it. Off leaves it closed. A shell opens anew in its folder, and is told nothing."},
	{Path: "recovery.prompt", Type: "text", Description: "What an agent that is to go on is asked to do, after the note that the host rebooted. One line; empty means the default."},
	{Path: "recovery.helpers", Type: "choice", Choices: []string{"with_parent", "resume"}, Description: "Helpers are sessions that an agent started. They come back with that session, or each by itself."},
	{Path: "alerts", Type: "group", Description: "How you are told that a session needs you, has finished or is paused."},
	{Path: "alerts.browser", Type: "flag", Description: "While SessionBay is open in a tab."},
	{Path: "alerts.phone", Type: "flag", Description: "To each device that turns it on, also while the page is closed. It needs an https address: one among the other addresses of Network, or that of Settings > Remote access."},
	{Path: "alerts.hide_titles", Type: "flag", Description: "Web push then says only that a session needs you, has finished or has stopped, what happened to a pull request, or that a device logged in, without names, questions, titles or folders."},
	{Path: "alerts.seen_within_minutes", Type: "number", Description: "A finished turn counts as seen when its page is visible and you have typed, clicked, touched or scrolled there within this many minutes. With 0, a visible page is enough."},
	{Path: "alerts.ntfy", Type: "group", Description: "Alerts through ntfy, to the ntfy app on your phone. Off unless you turn it on."},
	{Path: "alerts.ntfy.enabled", Type: "flag", Description: "Sends each alert to the ntfy app on your phone, with the session's name and a link."},
	{Path: "alerts.ntfy.include_text", Type: "flag", Description: "What it asked or said, shortened. This text goes to the ntfy server."},
	{Path: "alerts.ntfy.server", Type: "text", Description: "ntfy.sh, or one of your own."},
	{Path: "alerts.ntfy.topic", Type: "text", Description: "Subscribe to it in the app. On a public server anyone who knows it can read it, so keep it long and random."},
	{Path: "alerts.ntfy.token_env", Type: "text", Description: "The name of the variable that holds the access token, never the token itself. Only a protected topic needs it."},
	{Path: "alerts.ntfy.priority", Type: "group", Description: "ntfy's priority of each kind of alert."},
	{Path: "alerts.ntfy.priority.needs_you", Type: "choice", Choices: NtfyPriorities, Description: "When an agent asks you something, or a device logs in."},
	{Path: "alerts.ntfy.priority.finished", Type: "choice", Choices: NtfyPriorities, Description: "When an agent has finished its turn."},
	{Path: "alerts.ntfy.priority.limit", Type: "choice", Choices: NtfyPriorities, Description: "When a usage or rate limit stops a session."},
	{Path: "theme", Type: "group", Description: "How the pages look."},
	{Path: "theme.palette", Type: "choice", Choices: PaletteChoices, Description: "The colours, by day and by night."},
	{Path: "theme.clock", Type: "flag", Description: "Shows the time and the date at the top of the home page."},
	{Path: "terminal", Type: "group", Description: "The terminals of the sessions."},
	{Path: "terminal.view", Type: "choice", Choices: []string{string(TerminalViewOwn), string(TerminalViewTmux)}, Description: "SessionBay's own terminal keeps the history in the browser, to scroll, select and search. Tmux shows what a tmux client draws, as before."},
	{Path: "terminal.history_limit", Type: "number", Description: "The lines of history that each session keeps, from 2000 to 1000000. A higher limit of your own tmux.conf stays. Counts for new sessions only: one that runs keeps its old limit."},
	{Path: "terminal.agent_screen", Type: "choice", Choices: []string{string(AgentScreenNormal), string(AgentScreenAgent)}, Description: "Normal starts Claude Code and Codex on the normal screen, so that the terminal can scroll, select and search what they wrote. Agent leaves that to them. Counts for agents started from then on: one that runs keeps its screen. What you set for an agent yourself wins."},
	{Path: "updates", Type: "group", Description: "New releases."},
	{Path: "updates.check", Type: "flag", Description: "Asks GitHub every few hours for a new release and tells you. It sends nothing about you or this machine, and installs nothing until you say so."},
	{Path: "updates.codex", Type: "flag", Description: "Lets Codex check for its own new version at its start. Off by default, since accepting that update inside a session closes it: update with codex update. Only for sessions that SessionBay starts; nothing is written into Codex's config."},
	{Path: "hook_folders", Type: "folders", Description: "Sessions that you start outside the app are reported when they are in one of these."},
	{Path: "listen", Type: "text", Description: "The IP address and port that the app is served at."},
	{Path: "public_url", Type: "text", Description: "What links in alerts open. Without it: the first of the other addresses of Network, else the address of Settings > Remote access, else the one SessionBay is served at."},
	{Path: "allowed_origins", Type: "list", Description: "Other web addresses that you open this app at, besides the one it is served at, such as https://sessionbay.example.com from a tunnel or a proxy. Whoever logs in there can start programs as you."},
}

// Fields describes every key of the file, in the order a page shows them.
func Fields() []Field {
	raw, err := json.Marshal(defaults().Settings())
	var all map[string]any
	if err == nil {
		err = json.Unmarshal(raw, &all)
	}
	out := make([]Field, len(fields))
	for i, f := range fields {
		out[i] = f
		if err == nil && f.Type != "group" && f.Type != "secret" && f.Path != "default_agent" && !strings.Contains(f.Path, "*") {
			out[i].Default = lookUp(all, f.Path)
		}
	}
	return out
}

func lookUp(all map[string]any, path string) json.RawMessage {
	var value any = all
	for key := range strings.SplitSeq(path, ".") {
		group, _ := value.(map[string]any)
		value = group[key]
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return raw
}
