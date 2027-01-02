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
func unknownEntry(why UnknownWhy) Entry { return Entry{Kind: KindUnknown, Why: why} }

// withTargets adds that something cannot be shown where a call lacks what it works on, which a
// row of it would not tell.
func withTargets(entries []Entry) []Entry {
	if slices.ContainsFunc(entries, func(e Entry) bool { return e.Tool != nil && e.Tool.Target == "" && e.Tool.Verb != VerbAsk }) {
		return append(entries, unknownEntry(UnknownShape))
	}
	return entries
}

// UnknownWhy says what about a KindUnknown is not known.
type UnknownWhy string

const (
	UnknownNotJSON UnknownWhy = "not-json" // the line cannot be read at all
	UnknownType    UnknownWhy = "type"     // a type of line
	UnknownBlock   UnknownWhy = "block"    // a type of block or item in a line
	UnknownShape   UnknownWhy = "shape"    // a known type, without what it has to say where that belongs
	UnknownReader  UnknownWhy = "reader"   // the reader broke while reading the line
)

// The types of lines that the agents' files have. Those that are not read say nothing to a reader.
var (
	claudeLineTypes = strings.Fields(`agent-name ai-title api-request api-request-blob api-request-route
		api-request-shape artifact-autoreact-ledger assistant atis-latch attachment call-started cost-state
		custom-title data-flow-incomplete data-flow-records declined-call derived-from file-history-delta
		file-history-snapshot fork-context-ref last-prompt mode permission-mode pr-link queue-operation
		session-owner summary system tools-used user`)
	codexLineTypes = strings.Fields(`compacted event_msg inter_agent_communication_metadata response_item
		session_meta token_usage_record turn_context world_state`)
	// The events that are for Codex itself, or say again what an item says.
	codexEventTypes = strings.Fields(`agent_message agent_message_content_delta agent_reasoning
		agent_reasoning_raw_content agent_reasoning_section_break collab_agent_interaction_end
		collab_agent_spawn_end collab_close_end collab_resume_end collab_waiting_end context_compacted
		entered_review_mode exec_command_end exited_review_mode image_generation_end mcp_tool_call_end
		patch_apply_end raw_response_completed sub_agent_activity thread_goal_updated thread_name_updated thread_queue_changed
		thread_rolled_back thread_settings_applied token_count turn_diff undo_completed user_message
		view_image_tool_call web_search_end`)
)

var typeName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`)

var noted sync.Map

// noteLineType writes a type of line that is new to the log, once.
func noteLineType(agent, name string, known []string) {
	if !slices.Contains(known, name) {
		noteType(agent, "lines", name)
	}
}

// unknownBlock is a block or an item of a type that Chat does not know, which goes to the log once.
func unknownBlock(agent, name string) Entry {
	noteType(agent, "blocks", name)
	return unknownEntry(UnknownBlock)
}

// noteType writes only the name, and only when it looks like one: the log holds nothing of a
// conversation.
func noteType(agent, what, name string) {
	if !typeName.MatchString(name) {
		return
	}
	if _, was := noted.LoadOrStore(agent+" "+what+" "+name, true); !was {
		log.Printf("chat: %s writes %s of the type %q, which Chat does not know", agent, what, name)
	}
}
