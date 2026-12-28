package chat

import (
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// unknownEntry stands where the conversation has something that Chat does not know, such as what a
// new version of an agent brings. What is left out on purpose is named where it is read.
func unknownEntry() Entry { return Entry{Kind: KindUnknown} }

// The types of lines that the agents' files have. Those that are not read say nothing to a reader.
var (
	claudeLineTypes = strings.Fields(`agent-name ai-title api-request api-request-blob api-request-route
		api-request-shape artifact-autoreact-ledger assistant atis-latch attachment call-started cost-state
		custom-title data-flow-incomplete data-flow-records declined-call derived-from file-history-delta
		file-history-snapshot fork-context-ref last-prompt mode permission-mode pr-link queue-operation
		session-owner summary system tools-used user`)
	codexLineTypes = strings.Fields(`compacted event_msg inter_agent_communication_metadata response_item
		session_meta token_usage_record turn_context world_state`)
)

var typeName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`)

var noted sync.Map

// noteLineType writes a type of line that is new to the log, once. Only its name, and only when it
// looks like one: the log holds nothing of a conversation.
func noteLineType(agent, name string, known []string) {
	if !typeName.MatchString(name) || slices.Contains(known, name) {
		return
	}
	if _, was := noted.LoadOrStore(agent+" "+name, true); !was {
		log.Printf("chat: %s writes lines of the type %q, which Chat does not know", agent, name)
	}
}
