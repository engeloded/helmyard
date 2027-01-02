package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

func TestRestartSession(t *testing.T) {
	r := newRig(t)
	r.add("a", func(s *store.Session) { s.Label = "AB-1 fix" })
	const path = "/api/sessions/a/restart"
	const body = `{"run_id":"run-a"}`
	r.golden("POST", path, "", 400, `{"error":"A session run is required to restart."}`)
	r.golden("POST", path, body, 200, `{"session":`+sessionJSON+`,"attach_command":"tmux attach a"}`)
	peer, _ := r.connectPeer()
	if status, got := r.call("POST", path, body, asPeer(peer.Secret)); status != 200 || !strings.Contains(got, `"restart_run_id":"run-a"`) {
		t.Fatalf("restart through a peer: %d %s", status, got)
	}
	r.golden("POST", path, `{"run_id":"older"}`, 409, `{"error":"The session has changed. Open its actions again to restart the current run.","reason":"state_changed"}`)
	r.sup.setErr(supervisor.RestartRefused{Reason: store.RefusedDraft})
	r.golden("POST", path, body, 409, `{"error":"Clear or send the draft in the agent before restarting.","reason":"draft"}`)
	r.sup.setErr(fmt.Errorf("%w: private details", supervisor.ErrNotRestarted))
	r.golden("POST", path, body, 500, `{"error":"The agent ended and could not start again. Resume the session to continue the conversation.","reason":"not_restarted"}`)
	r.sup.setErr(fmt.Errorf("%w: %w", supervisor.ErrNotRestarted, store.ErrStateChanged))
	r.golden("POST", path, body, 500, `{"error":"The agent ended and could not start again. Resume the session to continue the conversation.","reason":"not_restarted"}`)
}
