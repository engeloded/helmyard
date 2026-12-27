package transcript

import (
	"regexp"
	"strings"
)

// Claude runs some commands by itself, such as /context: no turn starts. It writes the command
// and what it printed as messages of the user or as "local_command" lines of the system.
var (
	claudeCommand       = regexp.MustCompile(`^\s*<command-(?:name|message)>`)
	claudeCommandOutput = regexp.MustCompile(`^\s*<local-command-(?:stdout|stderr)>`)
	claudePrinted       = regexp.MustCompile(`(?s)<local-command-(?:stdout|stderr)>(.*?)</local-command-(?:stdout|stderr)>`)
	terminalStyle       = regexp.MustCompile("\x1b\\[[0-9;:]*m")
	// terminalCode is anything that is for the terminal: a style, a title, a link.
	terminalCode = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|[\\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\\\)?|[ -/]*[0-~])|[\x00-\x08\x0b-\x1f\x7f]")
)

// claudeNothing is what Claude writes for a command that printed nothing.
const claudeNothing = "(no content)"

// ClaudeCommand reports that a text is a command the user gave, which can also start a turn.
func ClaudeCommand(text string) bool { return claudeCommand.MatchString(text) }

// ClaudeCommandOutput reports that a text is what a command printed that Claude ran by itself,
// which is then over.
func ClaudeCommandOutput(text string) bool { return claudeCommandOutput.MatchString(text) }

// ClaudeCommandPrinted is what such a command printed as Markdown, without what is for the terminal only, "" for
// nothing. Lines with colours were drawn for a terminal, such as those of /context: as a block of
// code they keep their columns.
func ClaudeCommandPrinted(text string) string {
	var said []string
	for _, m := range claudePrinted.FindAllStringSubmatch(text, -1) {
		plain := strings.TrimRight(strings.Trim(terminalCode.ReplaceAllString(m[1], ""), "\n"), " \n")
		switch part := strings.TrimSpace(plain); {
		case part == "" || part == claudeNothing:
		case terminalStyle.MatchString(m[1]) && strings.Contains(part, "\n"):
			said = append(said, codeBlock(plain))
		default:
			said = append(said, apart(part))
		}
	}
	return strings.Join(said, "\n\n")
}

// apart keeps each line one of its own, where Markdown would put them together.
func apart(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\n", "  \n"), "\n  \n", "\n\n")
}

func codeBlock(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + text + "\n" + fence
}
