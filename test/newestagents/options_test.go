// Package newestagents tries SessionBay with the newest Claude Code and Codex, without a login and
// without a model: the options that it starts them with, and the conversations that they write. A
// made-up model on this machine answers them.
//
// What needs the real programs has the build tag "newestagents" and runs every night, see
// .github/workflows/newest-agents.yml. The rest tests the tools for that.
package newestagents

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// option is one that SessionBay passes to a program, with its value if that follows it.
type option struct{ name, value string }

func (o option) String() string { return strings.TrimSpace(o.name + " " + o.value) }

// optionsOf reads the options of a command line, up to the message after "--".
func optionsOf(argv []string) (out []option) {
	for i, arg := range argv {
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		o := option{name: arg}
		if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
			o.value = argv[i+1]
		}
		if !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}

var (
	// helpOption is a line of --help that begins an option: "  -s, --sandbox <SANDBOX_MODE>".
	helpOption = regexp.MustCompile(`^ {1,8}(-{1,2}[A-Za-z][\w-]*(?:, -{1,2}[A-Za-z][\w-]*)*)`)
	// helpChoices says that the help names all values of an option.
	helpChoices = regexp.MustCompile(`(?i)choices:|possible values:`)
)

// helpOf is what a program's --help says about each of its options.
func helpOf(text string) map[string]string {
	about := map[string]string{}
	var names []string
	for line := range strings.Lines(text) {
		if m := helpOption.FindStringSubmatch(line); m != nil {
			names = strings.Split(m[1], ", ")
		} else if !strings.HasPrefix(line, " ") && strings.TrimSpace(line) != "" {
			names = nil // another section
		}
		for _, name := range names {
			about[name] += line
		}
	}
	return about
}

// notInHelp are the options that the help does not have, and those whose value is not among the
// ones that it names.
func notInHelp(help string, options []option) (missing []option) {
	about := helpOf(help)
	for _, o := range options {
		text, known := about[o.name]
		_, choices := cutAt(helpChoices, text)
		if !known || choices != "" && o.value != "" && !hasWord(choices, o.value) {
			missing = append(missing, o)
		}
	}
	return missing
}

func cutAt(re *regexp.Regexp, s string) (before, after string) {
	if at := re.FindStringIndex(s); at != nil {
		return s[:at[0]], s[at[1]:]
	}
	return s, ""
}

func hasWord(text, word string) bool {
	return regexp.MustCompile(`(^|[^\w-])` + regexp.QuoteMeta(word) + `($|[^\w-])`).MatchString(text)
}

const madeUpHelp = `Usage: agent [options]

Options:
  -m, --mode <mode>       How it asks (choices: "ask",
                          "accept-edits")
      --level <level>
          How much it thinks (low, high)

          [possible values: low, high]
  --allowedTools, --allowed-tools <tools...>
      What it may use, as with --gone
  --quiet                 Says less

Commands:
  --odd                   Not an option
`

func TestOptionsAreComparedWithTheHelp(t *testing.T) {
	argv := []string{"agent", "sub", "--mode", "ask", "--mode", "edits", "-m", "accept-edits", "--level", "max", "--quiet",
		"--allowed-tools", "Any", "--gone", "--quiet", "--", "--not-an-option"}
	options := optionsOf(argv)
	if len(options) != 7 {
		t.Errorf("options: %v", options)
	}
	want := []option{{"--mode", "edits"}, {"--level", "max"}, {"--gone", ""}}
	if got := notInHelp(madeUpHelp, options); !slices.Equal(got, want) {
		t.Errorf("not in the help: %v, want %v", got, want)
	}
}
