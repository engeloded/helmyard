package chat

import (
	"slices"
	"strings"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

func planEntries(text string) []Entry {
	if text = strings.TrimSpace(text); text == "" {
		return nil
	}
	return []Entry{{Kind: KindPlan, Text: text}}
}

// Proposal is the plan that a conversation's agent has, for the user to approve.
type Proposal struct {
	// ID is another one for each request and for each text.
	ID   string
	Text string
	// Cut says that the text is longer than what is here.
	Cut bool
	// File is where the agent keeps the plan, "" when it is only in the conversation.
	File string
}

// Proposed is the newest plan of the conversation, empty without one. Whether the agent still asks
// about it, only its screen says.
func Proposed(file File) (Proposal, error) {
	if file.Format == runtime.TranscriptFormatClaude {
		return claudeProposed(file)
	}
	return proposedLast(file)
}

// PlanAnswer says whether the user answered a plan already.
type PlanAnswer int

const (
	// PlanAnswerUnknown is when the conversation does not tell.
	PlanAnswerUnknown PlanAnswer = iota
	PlanOpen
	PlanAnswered
)

// AnswerTo looks for the user's answer to the plan that the conversation proposed last.
func AnswerTo(file File, plan Proposal) (PlanAnswer, error) {
	if file.Format == runtime.TranscriptFormatClaude {
		return claudeAnswerTo(file, plan)
	}
	// Nothing followed it, or it was not proposed. A dialog that was just closed leaves no trace.
	return PlanAnswerUnknown, nil
}

// SentBack reports that the conversation has, after the first offset bytes, the user's words as
// the answer to a plan.
func SentBack(file File, offset int64, words string) (bool, error) {
	if file.Format == runtime.TranscriptFormatClaude {
		return claudeSentBack(file, offset, words)
	}
	return false, nil
}

// proposedLast is the plan that the last turn of the conversation ended with, whole. There is none
// once something follows it: the agent was told to go on.
func proposedLast(file File) (Proposal, error) {
	page, err := Latest(file)
	if err != nil {
		return Proposal{}, err
	}
	if page.Turn != TurnEnded || len(page.Entries) == 0 || page.Entries[len(page.Entries)-1].Kind != KindFinished {
		return Proposal{}, nil
	}
	for _, e := range slices.Backward(page.Entries[:len(page.Entries)-1]) {
		switch e.Kind {
		case KindPlan:
			plan, err := ReadEntry(file, page.Conversation, e.ID)
			if err != nil {
				return Proposal{}, err
			}
			return Proposal{ID: page.Conversation + "~" + plan.ID, Text: plan.Text, Cut: plan.Cut}, nil
		case KindText:
		default:
			return Proposal{}, nil
		}
	}
	return Proposal{}, nil
}
