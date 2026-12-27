package doctor

import (
	"slices"
	"testing"
)

func TestTheVariablesOfOneClaudeSessionAreNotNamed(t *testing.T) {
	got := Names([]string{
		"CLAUDE_CODE_SESSION_ID=1", "CLAUDE_CODE_CHILD_SESSION=1", "CLAUDE_CODE_ENTRYPOINT=cli", "CLAUDE_CODE_EXECPATH=/x",
		"CLAUDE_CODE_MESSAGING_SOCKET=/s", "CLAUDE_CODE_SESSION_ATTENDED=1", "CLAUDE_CODE_SSE_PORT=1",
		"CLAUDE_CODE_USE_BEDROCK=1", "CLAUDE_CODE_OAUTH_TOKEN=t", "CLAUDE_CODE_MAX_OUTPUT_TOKENS=1", "ANTHROPIC_BASE_URL=u",
	}, nil)
	want := []string{"ANTHROPIC_BASE_URL", "CLAUDE_CODE_MAX_OUTPUT_TOKENS", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK"}
	if !slices.Equal(got, want) {
		t.Error(got)
	}
}
