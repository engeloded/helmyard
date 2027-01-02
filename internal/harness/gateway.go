package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Gateway is the endpoint that an agent uses instead of its maker's, as the agent itself is
// configured. It holds a key, so it is never logged or shown.
type Gateway struct {
	// ModelsURL is where it lists its models.
	ModelsURL string
	// Header has the names in their canonical form, so that none is there twice.
	Header, Query map[string]string
	// KeyCommand is a shell command that prints the key when nothing else has it.
	KeyCommand string
}

func (g *Gateway) set(name, value string) { g.Header[http.CanonicalHeaderKey(name)] = value }

// ClaudeDiscovery has Claude itself ask a gateway for its models. It takes only those with a name
// like its maker's, and often answers before it has them.
const ClaudeDiscovery = "CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY"

const (
	claudeBaseURL   = "ANTHROPIC_BASE_URL"
	claudeToken     = "ANTHROPIC_AUTH_TOKEN"
	claudeKey       = "ANTHROPIC_API_KEY"
	claudeHeaders   = "ANTHROPIC_CUSTOM_HEADERS"
	claudeMakerHost = "anthropic.com"
)

// ClaudeGatewayNames are the variables that ClaudeGateway looks up.
var ClaudeGatewayNames = []string{claudeBaseURL, claudeToken, claudeKey, claudeHeaders}

// claudeUserSettings is what the user's settings of Claude say about its variables.
type claudeUserSettings struct {
	Env       map[string]any `json:"env"`
	KeyHelper string         `json:"apiKeyHelper"`
}

func claudeSettings(configDir string) (settings claudeUserSettings) {
	if raw, err := os.ReadFile(filepath.Join(configDir, "settings.json")); err == nil {
		// Claude itself complains about a file that it cannot read.
		_ = json.Unmarshal(raw, &settings)
	}
	return settings
}

// variable looks one up as Claude has it, given those of its environment.
func (s claudeUserSettings) variable(env func(string) string) func(string) string {
	return func(name string) string {
		if value := s.Env[name]; value != nil {
			return fmt.Sprint(value)
		}
		return env(name)
	}
}

// ClaudeGateway is the endpoint of a Claude with these variables and the settings in this folder,
// which count more. It is nil when that is the maker's.
func ClaudeGateway(configDir string, env func(string) string) *Gateway {
	settings := claudeSettings(configDir)
	get := settings.variable(env)
	base := strings.TrimRight(get(claudeBaseURL), "/")
	if at, err := url.Parse(base); base == "" || err == nil && (at.Hostname() == claudeMakerHost || strings.HasSuffix(at.Hostname(), "."+claudeMakerHost)) {
		return nil
	}
	out := &Gateway{ModelsURL: base + "/v1/models", Header: map[string]string{"Anthropic-Version": "2023-06-01"}, Query: map[string]string{"limit": "1000"}}
	token, key := get(claudeToken), get(claudeKey)
	if token != "" {
		out.set("Authorization", "Bearer "+token)
	}
	if key != "" {
		out.set("X-Api-Key", key)
	}
	if token == "" && key == "" {
		out.KeyCommand = settings.KeyHelper
	}
	for line := range strings.Lines(get(claudeHeaders)) {
		if name, value, ok := strings.Cut(line, ":"); ok {
			out.set(strings.TrimSpace(name), strings.TrimSpace(value))
		}
	}
	return out
}

// WithKey is the gateway with what its KeyCommand printed, sent in both ways as Claude does.
func (g Gateway) WithKey(key string) Gateway {
	header := map[string]string{"Authorization": "Bearer " + key, "X-Api-Key": key}
	for name, value := range g.Header {
		header[name] = value
	}
	g.Header = header
	return g
}

// CodexProvider is the provider that a Codex uses, as Codex tells its configuration.
type CodexProvider struct {
	BaseURL    string            `json:"base_url"`
	EnvKey     string            `json:"env_key"`
	Token      string            `json:"experimental_bearer_token"`
	Headers    map[string]string `json:"http_headers"`
	EnvHeaders map[string]string `json:"env_http_headers"`
	Query      map[string]string `json:"query_params"`
	// Auth and Login are other ways to a key, with which Codex lists the models by itself.
	Auth  json.RawMessage `json:"auth"`
	Login bool            `json:"requires_openai_auth"`
}

// CodexProviderQuery asks Codex for its provider, which is zero when that is its maker's.
func CodexProviderQuery() *Query[CodexProvider] {
	return &Query[CodexProvider]{
		Argv:  []string{"codex", "app-server"},
		Input: codexInitialize + `{"id":2,"method":"config/read","params":{}}` + "\n",
		Read:  readCodexProvider,
	}
}

func readCodexProvider(line []byte) (CodexProvider, bool, error) {
	var answer struct {
		ID     json.RawMessage `json:"id"`
		Error  json.RawMessage `json:"error"`
		Result struct {
			Config struct {
				Provider  string                   `json:"model_provider"`
				Providers map[string]CodexProvider `json:"model_providers"`
			} `json:"config"`
		} `json:"result"`
	}
	// Neither its errors nor what is not understood is passed on: they can quote the file.
	if err := json.Unmarshal(line, &answer); err != nil {
		return CodexProvider{}, false, errors.New("harness: codex's configuration is not understood")
	}
	if string(answer.ID) != "2" {
		return CodexProvider{}, false, nil
	}
	if len(answer.Error) > 0 {
		return CodexProvider{}, false, errors.New("harness: codex does not tell its configuration")
	}
	return answer.Result.Config.Providers[answer.Result.Config.Provider], true, nil
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Names are the variables that Gateway looks up.
func (p CodexProvider) Names() (names []string) {
	add := func(name string) {
		if envName.MatchString(name) {
			names = append(names, name)
		}
	}
	add(p.EnvKey)
	for _, name := range p.EnvHeaders {
		add(name)
	}
	return names
}

// Gateway is the endpoint of the provider, nil when Codex is left to list its models by itself.
func (p CodexProvider) Gateway(env func(string) string) *Gateway {
	if p.BaseURL == "" || p.Login || len(p.Auth) > 0 && string(p.Auth) != "null" {
		return nil
	}
	out := &Gateway{ModelsURL: strings.TrimRight(p.BaseURL, "/") + "/models", Header: map[string]string{}, Query: p.Query}
	key := p.Token
	if p.EnvKey != "" {
		key = env(p.EnvKey)
	}
	if key != "" {
		out.set("Authorization", "Bearer "+key)
	}
	for name, value := range p.Headers {
		out.set(name, value)
	}
	for name, from := range p.EnvHeaders {
		if value := env(from); value != "" {
			out.set(name, value)
		}
	}
	return out
}
