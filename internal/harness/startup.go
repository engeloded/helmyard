package harness

import (
	"regexp"
	"strings"
)

// StartWait is a question an agent asks in its terminal, most of them before it takes a first
// message. No hook tells of these, and the agent may not name its conversation yet, so only the screen
// says that it waits. The zero value is no question.
type StartWait struct {
	// Kind tells one question from another.
	Kind string
	// Says completes "waits for your answer".
	Says string
}

// InChat reports that the user can answer in Chat too: a question about what the agent may do, or
// a message that it holds back.
// A login, a first setup and what is not known yet need the terminal.
func (w StartWait) InChat() bool {
	switch w.Kind {
	case "trust", "key", "bypass", "hooks", StartupChoiceKind, HeldKind:
		return true
	}
	return false
}

// hooksReview is all of the screen on which Codex 0.180 asks about its hooks, without white space.
var hooksReview = regexp.MustCompile(`(?i)^hooksneedreview\d+hooks?(is|are)neworchanged\.hookscanrunoutsidethesandboxafteryoutrust(it|them)\.›?1\.reviewhooks›?2\.trustallandcontinue›?3\.continuewithouttrusting\(hookswon['’]trun\)enterconfirm·escskip$`)

// IsHooksReview reports that the screen has the review of the hooks and nothing else.
func IsHooksReview(rows []string) bool {
	return hooksReview.MatchString(Bare(strings.Join(rows, "\n")))
}

// firstLines are how the questions that Chat answers begin, without white space.
var firstLines = map[string]*regexp.Regexp{
	"trust":  regexp.MustCompile(`(?i)^(trustthisfolder\?|doyoutrustthefilesinthisfolder\?|folderaccess)`),
	"key":    regexp.MustCompile(`(?i)^detectedacustomapikey`),
	"bypass": regexp.MustCompile(`(?i)^warning:claudecoderunninginbypasspermissionsmode`),
	"hooks":  regexp.MustCompile(`(?i)^hooksneedreview`),
}

// Begins reports that the rows of a dialog begin as this question does, so that none of it is
// above them. Only of a question of the start that Chat answers is that known.
func (w StartWait) Begins(rows []string) bool {
	first := firstLines[w.Kind]
	return first != nil && first.MatchString(Bare(strings.Join(rows, "\n")))
}

// StartScreen is what an agent's screen says while it starts.
type StartScreen struct {
	// Box says that its input box is there, so the start is over.
	Box  bool
	Wait StartWait
}

// HeldKind is the kind of the wait for a message that Claude holds back. It comes at any time and
// not only at a start.
const HeldKind = "held"

var held = StartWait{HeldKind, "deliver or decline a message from another Claude session?"}

var logIn = StartWait{"login", "log in to the agent, in its terminal"}

// Enter on the first line updates Codex, which then quits.
var updateWait = StartWait{"update", "its update question. In its terminal choose Skip: Update now closes Codex and ends this session"}

// startQuestions are the questions as Claude 2.1 and Codex 0.18 write them, and as they did
// before. All patterns of one have to match. They are for a text without white space, since a
// narrow terminal wraps it anywhere.
var startQuestions = []struct {
	wait     StartWait
	patterns []*regexp.Regexp
}{
	{StartWait{"trust", "trust this folder?"},
		all(`trust(this|the(files|contents)(in|of)this)(folder|directory)\?`, `yes,(itrust|proceed|continue)|trustandcontinue`)},
	{StartWait{"key", "use the API key it found?"}, all(`doyouwanttousethisapikey\?`)},
	{StartWait{"bypass", "let it work without asking?"}, all(`runninginbypasspermissionsmode`, `yes,iaccept`)},
	{StartWait{"hooks", "review its hooks"}, all(`hooksneedreview`)},
	{StartWait{"setup", "finish its first setup, in its terminal"}, all(`choosethetextstyle`)},
	{updateWait, all(`updateavailable`, `skipuntilnextversion`)},
	{logIn, all(`selectloginmethod|signinwith(chatgpt|devicecode)`)},
}

// TerminalStartupWait describes a startup prompt that needs the live terminal.
func TerminalStartupWait() StartWait {
	return StartWait{"other", "a question at its start. Answer in its terminal"}
}

// A confirmation footer alone can signal a wait, but it does not establish what Enter would do.
var otherStart = regexp.MustCompile(`(?i)enter(to)?(confirm|continue)\b`)

func all(patterns ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(patterns))
	for i, p := range patterns {
		out[i] = regexp.MustCompile("(?i)" + p)
	}
	return out
}

// loggedOut is what Claude writes below its input box, which is there without a login too.
var loggedOut = regexp.MustCompile(`(?i)notloggedin`)

// ReadStart reads the screen of an agent that was started a moment ago.
func ReadStart(v Screen) StartScreen {
	rows := v.PlacedRows()
	if box, ok := findComposer(v); ok {
		if loggedOut.MatchString(Bare(strings.Join(rows[box.bottom:], "\n"))) {
			return StartScreen{Box: true, Wait: logIn}
		}
		return StartScreen{Box: true}
	}
	// First, since what the other session wrote can look like any question.
	if ShowsHeldMessage(v) {
		return StartScreen{Wait: held}
	}
	choice, _, framed, choiceOK := ReadScreenChoice(v)
	text := Bare(strings.Join(rows, "\n"))
	if choiceOK && framed {
		visible := Bare(strings.Join(choice, "\n"))
		// A Codex update closes its session. Its heading can be above the rule, but
		// the update's own skip option has to belong to the visible selector.
		if keepsUpdateTitle(visible, text) {
			return StartScreen{Wait: updateWait}
		}
		text = visible
	}
	for _, q := range startQuestions {
		if matchesAll(q.patterns, text) {
			return StartScreen{Wait: q.wait}
		}
	}
	if choiceOK {
		return StartScreen{Wait: StartWait{StartupChoiceKind, "choose how the agent continues"}}
	}
	if otherStart.MatchString(text) {
		return StartScreen{Wait: TerminalStartupWait()}
	}
	return StartScreen{}
}

func keepsUpdateTitle(visible, screen string) bool {
	return strings.Contains(strings.ToLower(visible), "skipuntilnextversion") &&
		strings.Contains(strings.ToLower(screen), "updateavailable")
}

func matchesAll(patterns []*regexp.Regexp, text string) bool {
	for _, p := range patterns {
		if !p.MatchString(text) {
			return false
		}
	}
	return true
}
