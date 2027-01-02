package config

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

var ctx = context.Background()

// planted stands for a key, and must not show up where it should not.
var planted = "planted-" + strings.Repeat("0123456789", 2)

func TestResolve(t *testing.T) {
	t.Setenv("KEY", planted)
	t.Setenv("ANTHROPIC_API_KEY", planted)
	c := loaded(t, `agents:
  wrapped:
    harness: claude
    command: [~/bin/router, claude]
    models: [big]
  provider:
    harness: claude
    base_url: https://example.com/anthropic
    api_key: {env: KEY}
    models: [big, small]
  keyed:
    harness: claude
    api_key: {env: KEY}
  router:
    harness: claude
    base_url: https://example.com
  own-key:
    harness: claude
    base_url: https://example.com
    api_key: {env: ANTHROPIC_API_KEY}
  codex:
    harness: codex
    base_url: https://example.com/v1
    api_key: {env: KEY}
  local:
    harness: codex
    command: [wrap, codex]
    base_url: http://127.0.0.1:1/v1
`)
	options := []string{"-c", "model_provider=sessionbay", "-c", "model_providers.sessionbay.name=sessionbay",
		"-c", `model_providers.sessionbay.base_url="https://example.com/v1"`, "-c", "model_providers.sessionbay.env_key=SESSIONBAY_AGENT_KEY"}
	for _, tc := range []struct {
		name           string
		command, unset []string
		env, secrets   map[string]string
		harness        store.Harness
	}{
		{name: "wrapped", harness: store.HarnessClaude, command: []string{"/home/someone/bin/router", "claude"}},
		{name: "provider", harness: store.HarnessClaude, unset: []string{"ANTHROPIC_API_KEY"},
			env: map[string]string{"ANTHROPIC_BASE_URL": "https://example.com/anthropic", "ANTHROPIC_DEFAULT_OPUS_MODEL": "big",
				"ANTHROPIC_DEFAULT_SONNET_MODEL": "big", "ANTHROPIC_DEFAULT_HAIKU_MODEL": "big"},
			secrets: map[string]string{"ANTHROPIC_AUTH_TOKEN": planted}},
		{name: "keyed", harness: store.HarnessClaude, secrets: map[string]string{"ANTHROPIC_API_KEY": planted}},
		// The user's own key goes to another provider only when the agent says so.
		{name: "router", harness: store.HarnessClaude, unset: []string{"ANTHROPIC_API_KEY"},
			env: map[string]string{"ANTHROPIC_BASE_URL": "https://example.com"}},
		{name: "own-key", harness: store.HarnessClaude, env: map[string]string{"ANTHROPIC_BASE_URL": "https://example.com"},
			secrets: map[string]string{"ANTHROPIC_API_KEY": planted}},
		{name: "codex", harness: store.HarnessCodex, command: append([]string{"codex"}, options...),
			secrets: map[string]string{"SESSIONBAY_AGENT_KEY": planted}},
		{name: "local", harness: store.HarnessCodex, command: []string{"wrap", "codex", "-c", "model_provider=sessionbay",
			"-c", "model_providers.sessionbay.name=sessionbay", "-c", `model_providers.sessionbay.base_url="http://127.0.0.1:1/v1"`}},
	} {
		got, err := c.Resolve(ctx, tc.name)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if got.Name != tc.name || got.Harness != tc.harness || !slices.Equal(got.Command, tc.command) || !slices.Equal(got.Unset, tc.unset) ||
			!maps.Equal(got.Env, tc.env) || !maps.Equal(got.Secrets, tc.secrets) {
			t.Errorf("%s: command %q unset %q env %v secrets %v", tc.name, got.Command, got.Unset, got.Env, len(got.Secrets))
		}
	}
	if _, err := c.Resolve(ctx, "nobody"); err == nil {
		t.Error("an unknown agent resolved")
	}
	// What one caller changes does not reach the configuration.
	first, _ := c.Resolve(ctx, "wrapped")
	first.Command[0] = "other"
	if again, _ := c.Resolve(ctx, "wrapped"); again.Command[0] == "other" {
		t.Error("the command is shared")
	}
}

func file(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSecretRead(t *testing.T) {
	t.Setenv("SET", planted)
	t.Setenv("EMPTY", "")
	for _, tc := range []struct {
		name   string
		ref    SecretRef
		want   string
		reason string
	}{
		{name: "env", ref: SecretRef{Env: "SET"}, want: planted},
		{name: "env unset", ref: SecretRef{Env: "NOT_SET_ANYWHERE"}, reason: "not set"},
		{name: "env empty", ref: SecretRef{Env: "EMPTY"}, reason: "empty"},
		{name: "file", ref: SecretRef{File: file(t, planted+"\n", 0o600)}, want: planted},
		{name: "one newline", ref: SecretRef{File: file(t, "a\n\n", 0o400)}, want: "a\n"},
		{name: "crlf", ref: SecretRef{File: file(t, "a\r\n", 0o600)}, want: "a"},
		{name: "file readable by others", ref: SecretRef{File: file(t, planted, 0o644)}, reason: "private"},
		{name: "file missing", ref: SecretRef{File: "/no/such"}, reason: "no such file"},
		{name: "folder", ref: SecretRef{File: t.TempDir()}, reason: "regular"},
		{name: "file too large", ref: SecretRef{File: file(t, strings.Repeat("x", 65<<10), 0o600)}, reason: "larger"},
		{name: "file empty", ref: SecretRef{File: file(t, "\n", 0o600)}, reason: "empty"},
		{name: "command", ref: SecretRef{Command: []string{"echo", planted}}, want: planted},
		{name: "no shell", ref: SecretRef{Command: []string{"echo", "$HOME;x"}}, want: "$HOME;x"},
		{name: "command fails", ref: SecretRef{Command: []string{"sh", "-c", "echo " + planted + "; echo " + planted + " >&2; exit 3"}}, reason: "exit status 3"},
		{name: "command missing", ref: SecretRef{Command: []string{"/no/such"}}, reason: "no such file"},
		{name: "command too long", ref: SecretRef{Command: []string{"head", "-c", "70000", "/dev/zero"}}, reason: "larger"},
		{name: "command silent", ref: SecretRef{Command: []string{"true"}}, reason: "empty"},
		{name: "zero byte", ref: SecretRef{Command: []string{"head", "-c", "3", "/dev/zero"}}, reason: "zero byte"},
		{name: "nothing", reason: "no reference"},
	} {
		got, err := tc.ref.Read(ctx)
		if tc.reason == "" {
			if err != nil || got != tc.want {
				t.Errorf("%s: %q %v", tc.name, got, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), planted) || got != "" {
			t.Errorf("%s: %q %v, want %q", tc.name, got, err, tc.reason)
		}
	}
}

func TestSecretCommandTimesOut(t *testing.T) {
	old := secretTimeout
	secretTimeout = 100e6
	defer func() { secretTimeout = old }()
	_, err := (SecretRef{Command: []string{"sleep", "3003"}}).Read(ctx)
	if err == nil || !strings.Contains(err.Error(), "took longer") {
		t.Errorf("%v", err)
	}
}

func TestSecretErrorsNameAgentAndReference(t *testing.T) {
	c := loaded(t, "agents:\n  a:\n    harness: claude\n    api_key: {env: NOT_SET_ANYWHERE}\n")
	_, err := c.Resolve(ctx, "a")
	if err == nil || !strings.Contains(err.Error(), `"a"`) || !strings.Contains(err.Error(), "agents.a.api_key") {
		t.Errorf("%v", err)
	}
}

func TestPrintingShowsNoCommandArguments(t *testing.T) {
	c := loaded(t, "projects: {p: {tasks: {token: {command: [pass, show, "+planted+"]}}}}\nagents:\n  a:\n    harness: claude\n    api_key: {command: [echo, "+planted+"]}\n")
	for _, text := range []string{fmt.Sprintf("%+v", c), fmt.Sprintf("%v %+v", c.Projects, c.Agents), fmt.Sprintf("%+v", *c.Agents[0].APIKey), fmt.Sprintf("%#v", c.Projects["p"].Tasks.Token)} {
		if strings.Contains(text, planted) {
			t.Error(text)
		}
	}
}
