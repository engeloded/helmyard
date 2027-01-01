package doctor_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/doctor"
)

// answers is a daemon that gives each request its fixed answer.
type answers map[string]string

func (a answers) Do(_ context.Context, method, path string, _ any) (json.RawMessage, error) {
	if answer, ok := a[method+" "+path]; ok {
		return json.RawMessage(answer), nil
	}
	return json.RawMessage("{}"), nil
}

// The daemon can learn between two of doctor's requests that the agent went to another
// conversation. The first answer then still has the old id, and the second is of the new one.
func TestAnotherConversationIsNoticedAlsoWhenTheDaemonLearnsItLate(t *testing.T) {
	api := answers{
		"GET /api/diagnostics":           `{"agents":[{"name":"one","harness":"claude"}]}`,
		"POST /api/sessions":             `{"session":{"id":"s","session_id":"asked","state":"running"}}`,
		"GET /api/sessions/s":            `{"session":{"id":"s","session_id":"asked","state":"running"}}`,
		"GET /api/sessions/s/transcript": `{"found":true,"answered":true}`,
		"POST /api/sessions/s/kill":      `{"session":{"id":"s","session_id":"other","state":"dead"},"outcome":"completed"}`,
	}
	checks := doctor.Run(context.Background(), doctor.Options{
		API: api, Timing: quick, Confirm: func(context.Context) (bool, error) { return true, nil },
	})
	if c := find(t, checks, "agent one"); c.Level != doctor.Fail || !strings.Contains(c.Message, "--session-id") {
		t.Errorf("%+v", c)
	}
}
