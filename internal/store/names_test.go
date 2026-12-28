package store

import "testing"

func TestAgentNames(t *testing.T) {
	s, clock := newStore(t)
	row, _ := running(t, s, session("a"))
	if _, known, err := s.AgentName("a"); known || err != nil {
		t.Fatal(known, err)
	}
	clock.at = clock.at.Add(1e9)
	first := AgentName{Conversation: "c", Seen: "theirs"}
	label := "theirs"
	if err := s.NoteAgentName("a", nil, first, &label); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSession("a")
	if err != nil || got.Label != "theirs" || !got.UpdatedAt.Equal(row.UpdatedAt) {
		t.Errorf("a name of the agent is no change of the session: %+v %v", got, err)
	}
	next := AgentName{Conversation: "c", Seen: "other"}
	for _, stale := range []*AgentName{nil, {Conversation: "c", Seen: "older"}} {
		wantErr(t, s.NoteAgentName("a", stale, next, &label), ErrStateChanged)
	}
	wantErr(t, s.NoteAgentName("b", &first, next, nil), ErrStateChanged)
	if err := s.NoteAgentName("a", &first, next, nil); err != nil {
		t.Fatal(err)
	}
	if have, known, err := s.AgentName("a"); !known || err != nil || have != next {
		t.Errorf("%+v %v %v", have, known, err)
	}
	if pending, err := s.PendingNames(); err != nil || len(pending) != 0 {
		t.Error(pending, err)
	}
	mine := AgentName{Conversation: "c", Seen: "other", Wanted: "mine"}
	renamed, err := s.Rename("a", "mine", &mine)
	if err != nil || renamed.Label != "mine" || renamed.UpdatedAt.Equal(row.UpdatedAt) {
		t.Errorf("%+v %v", renamed, err)
	}
	if pending, err := s.PendingNames(); err != nil || len(pending) != 1 || pending[0] != "a" {
		t.Error(pending, err)
	}
	_, err = s.Rename("missing", "x", &mine)
	wantErr(t, err, ErrNotFound)
	if renamed, err := s.Rename("a", "plain", nil); err != nil || renamed.Label != "plain" {
		t.Error(renamed, err)
	}
	if have, _, _ := s.AgentName("a"); have != mine {
		t.Error("a rename without a name of the agent changed it:", have)
	}
}

func TestANewSessionKeepsTheNameItIsToGet(t *testing.T) {
	s, _ := newStore(t)
	one := session("a")
	one.ConversationID, one.Label = "c", "mine"
	if _, err := s.CreateLaunch(one, Run{ID: "r", SessionID: "a", Kind: RunLaunch}, &AgentName{Conversation: "c", Wanted: "mine"}); err != nil {
		t.Fatal(err)
	}
	if have, known, err := s.AgentName("a"); !known || err != nil || have != (AgentName{Conversation: "c", Wanted: "mine"}) {
		t.Errorf("%+v %v %v", have, known, err)
	}
	launch(t, s, session("b"))
	if _, known, _ := s.AgentName("b"); known {
		t.Error("a session without a name to get has nothing to know yet")
	}
}

func TestDeletingASessionForgetsItsName(t *testing.T) {
	s, _ := newStore(t)
	dead(t, s, session("a"))
	if err := s.NoteAgentName("a", nil, AgentName{Seen: "x"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginDelete("a", "o"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishDelete("a", "o"); err != nil || count(t, s, "agent_names") != 0 {
		t.Error(err, count(t, s, "agent_names"))
	}
}
