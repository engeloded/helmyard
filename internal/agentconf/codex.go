package agentconf

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

// codexFiles is config.toml. Codex reads and writes it itself, through its app-server: it keeps the
// rest of the file, checks what it is given, and refuses when the file changed meanwhile.
type codexFiles struct {
	dir     string
	program func() (hooks.Codex, error)
	catalog Catalog
}

type codexNow struct {
	Agent
	version string
}

func (c codexFiles) file() string { return filepath.Join(c.dir, "config.toml") }

func (c codexFiles) read(ctx context.Context) Agent { return c.now(ctx).Agent }

func (c codexFiles) now(ctx context.Context) codexNow {
	out := codexNow{Agent: newAgent(store.HarnessCodex, realPath(c.file()))}
	if _, err := os.Stat(c.dir); errors.Is(err, os.ErrNotExist) {
		return out // Codex has not run yet, and starts only with its folder
	}
	program, err := c.program()
	if err != nil {
		out.Problem = "The program codex itself is not found, and only it changes this file."
		return out
	}
	var doc map[string]any
	err = program.Talk(ctx, c.dir, func(ask hooks.Ask) error {
		out.version, doc, err = codexLayer(ask)
		return err
	})
	if err != nil {
		out.Problem = "Codex cannot read this file" + lineIn(err) + ", or this version cannot tell its configuration. Start codex on the machine that runs SessionBay to see more."
		return out
	}
	out.Models = modelsOf(ctx, c.catalog, store.HarnessCodex)
	readValues(&out.Agent, store.HarnessCodex, doc, func(f Field, s Spec) (any, bool) {
		if f.ID == idSandbox && doc["default_permissions"] != nil {
			out.ByHand[f.ID] = "default_permissions is set, which does not go with sandbox_mode. Change it in the file."
			return nil, true
		}
		return nil, false
	})
	out.MCP = serversOf(doc["mcp_servers"])
	for i, server := range out.MCP {
		if value, _ := at(doc, []string{"mcp_servers", server.Name, "enabled"}); value == false {
			out.MCP[i].On = false
		}
	}
	return out
}

var lineNumber = regexp.MustCompile(`config\.toml:(\d+)`)

// lineIn is the line that Codex's reason names. The reason itself can hold what stands there.
func lineIn(err error) string {
	if m := lineNumber.FindStringSubmatch(err.Error()); m != nil {
		return " (line " + m[1] + ")"
	}
	return ""
}

// codexLayer is the user's own file and its version, without what other places add.
func codexLayer(ask hooks.Ask) (version string, doc map[string]any, err error) {
	var got struct {
		Layers []struct {
			Name struct {
				Type    string  `json:"type"`
				Profile *string `json:"profile"`
			} `json:"name"`
			Version string          `json:"version"`
			Config  json.RawMessage `json:"config"`
		} `json:"layers"`
	}
	if err := ask("config/read", map[string]any{"includeLayers": true}, &got); err != nil {
		return "", nil, err
	}
	for _, layer := range got.Layers {
		if layer.Name.Type != "user" || layer.Name.Profile != nil || layer.Version == "" {
			continue
		}
		decoder := json.NewDecoder(bytes.NewReader(layer.Config))
		decoder.UseNumber()
		if err := decoder.Decode(&doc); err != nil {
			return "", nil, errors.New("agentconf: Codex's answer is not understood")
		}
		return layer.Version, doc, nil
	}
	return "", nil, errors.New("agentconf: Codex does not tell its configuration")
}

type codexEdit struct {
	KeyPath  string `json:"keyPath"`
	Value    any    `json:"value"`
	Strategy string `json:"mergeStrategy"`
}

func (c codexFiles) plan(ctx context.Context, change Change) ([]step, error) {
	if len(change.Set) == 0 && len(change.MCP) == 0 {
		return nil, nil
	}
	now := c.now(ctx)
	if now.Problem != "" {
		return nil, invalid("%s: %s", now.Path, now.Problem)
	}
	list, err := wants(now.Agent, store.HarnessCodex, change.Set)
	if err != nil {
		return nil, err
	}
	if err := checkServers(now.MCP, change.MCP); err != nil {
		return nil, err
	}
	file := FilePlan{Harness: store.HarnessCodex, Path: now.Path}
	var edits []codexEdit
	clears := false
	put := func(key string, value any, line string) {
		edits = append(edits, codexEdit{key, value, "replace"})
		file.Lines = append(file.Lines, line)
		clears = clears || value == nil
	}
	for _, w := range list {
		if w.was == w.now {
			continue
		}
		key := strings.Join(w.path, ".")
		put(key, w.now, lineOf(key, w.was, w.now))
		if risk := riskOf(w.Spec, w.now); risk != "" {
			file.Risks = append(file.Risks, risk)
		}
	}
	for _, server := range change.MCP {
		key := "mcp_servers." + server.Name
		switch server.Do {
		case "add":
			entry := server.entry(store.HarnessCodex)
			put(key, entry, key+": "+show(entry))
		case "remove":
			put(key, nil, key+": removed")
		default:
			if on := server.Do == "on"; on != isOn(now.MCP, server.Name) {
				put(key+".enabled", on, key+".enabled: "+show(!on)+" → "+show(on))
			}
		}
		if risk := server.risk(); risk != "" {
			file.Risks = append(file.Risks, risk)
		}
	}
	if len(edits) == 0 {
		return nil, nil
	}
	if clears {
		file.Notes = []string{"Codex also takes out a comment that stands right above a line that goes."}
	}
	return []step{{FilePlan: file, revision: now.version, content: show(edits), apply: func(ctx context.Context) error {
		return c.write(ctx, now.version, edits)
	}}}, nil
}

func isOn(servers []Server, name string) bool {
	for _, s := range servers {
		if s.Name == name {
			return s.On
		}
	}
	return false
}

func (c codexFiles) write(ctx context.Context, version string, edits []codexEdit) error {
	program, err := c.program()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	return program.Talk(ctx, c.dir, func(ask hooks.Ask) error {
		now, doc, err := codexLayer(ask)
		if err != nil {
			return errors.New("Codex cannot read its configuration")
		}
		if version == "" && len(doc) == 0 {
			version = now // its folder was not there yet
		}
		if now != version {
			return ErrChanged
		}
		if _, err := hooks.Backup(realPath(c.file())); err != nil {
			return err
		}
		if ask("config/batchWrite", map[string]any{"edits": edits, "expectedVersion": version}, nil) == nil {
			return nil
		}
		// The reason can hold what stands in the file, so only what is known is said.
		if now, _, err := codexLayer(ask); err == nil && now != version {
			return ErrChanged
		}
		return errors.New("Codex refused the change of " + c.file() + ", and nothing was written there")
	})
}
