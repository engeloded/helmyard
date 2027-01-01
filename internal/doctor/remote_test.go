package doctor_test

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/service"
)

// remoteAnswers is a daemon of which only the answer about the remote access counts.
type remoteAnswers struct {
	answers
	err error
}

func (a remoteAnswers) Do(ctx context.Context, method, path string, in any) (json.RawMessage, error) {
	if path == "/api/remote" && a.err != nil {
		return nil, a.err
	}
	return a.answers.Do(ctx, method, path, in)
}

func TestRemoteAccess(t *testing.T) {
	restart := "systemctl --user restart sessionbay"
	if runtime.GOOS == "darwin" {
		restart = service.LaunchdRestart
	}
	for _, c := range []struct {
		name, answer string
		err          error
		level        doctor.Level
		said, fix    string
	}{
		{name: "nothing", answer: `{"way":"","in_force":true}`},
		{name: "removed, not restarted", answer: `{"way":"","in_force":false}`, level: doctor.Warn, said: "stays in force", fix: restart},
		{name: "an older daemon", err: &client.Refusal{Status: 404, Message: "not found"}},
		{name: "no answer", err: errors.New("it broke"), level: doctor.Warn, said: "it broke"},
		{name: "in force", answer: `{"way":"other","origin":"https://h.example.com","in_force":true}`,
			level: doctor.OK, said: "https://h.example.com"},
		{name: "not in force", answer: `{"way":"other","origin":"https://h.example.com","restart":{"available":true}}`,
			level: doctor.Warn, said: "restart", fix: restart},
		{name: "by hand", answer: `{"way":"other","origin":"https://h.example.com","restart":{"how":"start serve again"}}`,
			level: doctor.Warn, said: "restart", fix: "start serve again"},
		{name: "a warning", answer: `{"way":"tailscale","origin":"https://h.example.com","in_force":true,"warning":"Funnel \u001b[2Jis on"}`,
			level: doctor.Warn, said: "Funnel [2Jis on", fix: "sessionbay remote"},
		{name: "a problem", answer: `{"problem":"is no \u001b[2Jrecord"}`, level: doctor.Warn, said: "is no [2Jrecord", fix: "sessionbay remote off"},
		{name: "a newer record", answer: `{"problem":"made by a newer version","newer":true}`, level: doctor.Warn, said: "newer", fix: "sessionbay update"},
	} {
		api := remoteAnswers{answers{}, c.err}
		if c.answer != "" {
			api.answers["GET /api/remote"] = c.answer
		}
		checks := doctor.Run(context.Background(), doctor.Options{API: api, NoAgents: true, Timing: quick})
		i := slices.IndexFunc(checks, func(c doctor.Check) bool { return c.Area == "remote access" })
		switch {
		case c.level == "" && i >= 0:
			t.Errorf("%s: %+v", c.name, checks[i])
		case c.level == "":
		case i < 0:
			t.Errorf("%s: no line in %+v", c.name, checks)
		default:
			got := checks[i]
			if got.Level != c.level || !strings.Contains(got.Message, c.said) || !strings.Contains(got.Fix, c.fix) ||
				c.fix == "" && got.Fix != "" {
				t.Errorf("%s: %+v", c.name, got)
			}
		}
	}
}
