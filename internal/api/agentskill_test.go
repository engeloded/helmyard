package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/store"
)

type fakeSkill struct {
	asked []string
	err   error
}

func (f *fakeSkill) Status() []agentskill.Status {
	return []agentskill.Status{{Harness: "codex", Path: "/h", State: agentskill.StateMissing}}
}
func (f *fakeSkill) Install(h store.Harness, shown agentskill.State) error {
	f.asked = append(f.asked, "install "+string(h)+" "+string(shown))
	return f.err
}
func (f *fakeSkill) Remove(h store.Harness, shown agentskill.State) error {
	f.asked = append(f.asked, "remove "+string(h)+" "+string(shown))
	return f.err
}

func TestTheSkillIsChangedOnlyWhenAsked(t *testing.T) {
	r := newRig(t)
	if status, raw := r.call("GET", "/api/agent-skill", ""); status != 200 || !strings.Contains(raw, `"items":[]`) {
		t.Error(status, raw)
	}
	fake := &fakeSkill{}
	r.server.cfg.AgentSkill = fake
	status, raw := r.call("GET", "/api/agent-skill", "")
	for _, want := range []string{`{"harness":"codex","path":"/h","state":"missing"}`, `"always":`, "sessionbay COMMAND --help"} {
		if status != 200 || !strings.Contains(raw, want) {
			t.Errorf("%d, no %s in %s", status, want, raw)
		}
	}
	for path, body := range map[string]string{"install": `{"harness":"codex"}`, "remove": `{"state":"ok"}`} {
		if status, _ := r.call("POST", "/api/agent-skill/"+path, body); status != 400 {
			t.Error(path, status)
		}
	}
	if len(fake.asked) != 0 {
		t.Error(fake.asked)
	}
	if status, _ := r.call("POST", "/api/agent-skill/install", `{"harness":"codex","state":"missing"}`); status != 200 {
		t.Error(status)
	}
	fake.err = agentskill.ErrChanged
	if status, raw := r.call("POST", "/api/agent-skill/remove", `{"harness":"codex","state":"ok"}`); status != 409 || !strings.Contains(raw, "skill_changed") {
		t.Error(status, raw)
	}
	if !slices.Equal(fake.asked, []string{"install codex missing", "remove codex ok"}) {
		t.Error(fake.asked)
	}
}
