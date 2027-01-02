package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/transcript"
)

// TurnEnd is when the transcript's last turn finished. ok is false while a turn runs,
// and after one that was interrupted or failed: neither says the work is done. A turn that
// scheduled a wake-up is finished when that is due, unless the next turn starts by then.
// at is that due time also when ok is false, since the wake-up still comes.
func TurnEnd(path string) (at time.Time, ok bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false, err
	}
	defer f.Close()
	return turnEnd(f)
}

func turnEnd(r io.Reader) (at time.Time, ok bool, err error) {
	var wake time.Time
	err = eachTurnLine(r, func(line []byte, state turnState, when time.Time) {
		at, ok = when, state == turnEnded && !when.IsZero()
		if due, scheduled := lineWake(line, when); scheduled {
			wake = due
		}
	})
	if err != nil {
		return time.Time{}, false, err
	}
	if !ok || wake.After(at) {
		at = wake
	}
	return at, ok, nil
}

// TurnOver reports that no turn runs, so that the user can write: the last one finished, was
// interrupted or failed. at is the time of the line that says so, or of the last one that says
// a turn runs. It is not over before the first turn.
func TurnOver(path string) (at time.Time, over bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false, err
	}
	defer f.Close()
	said := false
	err = eachTurnLine(f, func(_ []byte, state turnState, when time.Time) {
		at, over, said = when, state != turnRuns, true
	})
	if err == nil && !said {
		// The user can go back to an earlier message only when no turn runs.
		over, err = CodexWentOn(path)
	}
	return at, over && err == nil, err
}

// Unanswered reports that the last thing in the transcript is a message to the agent, which has not
// written anything since.
func Unanswered(path string) (yes bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	err = eachTurnLine(f, func(line []byte, state turnState, _ time.Time) {
		yes = state == turnRuns && slices.ContainsFunc(lineInput(line), func(text string) bool { return strings.TrimSpace(text) != "" })
	})
	return yes && err == nil, err
}

// TakesMessage reports that nobody has to look at the agent before another message: its last turn
// finished, or it only ran commands by itself so far, such as /model, and had no turn yet. begun is
// false when the transcript tells of neither, as while the first message is on its way.
func TakesMessage(path string) (takes, begun bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	err = eachTurnLine(f, func(_ []byte, state turnState, _ time.Time) {
		takes, begun = state == turnNone || state == turnEnded, true
	})
	return takes && err == nil, begun, err
}

// said is a line that says something about the agent's turn.
type said struct {
	line  []byte
	state turnState
	at    time.Time
}

// eachTurnLine calls do with every line that says something about the agent's turn. After a
// command that the agent ran by itself all is as before it, so do gets the line before it again.
func eachTurnLine(r io.Reader, do func(line []byte, state turnState, at time.Time)) error {
	var last, before *said
	var codex codexCommand
	tell := func(now *said) {
		last = now
		do(now.line, now.state, now.at)
	}
	previous := notCommand
	reader := bufio.NewReaderSize(r, 1<<16)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if len(line) > 0 {
			state, relevant, at := lineTurn(line)
			if codex.commandOver(line, last) {
				if codex.before == nil {
					codex.before = &said{line, turnNone, at}
				}
				tell(codex.before)
				continue
			}
			switch part := partOfCommand(line); {
			case part == commandAside, part == commandNote && previous == commandPrinted:
			case part == commandGiven:
				before, previous = last, part
				tell(&said{line, turnRuns, at})
			case part == commandPrinted && previous == commandGiven:
				if previous = part; before == nil { // no turn ran yet
					before = &said{line, turnNone, at}
				}
				tell(before)
			case part == commandPrinted: // the command is told of elsewhere, or not at all
			case relevant:
				previous = notCommand
				tell(&said{line, state, at})
			}
		}
		if err != nil {
			return nil
		}
	}
}

// contentText is the text of a message, which is one or has it in parts.
func contentText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	for _, p := range parts {
		text += p.Text
	}
	return text
}

type turnState int

const (
	turnRuns    turnState = iota
	turnEnded             // the agent finished its work
	turnStopped           // interrupted, failed or without an answer
	turnNone              // none ran yet, only commands that the agent ran by itself
)

// claudeInterrupted starts what Claude writes in the user's name when they stop it.
const claudeInterrupted = "[Request interrupted by user"

// ClaudeStopped says that the line is what Claude writes when the user stops it. The line is one of
// the user's, which the caller knows.
func ClaudeStopped(line []byte) bool {
	return bytes.Contains(line, []byte(claudeInterrupted)) &&
		slices.ContainsFunc(lineInput(line), func(text string) bool { return strings.HasPrefix(text, claudeInterrupted) })
}

// lineTurn reads what one line says about the turn. Claude marks the end in its own last
// message; Codex writes a start and a completion event.
func lineTurn(line []byte) (state turnState, relevant bool, at time.Time) {
	var l struct {
		Type        string `json:"type"`
		Timestamp   string `json:"timestamp"`
		IsSidechain bool   `json:"isSidechain"`
		IsAPIError  bool   `json:"isApiErrorMessage"`
		Message     struct {
			StopReason string `json:"stop_reason"`
		} `json:"message"`
		Payload struct {
			Type             string           `json:"type"`
			LastAgentMessage string           `json:"last_agent_message"`
			Error            *json.RawMessage `json:"error"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &l) != nil {
		// A line of a shape read elsewhere, or one still being written: not an end.
		return turnRuns, true, time.Time{}
	}
	at = lineTime(l.Timestamp)
	switch {
	case l.IsSidechain:
		return turnRuns, false, at
	case l.Type == "assistant" && l.IsAPIError:
		return turnStopped, true, at
	case l.Type == "assistant" && l.Message.StopReason == "end_turn":
		// Claude records the stop on its message, which must have a time.
		return endedIf(!at.IsZero(), turnStopped), true, at
	case l.Type == "assistant":
		return turnRuns, true, at
	case l.Type == "user":
		if ClaudeStopped(line) {
			return turnStopped, true, at
		}
		return turnRuns, true, at
	case l.Type == "event_msg":
		switch l.Payload.Type {
		case "task_started":
			return turnRuns, true, at
		case "turn_aborted":
			return turnStopped, true, at
		case "task_complete":
			// This event explicitly ends the Codex turn. Only callers asking when it ended need a time.
			return endedIf(l.Payload.LastAgentMessage != "" && l.Payload.Error == nil, turnStopped), true, at
		}
	}
	return turnRuns, false, at
}

func endedIf(ended bool, otherwise turnState) turnState {
	if ended {
		return turnEnded
	}
	return otherwise
}

// lineTime reads a transcript's time, zero when it has none.
func lineTime(s string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return at
}

// lineWake reads a wake-up Claude scheduled for itself; one that stops the loop is due at once.
func lineWake(line []byte, at time.Time) (due time.Time, ok bool) {
	if !bytes.Contains(line, []byte(`"ScheduleWakeup"`)) {
		return time.Time{}, false
	}
	var l struct {
		Message struct {
			Content []struct {
				Type  string `json:"type"`
				Name  string `json:"name"`
				Input struct {
					DelaySeconds float64 `json:"delaySeconds"`
					Stop         bool    `json:"stop"`
				} `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &l) != nil {
		return time.Time{}, false
	}
	for _, c := range l.Message.Content {
		if c.Type != "tool_use" || c.Name != "ScheduleWakeup" {
			continue
		}
		due, ok = at, true
		if !c.Input.Stop {
			due = at.Add(time.Duration(c.Input.DelaySeconds) * time.Second)
		}
	}
	return due, ok
}

// Input is a text that the agent was given, and when it wrote that down: zero if it did not say.
type Input struct {
	Text string
	At   time.Time
}

// InputAfter returns every message the agent was given after the first offset bytes of a
// transcript, as written there and, where Claude wrapped it, also as it was typed. A line
// still being written is left out.
func InputAfter(path string, offset int64) ([]Input, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	var input []Input
	reader := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return input, nil
		}
		if err != nil {
			return nil, err
		}
		texts := lineInput(line)
		if len(texts) == 0 {
			continue
		}
		var wrote struct {
			Timestamp time.Time `json:"timestamp"`
		}
		if json.Unmarshal(line, &wrote) != nil {
			wrote.Timestamp = time.Time{}
		}
		for _, text := range texts {
			input = append(input, Input{Text: text, At: wrote.Timestamp})
		}
	}
}

// lineInput reads a message to the agent: Claude's user line, the one for what a person wrote
// while it worked, or Codex's response item with the user role. It is empty for any other line.
func lineInput(line []byte) []string {
	type message struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	var l struct {
		Type        string  `json:"type"`
		IsMeta      bool    `json:"isMeta"`
		IsSidechain bool    `json:"isSidechain"`
		Message     message `json:"message"`
		Payload     message `json:"payload"`
		Attachment  struct {
			Type      string          `json:"type"`
			Prompt    json.RawMessage `json:"prompt"`
			HumanTurn bool            `json:"humanTurn"`
			Origin    struct {
				Kind string `json:"kind"`
			} `json:"origin"`
		} `json:"attachment"`
	}
	if json.Unmarshal(line, &l) != nil || l.IsMeta || l.IsSidechain {
		return nil
	}
	if a := l.Attachment; l.Type == "attachment" && a.Type == "queued_command" && (a.HumanTurn || a.Origin.Kind == "human") {
		return asTyped(contentText(a.Prompt))
	}
	m := l.Message
	if l.Type == "response_item" {
		m = l.Payload
	} else if l.Type != "user" {
		return nil
	}
	if m.Role != "user" {
		return nil
	}
	text := contentText(m.Content)
	if l.Type != "user" {
		return []string{text}
	}
	return asTyped(text)
}

// asTyped is a text of Claude's transcript and, where Claude wrapped it, also as it was typed.
func asTyped(text string) []string {
	typed := text
	if m := commandLine.FindStringSubmatch(text); m != nil {
		typed = m[1] + " " + m[2] // the name and the arguments of a slash command, joined again
	}
	if typed = transcript.WithoutPastes(typed); typed != text {
		return []string{text, typed}
	}
	return []string{text}
}

var commandLine = regexp.MustCompile(`(?s)^\s*(?:<command-message>[^<]*</command-message>\s*)?<command-name>([^<]*)</command-name>\s*(?:<command-message>[^<]*</command-message>\s*)?<command-args>(.*)</command-args>\s*$`)
