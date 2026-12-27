package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestClaudeGatewayHeadersAndNull(t *testing.T) {
	dir := t.TempDir()
	settings := `{"env":{"ANTHROPIC_BASE_URL":"https://gateway.example","ANTHROPIC_AUTH_TOKEN":"tok","ANTHROPIC_API_KEY":null,"ANTHROPIC_CUSTOM_HEADERS":"authorization: Team mine\nx-team: blue"}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	got := ClaudeGateway(dir, func(string) string { return "" })
	want := map[string]string{"Authorization": "Team mine", "X-Team": "blue", "Anthropic-Version": "2023-06-01"}
	if got == nil || !reflect.DeepEqual(got.Header, want) {
		t.Errorf("%+v", got)
	}
	with := Gateway{Header: map[string]string{"X-Api-Key": "own"}}.WithKey("printed")
	if want := map[string]string{"Authorization": "Bearer printed", "X-Api-Key": "own"}; !reflect.DeepEqual(with.Header, want) {
		t.Errorf("%+v", with)
	}
}

func TestCodexGatewayHeaders(t *testing.T) {
	p := CodexProvider{BaseURL: "https://gateway.example/v1/", Token: "tok", Headers: map[string]string{"authorization": "Team mine", "x-team": "blue"}, EnvHeaders: map[string]string{"X-TEAM": "TEAM"}}
	got := p.Gateway(func(string) string { return "red" })
	if want := map[string]string{"Authorization": "Team mine", "X-Team": "red"}; got == nil || !reflect.DeepEqual(got.Header, want) {
		t.Errorf("%+v", got)
	}
}
