package main

import (
	"io"
	"slices"
	"strings"
	"testing"
)

const someConversations = `{"agent":"codex","more":true,"items":[
	{"id":"c1","title":"The build","first":"fix\u001b[31m it","last":"ship it","cwd":"/w/app","branch":"main","updated_at":"2030-01-02T03:04:05Z","session":{"id":"s","name":"n","live":false,"keeps_mode":"yolo"}},
	{"id":"c2","first":"docs","cwd":"/w/gone","folder_gone":true,"updated_at":"2030-01-02T03:04:05Z"}]}`

// typing has the user type this, nil for no terminal.
func typing(t *testing.T, text *string) {
	before := person
	t.Cleanup(func() { person = before })
	person = func() io.Reader {
		if text == nil {
			return nil
		}
		return strings.NewReader(*text)
	}
}

func TestResumeOfAConversation(t *testing.T) {
	d := daemonIn(t)
	d.conversations = someConversations
	say := func(text string) *string { return &text }
	const all, resumed = "GET /api/conversations?agent=codex&q=", `POST /api/conversations/c1/resume {"agent":"codex","permission_mode":""}`
	for _, c := range []struct {
		name  string
		typed *string
		args  []string
		asked []string
		shown string
	}{
		{"only a list without a terminal", nil, []string{"resume"}, []string{"GET /api/conversations?agent=&q="}, "/w/gone, its folder is gone"},
		{"an agent and a number", say("2\n1\n"), []string{"resume"}, []string{"GET /api/agents", all, resumed}, "tmux attach"},
		{"a search first", say("the docs\n1\n"), []string{"resume", "--agent", "codex"}, []string{all, all + "the+docs", resumed}, "and others"},
		{"what a session keeps", nil, []string{"resume", "--agent", "codex"}, []string{all}, "(main), resumes with permissions yolo"},
		{"nothing chosen", say("\n"), []string{"resume", "--agent", "codex", "--search", "x"}, []string{all + "x"}, "ship it"},
		{"by its id", nil, []string{"resume", "c1", "--agent", "codex", "--permissions", "yolo"}, []string{strings.Replace(resumed, `:""`, `:"yolo"`, 1)}, "tmux attach"},
		{"with a model and an effort", nil, []string{"resume", "c1", "--agent", "codex", "--model", "m", "--effort", "low"}, []string{`POST /api/conversations/c1/resume {"agent":"codex","effort":"low","model":"m","permission_mode":""}`}, "tmux attach"},
		{"as JSON", say("1\n"), []string{"resume", "--json", "--agent", "codex"}, []string{all}, `"folder_gone":true`},
	} {
		d.asked = nil
		typing(t, c.typed)
		code, out := command(c.args...)
		if code != exitOK || !slices.Equal(d.asked, c.asked) || !strings.Contains(out, c.shown) {
			t.Errorf("%s: %d %q\n%s", c.name, code, d.asked, out)
		}
		if strings.Contains(out, "\x1b") {
			t.Errorf("%s: a message steers the terminal", c.name)
		}
	}
	for _, args := range [][]string{{"resume", "a", "b"}, {"resume", "a", "--search", "x"}, {"resume", "a", "--permissions", "ask"}, {"resume", "--", "x"}} {
		if code, _ := command(args...); code != exitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
}
