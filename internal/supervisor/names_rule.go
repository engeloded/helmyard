package supervisor

// The rule that keeps the name of a session and that of its agent's conversation one. It decides
// in the order in which names are observed and needs no clocks: whatever differs from the last
// name seen came after it, and our own name coming back is either that or the wanted one, so that
// there is no echo.

import (
	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// decide is what follows from a look at the agent: what to keep of its name, nil for no change,
// and the label to take from it, nil for none. known is nil when nobody has looked yet,
// conversation "" when the agent has none, and sent a name that is on its way to it.
func decide(label string, known *store.AgentName, conversation string, now harness.Name, sent string) (*store.AgentName, *string) {
	if conversation == "" {
		return nil, nil
	}
	if known == nil {
		// Of a name and a label that were there before, nobody knows which is newer.
		first := &store.AgentName{Conversation: conversation, Seen: now.Text}
		if label == "" && (now.Origin == harness.NameByUser || now.Origin == harness.NameUnattributed) {
			return first, asLabel(now.Text)
		}
		return first, nil
	}
	next, take := *known, (*string)(nil)
	switch {
	case known.Conversation != conversation:
		// Another conversation is no rename. What the agent still has to get goes to this one.
		next.Conversation, next.Seen = conversation, now.Text
	case now.Text != "" && !harness.SameName(now.Text, known.Seen): // no agent takes a name away
		next.Seen = now.Text
		switch {
		case sent != "" && harness.SameName(now.Text, sent): // ours
		case known.Wanted != "" && (now.Origin == harness.NameByHook || now.Origin == harness.NameAdjusted):
			// Given by our hook, or by one of the user's that would fight with ours, or changed by
			// the agent since another had it: in each case there is nothing left to hand over.
			next.Wanted = ""
		case now.Origin == harness.NameUnattributed:
			// Codex does not say who chose a title. Keep an explicit label when
			// adopting the first title or while a rename here is still waiting.
			if known.Wanted == "" && (known.Seen != "" || label == "") {
				take = asLabel(now.Text)
			}
		case (now.Origin == harness.NameByUser || now.Origin == harness.NameAdjusted) && !harness.SameName(now.Text, known.Wanted):
			if take = asLabel(now.Text); take != nil {
				next.Wanted = ""
			}
		}
	}
	if next.Wanted != "" && harness.SameName(now.Text, next.Wanted) {
		next.Wanted = ""
	}
	if next == *known {
		return nil, take
	}
	return &next, take
}

// renamed is what to keep once the user named the session label, "" for none. The agent is looked
// at first: what it shows now came before. conversation is "" when it could not be read, and then
// the next look takes what it finds for the beginning.
func renamed(label string, known *store.AgentName, conversation string, now harness.Name, sent string) store.AgentName {
	var next store.AgentName
	if known != nil {
		next = *known
	}
	if conversation == "" {
		next.Conversation = ""
	} else if looked, _ := decide(label, known, conversation, now, sent); looked != nil {
		next = *looked
	}
	next.Wanted = label
	// While another name is on its way, the agent will not keep the one it has now.
	if next.Conversation != "" && sent == "" && harness.SameName(next.Seen, label) {
		next.Wanted = ""
	}
	return next
}

// asLabel makes a label of a name of an agent, which is anybody's text, nil for none.
func asLabel(name string) *string {
	short := []rune(chat.OneLine(name))
	label := string(short[:min(len(short), maxLabel)])
	if label, err := cleanLabel(label); err == nil && label != "" {
		return &label
	}
	return nil
}
