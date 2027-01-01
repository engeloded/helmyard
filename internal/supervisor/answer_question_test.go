package supervisor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// asking has the agent show the dialog, and returns the question's place in its conversation.
func (k *talk) asking(t *testing.T, d *claudeDialog) QuestionRef {
	t.Helper()
	k.fresh(t)
	type option struct {
		Label       string `json:"label"`
		Description string `json:"description,omitempty"`
	}
	type question struct {
		Question string   `json:"question"`
		Header   string   `json:"header"`
		Multi    bool     `json:"multiSelect"`
		Options  []option `json:"options"`
	}
	var in struct {
		Questions []question `json:"questions"`
	}
	for _, q := range d.questions {
		out := question{Question: q.Text, Header: q.Header, Multi: q.Multi}
		for _, o := range q.Options {
			out.Options = append(out.Options, option{o.Label, o.Description})
		}
		in.Questions = append(in.Questions, out)
	}
	input, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"type":"assistant","timestamp":"` + stamp() + `","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","id":"t1","name":"AskUserQuestion","input":` + string(input) + `}]}}` + "\n"
	k.write(t, claudeFinished+line)
	k.view = d.view()
	k.onKey = func(key string) error {
		over := d.closed
		d.press(key)
		k.view = d.view()
		if over || !d.closed || d.silent {
			return nil
		}
		return writeDown(k.path, d.questions, d.result)
	}
	k.onPasteText = func(text string) { d.paste(text); k.view = d.view() }
	file, err := k.Conversation(ctx, k.row.ID)
	if err != nil {
		t.Fatal(err)
	}
	page, err := chat.Latest(file)
	if err != nil {
		t.Fatal(err)
	}
	return QuestionRef{page.Conversation, page.Entries[len(page.Entries)-1].ID}
}

// stamp dates a line now: a question from before the agent started is not answered any more.
func stamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// writeDown adds what came of the question to the conversation, as Claude does. Without answers
// it was declined.
func writeDown(path string, questions []chat.Question, result [][]string) error {
	line := `{"type":"user","timestamp":"` + stamp() + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"The user doesn't want to proceed"}]}}`
	if result != nil {
		answers := map[string]string{}
		for i, q := range questions {
			answers[q.Text] = strings.Join(result[i], ", ")
		}
		raw, err := json.Marshal(answers)
		if err != nil {
			return err
		}
		line = `{"type":"user","timestamp":"` + stamp() + `","toolUseResult":{"answers":` + string(raw) + `},"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	return errors.Join(err, f.Close())
}

func TestAnswerQuestion(t *testing.T) {
	k := newTalk(t)
	at := func(d *claudeDialog, page int) *claudeDialog { d.page = page; return d }
	written := openDialog(sizes)
	written.chosen[0][4], written.own[0] = true, "Tiny"
	before := openDialog(colour, sizes)
	before.page, before.chosen[0][1], before.chosen[1][1] = 2, true, true
	for _, tc := range []struct {
		name    string
		dialog  *claudeDialog
		answers []QuestionAnswer
		want    [][]string
	}{
		{"one of several", openDialog(colour), []QuestionAnswer{{Choices: []int{1}}}, [][]string{{"Blue"}}},
		{"own words", openDialog(colour), []QuestionAnswer{{Own: " Green,\nor so "}}, [][]string{{"Green, or so"}}},
		{"several", openDialog(sizes), []QuestionAnswer{{Choices: []int{2, 0}}}, [][]string{{"Small", "Large"}}},
		{"several and own words", openDialog(sizes), []QuestionAnswer{{Choices: []int{1}, Own: "Tiny"}}, [][]string{{"Medium", "Tiny"}}},
		{"own words that are there", written, []QuestionAnswer{{Choices: []int{1}, Own: "Tiny"}}, [][]string{{"Medium", "Tiny"}}},
		{"two questions", openDialog(colour, sizes), []QuestionAnswer{{Choices: []int{0}}, {Choices: []int{1}}}, [][]string{{"Red"}, {"Medium"}}},
		{"two with own words", openDialog(sizes, colour), []QuestionAnswer{{Own: "Tiny, too"}, {Own: "Green"}}, [][]string{{"Tiny, too"}, {"Green"}}},
		{"someone chose others before", before, []QuestionAnswer{{Choices: []int{1}}, {Choices: []int{1}}}, [][]string{{"Blue"}, {"Medium"}}},
		{"someone looked at the last page", at(openDialog(colour, sizes), 2), []QuestionAnswer{{Choices: []int{0}}, {Choices: []int{1}}}, [][]string{{"Red"}, {"Medium"}}},
	} {
		for _, named := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, named %t", tc.name, named), func(t *testing.T) {
				d := *tc.dialog
				d.named, d.own, d.chosen = named, slices.Clone(d.own), nil
				for _, chosen := range tc.dialog.chosen {
					c := map[int]bool{}
					for k, v := range chosen {
						c[k] = v
					}
					d.chosen = append(d.chosen, c)
				}
				ref := k.asking(t, &d)
				m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, tc.answers)
				if err != nil || m.Outcome != store.MessageDelivered {
					t.Fatalf("outcome %q %q, %v; pressed %q", m.Outcome, m.Reason, err, k.keys)
				}
				if fmt.Sprint(d.result) != fmt.Sprint(tc.want) {
					t.Errorf("answered %q, want %q", d.result, tc.want)
				}
			})
		}
	}
}

// Nothing is pressed for a question that is not on the screen as it is in the conversation, and
// nothing more once the screen is not as expected.
func TestAnswerQuestionStops(t *testing.T) {
	k := newTalk(t)
	answers := []QuestionAnswer{{Choices: []int{0}}, {Choices: []int{1}}}
	one := func(q chat.Question, options ...string) chat.Question {
		q.Options = nil
		for _, label := range options {
			q.Options = append(q.Options, chat.Option{Label: label})
		}
		return q
	}
	foreign := openDialog(colour, sizes)
	foreign.chosen[1][4], foreign.own[1] = true, "by someone else"
	stuck := openDialog(colour, sizes)
	stuck.stuck = "2"
	writing := openDialog(colour, sizes)
	writing.cursor, writing.writing = 3, true
	for _, tc := range []struct {
		name  string
		shown *claudeDialog
		alter func(harness.Screen) harness.Screen
		want  store.MessageOutcome
		keys  string
	}{
		{name: "another option", shown: openDialog(one(colour, "Red", "Green"), sizes), want: store.MessageRefused},
		{name: "an option that only begins alike", shown: openDialog(one(colour, "Red", "Blue and all the rest"), sizes), want: store.MessageRefused},
		{name: "one more option", shown: openDialog(one(colour, "Red", "Blue", "Delete everything"), sizes), want: store.MessageRefused},
		{name: "a description that is another", shown: openDialog(one(colour, "Red", "Blue"), sizes), want: store.MessageRefused},
		{name: "a question that only ends alike", shown: openDialog(chat.Question{Text: "Not Which colour?", Options: colour.Options}, sizes), want: store.MessageRefused},
		{name: "no dialog", shown: &claudeDialog{closed: true}, want: store.MessageRefused},
		{name: "someone writes there", shown: writing, want: store.MessageRefused},
		{name: "scrolled once more after the first key", shown: openDialog(colour, sizes), alter: func(v harness.Screen) harness.Screen { v.Scrolled = true; return v }, want: store.MessageUnconfirmed, keys: "1"},
		{name: "a dialog that ended above a prompt", shown: openDialog(colour, sizes), alter: func(v harness.Screen) harness.Screen { v.Styled += "\n$ "; return v }, want: store.MessageRefused},
		{name: "a dialog without its beginning", shown: openDialog(colour, sizes), alter: func(v harness.Screen) harness.Screen {
			v.Styled = strings.ReplaceAll(v.Styled, "─", "") + "\n ↑ 5 more lines"
			return v
		}, want: store.MessageRefused},
		{name: "a key without effect", shown: stuck, want: store.MessageUnconfirmed, keys: "1 2"},
		{name: "words of someone else", shown: foreign, want: store.MessageUnconfirmed, keys: "1 2 4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := k.asking(t, openDialog(colour, sizes))
			show := func() {
				if k.view = tc.shown.view(); tc.alter != nil {
					k.view = tc.alter(k.view)
				}
			}
			show()
			k.onKey = func(key string) error { tc.shown.press(key); show(); return nil }
			m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, answers)
			if err != nil || m.Outcome != tc.want || strings.Join(k.keys, " ") != tc.keys || len(tc.shown.result) > 0 {
				t.Fatalf("outcome %q, want %q, %v; pressed %q, want %q, answered %q", m.Outcome, tc.want, err, k.keys, tc.keys, tc.shown.result)
			}
		})
	}
}

// Whatever the screen shows, only the conversation tells that an answer arrived.
func TestAnswerQuestionConfirmed(t *testing.T) {
	k := newTalk(t)
	yes := [][]string{{"Red"}, {"Medium"}}
	for _, tc := range []struct {
		name   string
		before [][]string // answered so before the first key
		during func(path string) error
		keys   int
		want   store.MessageOutcome
	}{
		{name: "it was answered before", before: yes, want: store.MessageRefused},
		{name: "nothing is written down", want: store.MessageUnconfirmed, keys: 4},
		{name: "someone else answers meanwhile", during: func(path string) error {
			return writeDown(path, []chat.Question{colour, sizes}, [][]string{{"Blue"}, {"Small"}})
		}, want: store.MessageUnconfirmed, keys: 1},
		{name: "a newer question comes", during: func(path string) error {
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				return err
			}
			_, err = f.WriteString(`{"type":"assistant","timestamp":"` + stamp() + `","message":{"content":[{"type":"tool_use","id":"t2","name":"AskUserQuestion","input":{"questions":[{"question":"Which colour?","options":[{"label":"Red"}]}]}}]}}` + "\n")
			return errors.Join(err, f.Close())
		}, want: store.MessageUnconfirmed, keys: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := openDialog(colour, sizes)
			d.silent = true
			ref := k.asking(t, d)
			file, err := k.Conversation(ctx, k.row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.before != nil {
				if err := writeDown(file.Path, d.questions, tc.before); err != nil {
					t.Fatal(err)
				}
			}
			press := k.onKey
			k.onKey = func(key string) error {
				if len(k.keys) == 1 && tc.during != nil {
					return errors.Join(press(key), tc.during(file.Path))
				}
				return press(key)
			}
			m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, []QuestionAnswer{{Choices: []int{0}}, {Choices: []int{1}}})
			if err != nil || m.Outcome != tc.want || len(k.keys) != tc.keys {
				t.Fatalf("outcome %q, want %q, %v; pressed %q", m.Outcome, tc.want, err, k.keys)
			}
		})
	}
}

// The agent can end between two keys. What is left in its pane is a shell.
func TestAnswerQuestionAgentEnds(t *testing.T) {
	k := newTalk(t)
	d := openDialog(colour, sizes)
	ref := k.asking(t, d)
	press := k.onKey
	k.onKey = func(key string) error { k.ends(t); return press(key) }
	m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, []QuestionAnswer{{Choices: []int{0}}, {Choices: []int{1}}})
	if err != nil || m.Outcome != store.MessageUnconfirmed || strings.Join(k.keys, " ") != "1" {
		t.Fatalf("outcome %q, %v; pressed %q", m.Outcome, err, k.keys)
	}
}

func TestAnswerQuestionThatDoesNotFit(t *testing.T) {
	k := newTalk(t)
	ref := k.asking(t, openDialog(colour, sizes))
	for name, answers := range map[string][]QuestionAnswer{
		"too few":        {{Choices: []int{0}}},
		"none":           {{Choices: []int{0}}, {Own: "  "}},
		"two of one":     {{Choices: []int{0, 1}}, {Choices: []int{0}}},
		"no such option": {{Choices: []int{2}}, {Choices: []int{0}}},
		"a mark at end":  {{Own: "Done ✔ "}, {Choices: []int{0}}},
		"too long":       {{Own: strings.Repeat("x", maxAnswerRunes+1)}, {Choices: []int{0}}},
	} {
		if _, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, answers); !errors.Is(err, ErrBadAnswer) || len(k.keys) > 0 {
			t.Errorf("%s: %v, pressed %q", name, err, k.keys)
		}
	}
	many := chat.Question{Text: "Which?"}
	for range 9 {
		many.Options = append(many.Options, chat.Option{Label: "x"})
	}
	if typeable([]chat.Question{many}) || !typeable([]chat.Question{{Options: many.Options[:8]}}) {
		t.Error("a digit chooses one of nine lines")
	}
	ref.Entry = "0.0"
	if _, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, nil); !errors.Is(err, chat.ErrNoEntry) {
		t.Errorf("an entry that asks nothing: %v", err)
	}
}

// A phone's Terminal leaves the pane too small for a long question.
func TestAnswerQuestionHasRoom(t *testing.T) {
	k := newTalk(t)
	d := openDialog(colour)
	ref := k.asking(t, d)
	k.roomy = d.view()
	k.view = harness.Screen{Styled: "   4. White\n ↑ 5 more lines\n  enter to select · esc to cancel"}
	m, err := k.AnswerFromChat(ctx, k.row.ID, uuid.NewString(), ref, []QuestionAnswer{{Choices: []int{1}}})
	if err != nil || m.Outcome != store.MessageDelivered || fmt.Sprint(d.result) != "[[Blue]]" {
		t.Fatalf("%+v, %v; chose %q", m, err, d.result)
	}
}

func TestDeclineQuestion(t *testing.T) {
	k := newTalk(t)
	d := openDialog(colour, sizes)
	ref := k.asking(t, d)
	for _, want := range []store.MessageOutcome{store.MessageDelivered, store.MessageRefused} { // it is gone the second time
		m, err := k.DeclineFromChat(ctx, k.row.ID, ref)
		if err != nil || m.Outcome != want || strings.Join(k.keys, " ") != "Escape" || len(d.result) > 0 {
			t.Fatalf("outcome %q, want %q, %v; pressed %q", m.Outcome, want, err, k.keys)
		}
	}
}

// The agent was killed while it asked, and was started again: it does not ask any more.
func TestAnswerQuestionOfAnEarlierProcess(t *testing.T) {
	k := newTalk(t)
	d := openDialog(colour, sizes)
	ref := k.asking(t, d)
	raw, err := os.ReadFile(k.path)
	if err != nil {
		t.Fatal(err)
	}
	// Of the same length, so that the reference still points at the call.
	year := `"timestamp":"` + time.Now().UTC().Format("2006")
	old := strings.ReplaceAll(string(raw), year, `"timestamp":"2000`)
	if err := os.WriteFile(k.path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := k.DeclineFromChat(ctx, k.row.ID, ref)
	if err != nil || m.Outcome != store.MessageRefused || len(k.keys) > 0 {
		t.Fatalf("outcome %q, %v; pressed %q", m.Outcome, err, k.keys)
	}
	file, err := k.Conversation(ctx, k.row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if asked, err := chat.ReadAsked(file, ref.Conversation, ref.Entry); err != nil || asked.Open() {
		t.Fatalf("open = %t, %v", asked.Open(), err)
	}
}

func TestAnswerText(t *testing.T) {
	text := answerText([]chat.Question{colour, sizes}, []QuestionAnswer{{Choices: []int{1}}, {Choices: []int{0}, Own: "Tiny"}})
	if want := "Which colour?\nBlue\n\n" + sizes.Text + "\nSmall, Tiny"; text != want {
		t.Errorf("answers = %q, want %q", text, want)
	}
}
