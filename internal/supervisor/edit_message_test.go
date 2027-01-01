package supervisor

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/google/uuid"
)

// goingBack is an agent that can go back. Its keys do what those of the real one do, and its
// screens have the shape of the recorded ones.
type goingBack struct {
	codex    bool
	name     string              // of the session, if it has one
	messages []string            // what its list has, the latest last
	files    bool                // it offers to restore files too
	draw     func(string) string // how it shows a message, as it is for nil
	height   int                 // of Codex's conversation on the screen, 0 for all of it
	top      int                 // the first row of that
	box      string
	at       int // the marked one, len(messages) for the end
	state    string
	line     int // of the choices
	restored string
	turns    []string
	keys     []string
	ignore   string // a key that does nothing
}

func (g *goingBack) choices() []string {
	if g.files {
		return []string{"Restore code and conversation", "Restore conversation", "Restore code", "Never mind"}
	}
	return []string{"Restore conversation", "Summarize from here", "Never mind"}
}

func firstLine(text string) string {
	first, _, more := strings.Cut(text, "\n")
	if r := []rune(first); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	if more {
		return first + "…"
	}
	return first
}

func (g *goingBack) drawn(message string) string {
	if g.draw == nil {
		return message
	}
	return g.draw(message)
}

// rows are those of Codex's conversation, and where the marked message starts and ends in them.
func (g *goingBack) rows() (rows []string, start, end int) {
	for i, m := range g.messages {
		if i == g.at {
			start = len(rows)
		}
		for n, line := range strings.Split(g.drawn(m), "\n") {
			if i == g.at {
				line = "\x1b[7m" + line + "\x1b[0m"
			}
			rows = append(rows, []string{"› ", "  "}[min(n, 1)]+line)
		}
		if i == g.at {
			end = len(rows)
		}
		rows = append(rows, "", "• ok", "")
	}
	return rows, start, end
}

// follow scrolls as Codex does: only when nothing of the marked message is on the screen.
func (g *goingBack) follow() {
	if _, start, end := g.rows(); g.height > 0 && (end <= g.top || start >= g.top+g.height) {
		g.top = max(0, start-1)
	}
}

func (g *goingBack) view() harness.Screen {
	var b strings.Builder
	switch {
	case g.state == "list" && g.codex:
		rows, _, _ := g.rows()
		if g.height > 0 {
			rows = rows[g.top:min(len(rows), g.top+g.height)]
		}
		b.WriteString(strings.Join(rows, "\n") + "\n")
		b.WriteString("────\n› Ask Codex\n────\n  Browsing transcript · ↵ rewind · esc back")
	case g.state == "list":
		b.WriteString("❯ old\n▔▔▔▔\n  Rewind\n\n")
		if above := max(0, g.at-2); above > 0 {
			fmt.Fprintf(&b, "    ↑ %d more\n", above)
		}
		for i := max(0, g.at-2); i <= min(len(g.messages), g.at+1); i++ {
			mark, text := "    ", "(current)"
			if i == g.at {
				mark = "  ❯ "
			}
			if i < len(g.messages) {
				text = firstLine(g.drawn(g.messages[i])) + "\n    No code changes\n"
			}
			b.WriteString(mark + text + "\n")
		}
		if below := len(g.messages) - g.at - 1; below > 0 {
			fmt.Fprintf(&b, "    ↓ %d more\n", below)
		}
		b.WriteString("\n  ↑/↓ to navigate · enter to continue · esc to cancel")
	case g.state == "page":
		b.WriteString("▔▔▔▔\n  Rewind\n\n  │ " + strings.ReplaceAll(g.messages[g.at], "\n", "\n  │ ") + "\n  │ (1m ago)\n\n")
		for i, choice := range g.choices() {
			mark := "    "
			if i == g.line {
				mark = "  ❯ "
			}
			fmt.Fprintf(&b, "%s%d. %s\n", mark, i+1, choice)
		}
	case g.codex:
		v := boxWith("", "›", g.box)
		if g.state == "hint" {
			v.Styled += "\n  esc again to edit previous message"
		}
		return v
	default:
		return boxWith("", "❯", g.box)
	}
	// Claude ends what it shows with the name of a session that has one.
	if g.name != "" && !g.codex {
		b.WriteString("\n" + strings.Repeat("─", 32) + " " + g.name + " ─\n")
	}
	return harness.Screen{Styled: b.String()}
}

func (g *goingBack) press(key string) error {
	g.keys = append(g.keys, key)
	if key == g.ignore {
		return nil
	}
	open := func() {
		g.state, g.box, g.at = "list", "", len(g.messages)
		if g.codex {
			g.at--
			rows, _, _ := g.rows()
			g.top = max(0, len(rows)-g.height)
			g.follow()
		}
	}
	back := func(what string) {
		g.restored, g.state = what, ""
		if strings.Contains(what, "onversation") {
			g.box, g.messages = g.messages[g.at], g.messages[:g.at]
		}
	}
	switch {
	case g.state == "list" && g.codex && key == "Up":
		g.top = max(0, g.top-1)
	case g.state == "list" && (key == "Up" || key == "Left"):
		g.at = max(0, g.at-1)
		g.follow()
	case g.state == "list" && key == "Enter" && g.codex:
		back("Restore conversation")
	case g.state == "list" && key == "Enter":
		g.state, g.line = "page", 0
	case g.state == "list" && key == "Escape":
		g.state = ""
	case g.state == "page" && key == "Escape":
		g.state = "list"
	case g.state == "page" && key == "Down":
		g.line = min(len(g.choices())-1, g.line+1)
	case g.state == "page" && key == "Enter":
		back(g.choices()[g.line])
	case key == "Escape" && g.codex && g.state == "":
		g.state = "hint"
	case key == "Escape" && g.state == "hint", key == "Enter" && strings.TrimSpace(g.box) == "/rewind":
		open()
	case key == "Enter":
		g.turns, g.box = append(g.turns, strings.TrimSpace(g.box)), ""
	case key == "C-u":
		g.box = ""
	}
	return nil
}

// canGoBack is a session with that agent, and what its conversation has.
func canGoBack(t *testing.T, g *goingBack, talk ...string) (*Supervisor, *tap, store.Session, []chat.Entry, string) {
	t.Helper()
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&rewindWait: 60 * time.Millisecond, &rewindOpenWait: 60 * time.Millisecond, &rewindPoll: time.Millisecond, &clearWait: 100 * time.Millisecond})
	sup, tap, row, path := k.Supervisor, k.tap, k.row, k.path
	var lines strings.Builder
	parent := "null"
	for i, text := range talk {
		fmt.Fprintf(&lines, `{"parentUuid":%s,"uuid":"u%d","type":"user","message":{"role":"user","content":%q}}`+"\n", parent, i, text)
		fmt.Fprintf(&lines, `{"parentUuid":"u%d","uuid":"a%d","type":"assistant","timestamp":"2026-05-01T10:00:00Z","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}]}}`+"\n", i, i)
		parent = fmt.Sprintf(`"a%d"`, i)
	}
	if err := os.WriteFile(path, []byte(lines.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if g.messages == nil {
		g.messages = slices.Clone(talk)
	}
	tap.view = g.view()
	tap.onKey = func(key string) error {
		err := g.press(key)
		tap.view = g.view()
		return err
	}
	tap.onSubmit = func() error {
		g.box = strings.TrimSpace(tap.submitted[len(tap.submitted)-1])
		err := g.press(tap.submitKey)
		tap.view = g.view()
		return err
	}
	tap.onPaste = func() { tap.view = boxWith("", "❯", tap.typing) }
	page, err := chat.Latest(chat.File{ID: row.ConversationID, Path: path, Format: harness.TranscriptFormatClaude})
	if err != nil {
		t.Fatal(err)
	}
	mine := slices.DeleteFunc(page.Entries, func(e chat.Entry) bool { return e.Kind != chat.KindUser })
	return sup, tap, row, mine, page.Conversation
}

// back runs goBack, as that agent's.
func (g *goingBack) back(t *testing.T, sup *Supervisor, tap *tap, row store.Session, messages []chat.Entry) (error, bool) {
	t.Helper()
	to, refusal, err := sup.recipientOf(ctx, row.ID)
	if err != nil || refusal != "" {
		t.Fatal(refusal, err)
	}
	r := rewinding{s: sup, to: to, Rewind: harness.RewindOf(store.HarnessClaude)}
	if g.codex {
		r.Rewind = harness.RewindOf(store.HarnessCodex)
	}
	if err := r.goTo(ctx, messages); err != nil {
		r.leave(ctx)
		return err, false
	}
	room := sup.roomForBox(to)
	defer room.close()
	return nil, r.awaitText(ctx, room, messages[0])
}

func TestGoBackToTheVeryMessage(t *testing.T) {
	long := "first line\nsecond line\n\nfourth"
	many := make([]string, 30)
	for i := range many {
		many[i] = "same"
	}
	for _, tc := range []struct {
		name  string
		agent goingBack
		talk  []string
		to    int
		fails bool
	}{
		{name: "the last", talk: []string{"a", "b"}, to: 1},
		{name: "the first", talk: []string{"a", long, "c"}, to: 0},
		{name: "one of several lines", talk: []string{"a", long, "c"}, to: 1},
		{name: "equal texts", talk: []string{"ok", "ok", "x", "ok", "ok"}, to: 1},
		{name: "thirty equal ones", talk: many, to: 3},
		{name: "commands that Chat does not have", talk: []string{"a", "b", "c"}, agent: goingBack{messages: []string{"a", "! ls", "b", "/compact", "c"}}, to: 0},
		{name: "a command that the list does not have", talk: []string{"a", "/cost", "b"}, agent: goingBack{messages: []string{"a", "b"}}, to: 0},
		{name: "it can restore files too", talk: []string{"a", "b"}, agent: goingBack{files: true}, to: 0},
		{name: "a message that Chat does not know", talk: []string{"a", "b"}, agent: goingBack{messages: []string{"a", "typed elsewhere", "b"}}, to: 0, fails: true},
		{name: "one that is not in the list", talk: []string{"a", "b"}, agent: goingBack{messages: []string{"b"}}, to: 0, fails: true},
		{name: "a key that is not taken", talk: []string{"same", "same", "same"}, agent: goingBack{ignore: "Up"}, to: 0, fails: true},
		{name: "a choice that cannot be reached", talk: []string{"a", "b"}, agent: goingBack{files: true, ignore: "Down"}, to: 0, fails: true},
	} {
		for _, codex := range []bool{false, true} {
			agent := tc.agent
			agent.codex = codex
			if codex && (agent.files || agent.ignore != "") {
				if agent.ignore != "Up" {
					continue // it asks nothing
				}
				agent.ignore = "Left"
			}
			t.Run(fmt.Sprintf("%s, codex %v", tc.name, codex), func(t *testing.T) {
				sup, tap, row, mine, _ := canGoBack(t, &agent, tc.talk...)
				before := slices.Clone(agent.messages)
				err, proven := agent.back(t, sup, tap, row, mine[tc.to:])
				if tc.fails {
					if err == nil || agent.restored != "" || agent.state != "" || agent.box != "" || !slices.Equal(agent.messages, before) {
						t.Errorf("%v: %+v", err, agent)
					}
					return
				}
				gone := before[len(agent.messages):]
				if err != nil || !proven || agent.restored != "Restore conversation" || len(gone) == 0 || gone[0] != tc.talk[tc.to] {
					t.Fatalf("%v, proven %v: %+v", err, proven, agent)
				}
				if kept := slices.DeleteFunc(agent.messages, runsByItself); !slices.Equal(kept, slices.DeleteFunc(slices.Clone(tc.talk[:tc.to]), runsByItself)) {
					t.Errorf("kept %q", kept)
				}
			})
		}
	}
}

// Someone at the terminal can press keys too.
func TestGoBackWhileTheListMoves(t *testing.T) {
	for name, meddle := range map[string]func(g *goingBack){
		"another step":  func(g *goingBack) { g.at = max(0, g.at-1) },
		"closed":        func(g *goingBack) { g.state = "" },
		"a new message": func(g *goingBack) { g.messages = append(g.messages, "same") },
	} {
		agent := &goingBack{}
		sup, tap, row, mine, _ := canGoBack(t, agent, "same", "same", "same", "same", "same")
		ups := 0
		press := tap.onKey
		tap.onKey = func(key string) error {
			if err := press(key); err != nil {
				return err
			}
			if key == "Up" {
				if ups++; ups == 2 {
					meddle(agent)
					tap.view = agent.view()
				}
			}
			return nil
		}
		if err, _ := agent.back(t, sup, tap, row, mine[1:]); err == nil || agent.restored != "" || agent.state != "" {
			t.Errorf("%s: %v, %+v", name, err, agent)
		}
	}
}

func TestEditMessage(t *testing.T) {
	agent := &goingBack{}
	sup, tap, row, mine, talk := canGoBack(t, agent, "a", "b", "c")
	edit := func(ref MessageRef) Edited {
		t.Helper()
		got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), ref, UserMessage{Text: "B"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	b := MessageRef{talk, mine[1].ID}
	for name, tc := range map[string]struct {
		ref    MessageRef
		box    string
		reason store.MessageRefusal
	}{
		"a draft in the terminal": {b, "draft", store.RefusedDraft},
		"another conversation":    {MessageRef{"x~1", mine[1].ID}, "", store.RefusedUnfound},
		"no message":              {MessageRef{talk, "1.0"}, "", store.RefusedUnfound},
	} {
		agent.box, agent.keys = tc.box, nil
		tap.view = agent.view()
		if got := edit(tc.ref); got.Outcome != store.MessageRefused || got.Reason != tc.reason || got.WentBack || len(agent.keys) > 0 || agent.box != tc.box {
			t.Errorf("%s: %+v, pressed %q", name, got, agent.keys)
		}
	}
	agent.box = ""
	tap.view = agent.view()
	if got := edit(b); !got.WentBack || !slices.Equal(agent.turns, []string{"B"}) || !slices.Equal(agent.messages, []string{"a"}) {
		t.Errorf("%+v: %+v", got, agent)
	}
	// Another device still shows the message that is gone.
	if got := edit(b); got.Reason != store.RefusedUnfound || got.WentBack || agent.state != "" || agent.box != "" || !slices.Equal(agent.turns, []string{"B"}) || !slices.Equal(agent.messages, []string{"a"}) {
		t.Errorf("a second time: %+v: %+v", got, agent)
	}
}

// Nothing is given up for a command that does not go. A confirmation is for new messages only.
func TestEditMessageIntoACommandThatDoesNotGo(t *testing.T) {
	for text, reason := range map[string]store.MessageRefusal{
		"/exit": store.RefusedTerminal, "/logout\nnow": store.RefusedTerminal, "/q": store.RefusedTerminal, " exit\n": store.RefusedTerminal, "/fork x": store.RefusedUnsure, "/fast": store.RefusedDefault, "/model opus": store.RefusedModel,
	} {
		agent := &goingBack{}
		sup, _, row, mine, talk := canGoBack(t, agent, "a", "b")
		got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[0].ID}, UserMessage{Text: text, Sure: true})
		if err != nil || got.Outcome != store.MessageRefused || got.Reason != reason || got.WentBack || len(agent.keys) > 0 || !slices.Equal(agent.messages, []string{"a", "b"}) {
			t.Errorf("%q: %+v, %v, pressed %q, left %q", text, got, err, agent.keys, agent.messages)
		}
	}
}

func TestEditMessageWithPhotos(t *testing.T) {
	agent := &goingBack{}
	sup, tap, row, mine, talk := canGoBack(t, agent, "a", "b")
	paste := tap.onPaste
	tap.onPaste = func() {
		if paste(); agent.restored != "" {
			tap.view = boxWith("", "❯", "[Image #1] B")
		}
	}
	got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B", Photos: []string{"/p/a.png"}})
	if err != nil || !got.WentBack || got.Reason != "" || !slices.Equal(tap.photos, []string{"/p/a.png"}) || !slices.Equal(agent.turns, []string{"B"}) {
		t.Errorf("%+v, %v: %+v, photos %q", got, err, agent, tap.photos)
	}
}

// A subagent of Claude is no turn, but a shell line of the user is not to be stopped by going back.
func TestEditMessageWhileASubagentWorks(t *testing.T) {
	for name, tc := range map[string]struct {
		row  string
		want store.MessageRefusal
	}{"only a subagent": {"⏵⏵ bypass permissions on", ""}, "a shell line too": {"⏵⏵ bypass permissions on · esc to interrupt", store.RefusedBusy}} {
		t.Run(name, func(t *testing.T) {
			agent := &goingBack{}
			sup, tap, row, mine, talk := canGoBack(t, agent, "a", "b")
			claudeSays(t, "busy", "")
			tap.view = withRow(tap.view, tc.row)
			got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
			if err != nil || got.Reason != tc.want || got.WentBack != (tc.want == "") || tc.want != "" && len(agent.keys) > 0 {
				t.Fatalf("%+v, %v, pressed %q", got, err, agent.keys)
			}
		})
	}
}

// An agent that works is not stopped for this.
func TestEditMessageLeavesWorkAlone(t *testing.T) {
	agent := &goingBack{}
	sup, _, row, mine, talk := canGoBack(t, agent, "a", "b")
	f, err := os.OpenFile(transcriptOf(t, sup, row), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(claudeWorking); err != nil {
		t.Fatal(err)
	}
	f.Close()
	got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[0].ID}, UserMessage{Text: "A"})
	if err != nil || got.Reason != store.RefusedBusy || got.WentBack || len(agent.keys) > 0 {
		t.Errorf("%+v, %v, pressed %q", got, err, agent.keys)
	}
}

// The last key was pressed, and what the terminal shows then does not prove what it did: only a
// list that is still open says that nothing has changed.
func TestEditMessageAfterTheLastKey(t *testing.T) {
	lost := errors.New("tmux is gone")
	for name, tc := range map[string]struct {
		last    func(g *goingBack, went func() error) error
		outcome store.MessageOutcome
		reason  store.MessageRefusal
		turns   int
	}{
		"not taken":              {func(*goingBack, func() error) error { return nil }, store.MessageRefused, store.RefusedUnfound, 0},
		"an empty message box":   {func(g *goingBack, went func() error) error { err := went(); g.box = ""; return err }, store.MessageUnconfirmed, "", 0},
		"another text":           {func(g *goingBack, went func() error) error { err := went(); g.box = "else"; return err }, store.MessageUnconfirmed, "", 0},
		"a fault, and it did":    {func(g *goingBack, went func() error) error { _ = went(); return lost }, store.MessageUnconfirmed, "", 1},
		"a fault, and who knows": {func(g *goingBack, went func() error) error { _ = went(); g.box = ""; return lost }, store.MessageUnconfirmed, "", 0},
		"a fault before it":      {func(*goingBack, func() error) error { return lost }, store.MessageRefused, store.RefusedUnfound, 0},
	} {
		t.Run(name, func(t *testing.T) {
			agent := &goingBack{}
			sup, tap, row, mine, talk := canGoBack(t, agent, "a", "b")
			press := tap.onKey
			tap.onKey = func(key string) error {
				if key != "Enter" || agent.state != "page" {
					return press(key)
				}
				err := tc.last(agent, func() error { return press(key) })
				tap.view = agent.view()
				return err
			}
			got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
			if err != nil || got.Outcome != tc.outcome || got.Reason != tc.reason || got.WentBack != (tc.turns > 0) || len(agent.turns) != tc.turns || agent.state != "" {
				t.Errorf("%+v, %v: %+v", got, err, agent)
			}
		})
	}
}

// Its box holds something else than the text: nobody knows whether it went back, and nothing more
// is typed.
func TestEditMessageStopsWithoutProof(t *testing.T) {
	agent := &goingBack{}
	sup, tap, row, mine, talk := canGoBack(t, agent, "a", "b")
	press := tap.onKey
	tap.onKey = func(key string) error {
		err := press(key)
		if agent.restored != "" && agent.box == "b" {
			agent.box = "something else"
			tap.view = agent.view()
		}
		return err
	}
	got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
	if err != nil || got.WentBack || got.Outcome != store.MessageUnconfirmed || got.ID == "" || len(agent.turns) > 0 || agent.box != "something else" {
		t.Errorf("%+v, %v: %+v", got, err, agent)
	}
}

// An agent does not draw all of a message. That must not stand in the way of the others.
func TestGoBackPastWhatIsDrawnOtherwise(t *testing.T) {
	dropsElements := func(m string) string {
		return strings.NewReplacer("<div>x</div>", "", "<x> <y>", "?").Replace(m)
	}
	dropsMarks := func(m string) string { return strings.NewReplacer("`", "", "**", "", "![a](b)", "a").Replace(m) }
	for _, tc := range []struct {
		name  string
		codex bool
		draw  func(string) string
		list  []string // of the agent, when it is not the conversation
		talk  []string
		to    int
		fails bool
	}{
		{name: "an element in the message", draw: dropsElements, talk: []string{"a", "fix <div>x</div> here", "c"}, to: 1},
		{name: "an element after it", draw: dropsElements, talk: []string{"a", "fix <div>x</div> here", "c"}, to: 0},
		{name: "two that look the same", draw: dropsElements, talk: []string{"fix here", "fix <div>x</div> here", "fix here"}, to: 1},
		{name: "one that cannot be compared after it", draw: dropsElements, talk: []string{"a", "is <x> <y> so", "c"}, to: 0},
		{name: "one that cannot be compared", draw: dropsElements, talk: []string{"a", "is <x> <y> so", "is <x> <y> so"}, to: 1, fails: true},
		{name: "a line for the shell", list: []string{"a", "! echo hi", "c"}, talk: []string{"a", "<bash-input>echo hi</bash-input>", "c"}, to: 0},
		{name: "Markdown in the message", codex: true, draw: dropsMarks, talk: []string{"a", "run `make test` **now**", "c"}, to: 1},
		{name: "Markdown after it", codex: true, draw: dropsMarks, talk: []string{"a", "run `make test`", "see ![a](b)", "c"}, to: 0},
		// The list has "a" twice after the picture, and the conversation once: either can be the one.
		{name: "two can be the one", codex: true, draw: dropsMarks, list: []string{"x", "a", "a", "c"}, talk: []string{"a", "![a](b)", "c"}, to: 0, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := goingBack{codex: tc.codex, draw: tc.draw, messages: tc.list}
			sup, tap, row, mine, _ := canGoBack(t, &agent, tc.talk...)
			before := slices.Clone(agent.messages)
			err, proven := agent.back(t, sup, tap, row, mine[tc.to:])
			if tc.fails {
				if err == nil || agent.restored != "" || !slices.Equal(agent.messages, before) {
					t.Errorf("%v: %+v", err, agent)
				}
				return
			}
			if err != nil || !proven || !slices.Equal(agent.messages, before[:tc.to]) {
				t.Errorf("%v, proven %v: %q", err, proven, agent.messages)
			}
		})
	}
}

// What another session sends must not come before the new message.
func TestEditMessageHoldsTheKeys(t *testing.T) {
	agent := &goingBack{}
	sup, tap, row, mine, talk := canGoBack(t, agent, "a", "b")
	press, tried := tap.onKey, 0
	tap.onKey = func(key string) error {
		err := press(key)
		tried++
		if release, ok := sup.holdKeys(row.ID); ok {
			release()
			t.Errorf("the keys were free after %q", key)
		}
		return err
	}
	paste := tap.onPaste
	tap.onPaste = func() {
		paste()
		if release, ok := sup.holdKeys(row.ID); ok {
			release()
			t.Error("the keys were free when the message was typed")
		}
	}
	got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
	if err != nil || !got.WentBack || tried == 0 || !slices.Equal(agent.turns, []string{"B"}) {
		t.Errorf("%+v, %v: %+v", got, err, agent)
	}
	if release, ok := sup.holdKeys(row.ID); !ok {
		t.Error("the keys are still held")
	} else {
		release()
	}
}

// Codex does not scroll while the end of a message is on the screen, as on a phone.
func TestGoBackWhereAMessageStartsAboveTheScreen(t *testing.T) {
	message := func(name string) string { return name + " message is long\nenough for three rows\nand then it ends" }
	talk := []string{message("The first"), message("The second"), message("The third"), message("The fourth")}
	for height := 4; height <= 26; height++ {
		for to := range talk {
			agent := goingBack{codex: true, height: height}
			sup, tap, row, mine, _ := canGoBack(t, &agent, talk...)
			err, proven := agent.back(t, sup, tap, row, mine[to:])
			if err != nil || !proven || !slices.Equal(agent.messages, talk[:to]) {
				t.Errorf("%d rows, message %d: %v, proven %v: %q", height, to, err, proven, agent.keys)
			}
		}
	}
	// The end is the same, but not the start.
	agent := goingBack{codex: true, height: 8, messages: []string{talk[0], message("Another"), talk[2]}}
	sup, tap, row, mine, _ := canGoBack(t, &agent, talk[:3]...)
	if err, _ := agent.back(t, sup, tap, row, mine[1:]); err == nil || agent.restored != "" {
		t.Errorf("%v: %+v", err, agent)
	}
}

func transcriptOf(t *testing.T, s *Supervisor, row store.Session) string {
	t.Helper()
	path, err := s.TranscriptPath(row)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// The page repeats a request when it lost the answer. That must not go back once more.
func TestARepeatedEditGoesBackOnce(t *testing.T) {
	agent := &goingBack{}
	sup, _, row, mine, talk := canGoBack(t, agent, "a", "b", "c")
	id := uuid.NewString()
	for range 2 {
		got, err := sup.EditFromChat(ctx, row.ID, id, MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
		if err != nil || !got.WentBack || got.ID != id || !slices.Equal(agent.turns, []string{"B"}) || !slices.Equal(agent.messages, []string{"a"}) {
			t.Fatalf("%+v, %v: %+v", got, err, agent)
		}
	}
}

// slowly has the list of the agent come only at that look after its command.
func (g *goingBack) slowly(tap *tap, looks int) {
	submit := tap.onSubmit
	tap.onSubmit = func() error {
		before := tap.view
		err := submit()
		tap.onView = func(now harness.Screen) harness.Screen {
			if looks--; looks > 0 {
				return before
			}
			return now
		}
		return err
	}
}

// A busy host can take longer for the list than for a step in it.
func TestEditMessageWaitsForASlowList(t *testing.T) {
	agent := &goingBack{}
	sup, tap, row, mine, talk := canGoBack(t, agent, "check it", "now check it please")
	shorten(t, map[*time.Duration]time.Duration{&rewindWait: 5 * time.Millisecond, &rewindOpenWait: 10 * time.Second})
	agent.slowly(tap, 40)
	got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "now check it please"})
	if err != nil || !got.WentBack || !slices.Equal(agent.turns, []string{"now check it please"}) || !slices.Equal(agent.messages, []string{"check it"}) {
		t.Errorf("%+v, %v: %+v", got, err, agent)
	}
}

// A screen cuts off a name that it has no room for, and then no rule is before it.
func TestEditMessageInANamedSession(t *testing.T) {
	for _, name := range []string{"probe-name", "a-name-too-long-for-the-screen…"} {
		agent := &goingBack{name: name}
		sup, _, row, mine, talk := canGoBack(t, agent, "a", "b", "c")
		got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
		if err != nil || !got.WentBack || agent.state != "" || !slices.Equal(agent.turns, []string{"B"}) || !slices.Equal(agent.messages, []string{"a"}) {
			t.Errorf("%s: %+v, %v: %+v", name, got, err, agent)
		}
	}
}

// A refusal leaves no list on the screen, also when that came too late or cannot be read.
func TestEditMessageClosesTheListItRefuses(t *testing.T) {
	unread := func(v harness.Screen) harness.Screen {
		v.Styled = strings.ReplaceAll(v.Styled, "enter to continue", "enter to go on")
		return v
	}
	for name, set := range map[string]func(*goingBack, *tap){
		"it came too late": func(g *goingBack, tap *tap) {
			shorten(t, map[*time.Duration]time.Duration{&rewindOpenWait: 0, &rewindWait: 10 * time.Second})
			g.slowly(tap, 40)
		},
		"it cannot be read": func(_ *goingBack, tap *tap) { tap.onView = unread },
		"the page to restore cannot be read": func(_ *goingBack, tap *tap) {
			tap.onView = func(v harness.Screen) harness.Screen {
				v.Styled = strings.ReplaceAll(v.Styled, "│ ", "| ")
				return v
			}
		},
		"a named session whose page to restore cannot be read": func(g *goingBack, tap *tap) {
			g.name = "probe-name"
			tap.onView = func(v harness.Screen) harness.Screen {
				v.Styled = strings.ReplaceAll(v.Styled, "│ ", "| ")
				return v
			}
		},
		"the terminal was scrolled": func(g *goingBack, tap *tap) {
			submit := tap.onSubmit
			tap.onSubmit = func() error {
				err := submit()
				tap.view.Scrolled = true
				return err
			}
		},
	} {
		agent := &goingBack{}
		sup, tap, row, mine, talk := canGoBack(t, agent, "a", "b")
		set(agent, tap)
		got, err := sup.EditFromChat(ctx, row.ID, uuid.NewString(), MessageRef{talk, mine[1].ID}, UserMessage{Text: "B"})
		if err != nil || got.Reason != store.RefusedUnfound || got.WentBack || agent.state != "" || agent.box != "" || agent.restored != "" || len(agent.turns) > 0 {
			t.Errorf("%s: %+v, %v: %+v", name, got, err, agent)
		}
	}
}
