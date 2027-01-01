package supervisor

import (
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

// Only a Codex that a person started in the app, for no other work, has its subagents as the user
// configured them, at the launch and when it goes on. All else has them switched off.
func TestCodexSubagentsByOrigin(t *testing.T) {
	r := newRig(t)
	parent := r.launched(r.request("plain-claude"))
	for name, tc := range map[string]struct {
		agent  string
		change func(*LaunchRequest)
		own    bool
	}{
		"the user's own":           {agent: "plain-codex", own: true},
		"of unknown origin":        {agent: "plain-codex", change: func(req *LaunchRequest) { req.ByUser = false }},
		"a helper":                 {agent: "plain-codex", change: func(req *LaunchRequest) { req.ParentSessionID = parent.ID }},
		"by an action":             {agent: "plain-codex", change: func(req *LaunchRequest) { req.Action = "review" }},
		"for a ticket":             {agent: "plain-codex", change: func(req *LaunchRequest) { req.TicketKey = "AB-1" }},
		"another program, by user": {agent: "plain-claude"},
	} {
		t.Run(name, func(t *testing.T) {
			req := r.request(tc.agent)
			req.ByUser, req.Prompt = true, "begin"
			if tc.change != nil {
				tc.change(&req)
			}
			row := r.launched(req)
			if row.OwnSubagents != tc.own {
				t.Errorf("on record: %v", row.OwnSubagents)
			}
			check := func(what string) {
				t.Helper()
				off := slices.Contains(r.run(row.ID).Argv, "agents.enabled=false")
				if want := row.Harness == store.HarnessCodex && !tc.own; off != want {
					t.Errorf("%s: switched off %v, want %v", what, off, want)
				}
			}
			check("launched")
			if row.Harness != store.HarnessCodex {
				return
			}
			r.reconcile()
			r.killed(row.ID)
			if _, err := r.Resume(ctx, row.ID, ""); err != nil {
				t.Fatal(err)
			}
			check("resumed")
		})
	}
}

// A conversation that goes on in a new session keeps what the session before it had.
func TestSubagentsOfAResumedConversation(t *testing.T) {
	r := newRig(t)
	fresh := r.foreign(store.HarnessCodex, r.work())
	for name, byUser := range map[string]bool{"by the user": true, "by another": false} {
		id := fresh
		if !byUser {
			id = r.foreign(store.HarnessCodex, r.work())
		}
		got, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["plain-codex"], ByUser: byUser}, store.PermissionAsk)
		if err != nil || got.Session.OwnSubagents != byUser {
			t.Errorf("%s: %+v, %v", name, got.Session, err)
		}
	}
	row, err := r.store.FindByConversation(fresh)
	if err != nil {
		t.Fatal(err)
	}
	r.killed(row.ID)
	got, err := r.ResumeConversation(ctx, fresh, LaunchRequest{Agent: r.agents["routed-codex"]}, store.PermissionAsk)
	if err != nil || got.Session.ID == row.ID || !got.Session.OwnSubagents {
		t.Errorf("in another agent's session: %+v, %v", got.Session, err)
	}
}
