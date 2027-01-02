package supervisor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/gateway"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	keyCommandTimeout = 10 * time.Second
	largerWindow      = "[1m]"
)

// offeredModels are those of the agent's program and, when the agent uses a gateway, those that the
// gateway serves. row says which files the agent has and where it is asked.
func (s *Supervisor) offeredModels(ctx context.Context, spec AgentSpec, row store.Session, query *harness.Query[[]harness.Model]) ([]harness.Model, error) {
	to, err := s.gatewayOf(ctx, spec, row)
	if err != nil {
		log.Printf("agent %s: its gateway is not known: %v", spec.Name, err)
	}
	asking := spec
	if to == nil && err == nil && spec.Harness == store.HarnessClaude && len(spec.Command) > 0 && spec.Env[harness.ClaudeDiscovery] == "" {
		// A wrapper can lead to a gateway that only the Claude below it knows.
		asking.Env = maps.Clone(spec.Env)
		if asking.Env == nil {
			asking.Env = map[string]string{}
		}
		asking.Env[harness.ClaudeDiscovery] = "1"
	}
	own, ownErr := askProgram(ctx, s, asking, row, query)
	if to == nil {
		if err != nil && spec.OtherProvider {
			return nil, err
		}
		return own, ownErr
	}
	served, err := gateway.Endpoint{URL: to.ModelsURL, Header: to.Header, Query: to.Query}.Models(ctx)
	if err == nil {
		if ownErr != nil {
			log.Printf("agent %s: only its gateway told its models: %v", spec.Name, ownErr)
		}
		return servedModels(own, served), nil
	}
	if spec.OtherProvider || ownErr != nil {
		return nil, errors.Join(err, ownErr) // the program's list is of its maker's models
	}
	log.Printf("agent %s: its gateway did not list its models, so those of the program are offered: %v", spec.Name, err)
	return own, nil
}

// servedModels are the program's models, by its names and with those that the gateway does not serve
// marked, and then the others of the gateway.
func servedModels(own []harness.Model, served []gateway.Model) []harness.Model {
	ids, names := map[string]bool{}, map[string]int{}
	for _, m := range served {
		ids[m.ID] = true
		names[m.Name]++
	}
	out, listed := []harness.Model{}, map[string]bool{}
	efforts := map[string][]string{}
	for _, m := range own {
		id := m.ID
		if m.Resolved != "" {
			id = strings.TrimSuffix(m.Resolved, largerWindow)
		}
		efforts[id] = m.Efforts
		switch {
		case m.ID == "default": // what runs without a choice
			out = append(out, m)
		case ids[id] || ids[m.ID]:
			out = append(out, m)
			listed[id], listed[m.ID] = true, true
		default:
			m.Unlisted = true
			out = append(out, m)
		}
	}
	for _, m := range served {
		if listed[m.ID] {
			continue
		}
		name := m.Name
		if name == "" || names[name] > 1 {
			name = m.ID
		}
		out = append(out, harness.Model{ID: m.ID, Name: name, Runs: name, Efforts: efforts[path.Base(m.ID)]})
	}
	return out
}

// gatewayOf is the endpoint that the agent is configured with, nil for its maker's.
func (s *Supervisor) gatewayOf(ctx context.Context, spec AgentSpec, row store.Session) (*harness.Gateway, error) {
	switch spec.Harness {
	case store.HarnessClaude:
		to := harness.ClaudeGateway(s.configDir(row), s.agentVariables(ctx, spec, harness.ClaudeGatewayNames))
		if to == nil || to.KeyCommand == "" {
			return to, nil
		}
		key, err := s.printedKey(ctx, spec, row, to.KeyCommand)
		if err != nil {
			return nil, err
		}
		with := to.WithKey(key)
		return &with, nil
	case store.HarnessCodex:
		provider, err := askProgram(ctx, s, spec, row, harness.CodexProviderQuery())
		if err != nil {
			return nil, err
		}
		return provider.Gateway(s.agentVariables(ctx, spec, provider.Names())), nil
	}
	return nil, nil
}

// agentVariables looks these up as the agent has them: its own, or else what the user's login shell
// exports. The shell is asked only when one is needed, and nothing of it is kept.
func (s *Supervisor) agentVariables(ctx context.Context, spec AgentSpec, names []string) func(string) string {
	own := s.ownVariables(spec)
	login := sync.OnceValue(func() map[string]string {
		found, _, err := loginshell.Variables(ctx, nil, names, profileTimeout)
		if err != nil {
			log.Printf("agent %s: the login shell did not answer, using the daemon's environment", spec.Name)
			found = map[string]string{}
			for _, name := range names {
				found[name] = os.Getenv(name)
			}
		}
		return found
	})
	return func(name string) string {
		if value, ok := own(name); ok {
			return value
		}
		return login()[name]
	}
}

// ownVariables looks up what the agent has whatever the login shell exports, ok when that settles it.
func (s *Supervisor) ownVariables(spec AgentSpec) func(string) (value string, ok bool) {
	return func(name string) (string, bool) {
		for _, own := range []map[string]string{spec.Secrets, spec.Env, s.cfg.Env} {
			if value, ok := own[name]; ok {
				return value, true
			}
		}
		return "", name == "" || slices.Contains(spec.Unset, name)
	}
}

// endpointMark tells one configuration of the agent's endpoint and key from another, without asking
// the login shell or Codex. It is a hash, since it is made of keys.
func (s *Supervisor) endpointMark(spec AgentSpec, row store.Session) string {
	hash := sha256.New()
	write := func(value any) {
		raw, _ := json.Marshal(value) // strings only
		hash.Write(append(raw, 0))
	}
	write([]any{spec.Command, spec.Env, spec.Secrets, spec.Unset})
	switch spec.Harness {
	case store.HarnessClaude:
		own := s.ownVariables(spec)
		write(harness.ClaudeGateway(s.configDir(row), func(name string) string {
			if value, ok := own(name); ok {
				return value
			}
			return "login:" + name
		}))
	case store.HarnessCodex:
		raw, _ := os.ReadFile(filepath.Join(s.configDir(row), "config.toml")) // without one there is nothing to tell
		hash.Write(raw)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// printedKey runs the command that the user's own settings name for the key, as the agent does.
func (s *Supervisor) printedKey(ctx context.Context, spec AgentSpec, row store.Session, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, keyCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir, cmd.Env = row.Cwd, s.askingEnv(spec, row)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	key := strings.TrimSpace(string(out))
	if err != nil || key == "" {
		return "", fmt.Errorf("supervisor: apiKeyHelper gave no key: %w", errors.Join(err, ctx.Err()))
	}
	return key, nil
}
