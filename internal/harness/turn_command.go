package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/engeloded/sessionbay/internal/transcript"
)

type commandPart int

const (
	notCommand     commandPart = iota
	commandGiven               // by the user, which can also start a turn
	commandPrinted             // by a command that Claude ran by itself
	commandNote                // what Claude tells itself, also about such a command
	commandAside               // what stands around a command, and never starts a turn
)

// partOfCommand reads a line of Claude's; others are no part of a command.
func partOfCommand(line []byte) commandPart {
	if !bytes.Contains(line, []byte("command-")) && !bytes.Contains(line, []byte(`"isMeta"`)) && !bytes.Contains(line, []byte(`"isCompactSummary"`)) {
		return notCommand
	}
	var l struct {
		Type             string `json:"type"`
		Subtype          string `json:"subtype"`
		Content          string `json:"content"`
		IsMeta           bool   `json:"isMeta"`
		IsSidechain      bool   `json:"isSidechain"`
		IsCompactSummary bool   `json:"isCompactSummary"`
		Message          struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &l) != nil || l.IsSidechain || l.Type != "user" && l.Subtype != "local_command" {
		return notCommand
	}
	text := l.Content
	if l.Type == "user" {
		text = contentText(l.Message.Content)
	}
	switch {
	case l.IsCompactSummary, l.IsMeta && strings.HasPrefix(text, "<local-command-caveat>"):
		return commandAside
	case l.IsMeta:
		return commandNote
	case transcript.ClaudeCommand(text):
		return commandGiven
	case transcript.ClaudeCommandOutput(text):
		return commandPrinted
	}
	return notCommand
}

// UnknownCommand reports that Claude did not know a command given after the first offset
// bytes of its transcript.
func UnknownCommand(path string, offset int64) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return false, err
	}
	reader := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		var l struct {
			Type    string `json:"type"`
			Content string `json:"content"`
		}
		if bytes.Contains(line, []byte("Unknown command: ")) && json.Unmarshal(line, &l) == nil && l.Type == "system" && strings.HasPrefix(l.Content, "Unknown command: ") {
			return true, nil
		}
	}
}
