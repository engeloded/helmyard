package agentconf

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

// claudeFiles are settings.json, which is changed here, and .claude.json, which Claude Code writes
// all the time and so changes by itself, when it is asked to.
type claudeFiles struct {
	dir, state string
	program    func() (Claude, error)
	catalog    Catalog
}

// ClaudeStatePath is where Claude Code keeps .claude.json: beside its folder, or in one that was named.
func ClaudeStatePath(home string, getenv func(string) string) string {
	if dir := getenv(harness.ConfigDirEnv(store.HarnessClaude)); dir != "" {
		return filepath.Join(dir, ".claude.json")
	}
	return filepath.Join(home, ".claude.json")
}

const denied = "deniedMcpServers"

// Agent is the tool that starts a subagent, and Task is its older name.
var agentTools = []string{"Agent", "Task"}

func (c claudeFiles) settings() string { return realPath(filepath.Join(c.dir, "settings.json")) }

type claudeNow struct {
	Agent
	raw  []byte
	mode fs.FileMode
	doc  map[string]any
}

func (c claudeFiles) read(ctx context.Context) Agent { return c.now(ctx).Agent }

func (c claudeFiles) now(ctx context.Context) claudeNow {
	path := c.settings()
	out := claudeNow{Agent: newAgent(store.HarnessClaude, path)}
	out.MCPPath = realPath(c.state)
	var err error
	if out.raw, out.mode, out.doc, err = hooks.ReadJSON(path); err != nil {
		out.Problem = "The file cannot be read as a plain JSON file. Repair it on the machine that runs SessionBay."
		return out
	}
	out.Models = c.models(ctx, out.doc)
	readValues(&out.Agent, store.HarnessClaude, out.doc, func(f Field, _ Spec) (any, bool) {
		switch f.ID {
		case idEffort:
			return c.effort(&out.Agent, out.doc), true
		case idSubagents:
			return subagents(&out.Agent, out.doc), true
		case idSandbox:
			value, _ := at(out.doc, []string{"sandbox", "enabled"})
			if on, ok := value.(bool); ok {
				return show(on), true
			}
		case "permissions":
			if value, _ := at(out.doc, []string{"permissions", "defaultMode"}); value == "manual" {
				return "default", true // the same by another name
			}
		}
		return nil, false
	})
	if _, set := out.doc["effortLevel"]; set {
		out.Notes = append(out.Notes, "The file also has effortLevel, which Claude Code uses only for older models.")
	}
	blocked, err := deniedNames(out.doc)
	if err != nil {
		out.Notes = append(out.Notes, "MCP servers cannot be turned on or off here: "+denied+" has an unexpected shape.")
	}
	_, _, state, err := hooks.ReadJSON(out.MCPPath)
	if err != nil {
		out.Notes = append(out.Notes, "The MCP servers in "+out.MCPPath+" cannot be read.")
	}
	out.MCP = serversOf(state["mcpServers"])
	for i := range out.MCP {
		name := out.MCP[i].Name
		entry, _ := serverAt(state, name)
		out.MCP[i].Blocked, out.MCP[i].Note = blockedByRule(out.doc, entry)
		out.MCP[i].On = !out.MCP[i].Blocked && !slices.Contains(blocked, name)
	}
	return out
}

// models are those of the catalog, each with the level that the file has for it.
func (c claudeFiles) models(ctx context.Context, doc map[string]any) []Model {
	models := modelsOf(ctx, c.catalog, store.HarnessClaude)
	for i, m := range models {
		models[i].Effort = levelOf(doc, m.resolved, m.Value)
		full, _ := resolve(models, m.Value)
		models[i].NoEffort = full == ""
	}
	return models
}

// levelOf is the level that the file has for the model, by the first of its names that has one.
func levelOf(doc map[string]any, names ...string) string {
	for _, name := range names {
		if value, _ := at(doc, []string{"modelSettings", name, "effortLevel"}); value != nil {
			level, _ := value.(string)
			return level
		}
	}
	return ""
}

var fullModel = regexp.MustCompile(`^(claude-[a-z0-9-]+?)(?:-\d{8})?(?:\[1m\])?$`)

// resolve is the full name of a model, under which Claude Code keeps its level.
func resolve(models []Model, model any) (full, given string) {
	given, _ = model.(string)
	if given == "" {
		given = "default"
	}
	for _, m := range models {
		if m.Value == given && m.resolved != "" {
			return m.resolved, given
		}
	}
	if m := fullModel.FindStringSubmatch(given); m != nil {
		return m[1], given
	}
	return "", given
}

func (c claudeFiles) effort(a *Agent, doc map[string]any) any {
	full, given := resolve(a.Models, doc["model"])
	if full == "" {
		return nil // Save says why it cannot be set
	}
	if level := levelOf(doc, full, given); level != "" {
		return level
	}
	return nil
}

// denyList is permissions.deny. ok is false when it is no list.
func denyList(doc map[string]any) (list []any, ok bool) {
	value, ok := at(doc, []string{"permissions", "deny"})
	if value == nil {
		return nil, ok
	}
	list, ok = value.([]any)
	return list, ok
}

func isAgentTool(rule any) bool {
	name, _ := rule.(string)
	return slices.Contains(agentTools, name)
}

func subagents(a *Agent, doc map[string]any) any {
	list, ok := denyList(doc)
	switch {
	case !ok:
		return "unknown" // which is no flag
	case slices.ContainsFunc(list, isAgentTool):
		return false
	}
	return nil
}

// deniedNames are the servers that the settings block by their names.
func deniedNames(doc map[string]any) ([]string, error) {
	value := doc[denied]
	list, ok := value.([]any)
	if value != nil && !ok {
		return nil, errors.New("agentconf: no list")
	}
	var out []string
	for _, entry := range list {
		if m, _ := entry.(map[string]any); len(m) == 1 {
			if name, ok := m["serverName"].(string); ok {
				out = append(out, name)
			}
		}
	}
	return out, nil
}

func (c claudeFiles) plan(ctx context.Context, change Change) ([]step, error) {
	if len(change.Set) == 0 && len(change.MCP) == 0 {
		return nil, nil
	}
	now := c.now(ctx)
	if now.Problem != "" {
		return nil, invalid("%s: %s", now.Path, now.Problem)
	}
	file := FilePlan{Harness: store.HarnessClaude, Path: now.Path}
	doc, err := c.set(&file, now, change.Set)
	if err != nil {
		return nil, err
	}
	if err := checkServers(now.MCP, change.MCP); err != nil {
		return nil, err
	}
	var own []step
	for _, server := range change.MCP {
		blocked, err := deniedNames(doc)
		if err != nil {
			return nil, invalid("%s has an unexpected shape: change it in the file", denied)
		}
		isBlocked := slices.Contains(blocked, server.Name)
		if server.Do == "add" || server.Do == "remove" {
			own = append(own, c.asked(now, server))
		}
		// A block that stays behind would hold for a later server of that name.
		if (server.Do == "off") != isBlocked {
			doc = block(doc, server.Name, server.Do == "off")
			verb := "unblock "
			if server.Do == "off" {
				verb = "block "
			}
			file.Lines = append(file.Lines, denied+": "+verb+server.Name)
		}
	}
	if len(file.Lines) == 0 {
		return own, nil
	}
	text, err := hooks.PatchJSON(now.raw, doc)
	if err != nil {
		return nil, err
	}
	first := step{FilePlan: file, revision: hashOf(now.raw), content: string(text), apply: func(context.Context) error {
		return replace(now.Path, now.raw, text, now.mode)
	}}
	return append([]step{first}, own...), nil
}

// set is the document with the settings changed, and tells the plan about them.
func (c claudeFiles) set(file *FilePlan, now claudeNow, set map[string]any) (map[string]any, error) {
	list, err := wants(now.Agent, store.HarnessClaude, set)
	if err != nil {
		return nil, err
	}
	doc := now.doc
	put := func(path []string, value any) {
		was, _ := at(doc, path)
		if was == value {
			return
		}
		doc = with(doc, path, value)
		file.Lines = append(file.Lines, lineOf(strings.Join(path, "."), was, value))
	}
	for _, w := range list {
		if risk := riskOf(w.Spec, w.now); risk != "" {
			file.Risks = append(file.Risks, risk)
		}
		switch w.ID {
		case idEffort: // the model comes before it
			full, given := resolve(now.Models, doc["model"])
			if full == "" {
				return nil, invalid("%s: Claude Code keeps it for each model by its full name, and %q is not known: choose another model or give its full name", w.Label, given)
			}
			if entry, ok := at(doc, []string{"modelSettings", full}); !ok || entry != nil && !isObject(entry) {
				return nil, invalid("modelSettings has an unexpected shape: change it in the file")
			}
			if given != full && w.now == nil {
				put([]string{"modelSettings", given, "effortLevel"}, nil)
			}
			put([]string{"modelSettings", full, "effortLevel"}, w.now)
		case idSubagents:
			if off := w.now == false; off != (w.was == false) {
				doc = denyAgents(doc, off)
				verb := "remove "
				if off {
					verb = "add "
				}
				file.Lines = append(file.Lines, "permissions.deny: "+verb+agentTools[0])
			}
		case idSandbox:
			value := w.now
			if value != nil {
				value = value == "true"
			}
			put(w.path, value)
		default:
			value := w.now
			if n, ok := value.(int); ok {
				value = json.Number(show(n))
			}
			put(w.path, value)
		}
	}
	return doc, nil
}

func isObject(value any) bool { _, ok := value.(map[string]any); return ok }

func listOrNone(list []any) any {
	if len(list) == 0 {
		return nil
	}
	return list
}

func denyAgents(doc map[string]any, off bool) map[string]any {
	list, _ := denyList(doc)
	list = slices.DeleteFunc(slices.Clone(list), isAgentTool)
	if off {
		list = append(list, agentTools[0])
	}
	return with(doc, []string{"permissions", "deny"}, listOrNone(list))
}

func block(doc map[string]any, name string, on bool) map[string]any {
	list, _ := doc[denied].([]any)
	list = slices.DeleteFunc(slices.Clone(list), func(entry any) bool {
		m, _ := entry.(map[string]any)
		return len(m) == 1 && m["serverName"] == name
	})
	if on {
		list = append(list, map[string]any{"serverName": name})
	}
	return with(doc, []string{denied}, listOrNone(list))
}

// asked has Claude Code itself add or remove a server: a running session may write the same file.
func (c claudeFiles) asked(now claudeNow, server ServerChange) step {
	file := FilePlan{Harness: store.HarnessClaude, Path: now.MCPPath, Lines: []string{"mcpServers." + server.Name + ": removed"}}
	if server.Do == "add" {
		file.Lines = []string{"mcpServers." + server.Name + ": " + show(server.entry(store.HarnessClaude))}
	}
	if risk := server.risk(); risk != "" {
		file.Risks = []string{risk}
	}
	return step{FilePlan: file, content: show(server), apply: func(ctx context.Context) error {
		program, err := c.program()
		if err != nil {
			return errors.New("the program claude itself is not found, and only it changes its MCP servers")
		}
		if _, err := hooks.Backup(now.MCPPath); err != nil {
			return err
		}
		if err := program.ChangeServer(ctx, c.dir, c.state, server); err != nil {
			return err
		}
		_, _, state, err := hooks.ReadJSON(realPath(c.state))
		if err != nil {
			return err
		}
		_, there := serverAt(state, server.Name)
		if there != (server.Do == "add") {
			return errors.New("Claude Code did not change its MCP servers in " + now.MCPPath)
		}
		return nil
	}}
}

func serverAt(state map[string]any, name string) (any, bool) {
	all, _ := state["mcpServers"].(map[string]any)
	entry, ok := all[name]
	return entry, ok
}
