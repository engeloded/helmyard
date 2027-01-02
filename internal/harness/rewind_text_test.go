package harness

import (
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

// What Claude Code 2.1.358 and Codex 0.180.0 showed of these messages in their lists.
func TestWhatTheListsShow(t *testing.T) {
	const section = "<section>\n  <p>two</p>\n</section>\nafter it"
	const lists = "do:\n- lists\n- **bold** and *it* and __u__\n* star"
	const code = "```go\nfunc a() {}\n```\nthen"
	const link = "see [docs](https://example.invalid/a_b) and https://example.invalid/x_y_z"
	const marks = `snake_case_name and 2*3*4 and \*esc\* &amp; &lt;x&gt;`
	const table = "| a | b |\n| --- | --- |\n| 1 | 2 |"
	claude, codex := RewindOf(store.HarnessClaude).Shows, RewindOf(store.HarnessCodex).Shows
	for _, tc := range []struct {
		name           string
		shows          func(shown, message string) bool
		shown, message string
		want           bool
	}{
		{"an element", claude, "fix  here", "fix <div>x</div> here", true},
		{"only an element", claude, "<b>bold</b>", "<b>bold</b>", true},
		{"elements of several lines", claude, "after it", section, true},
		{"no elements", claude, "a < b and c > d, x<y>z", "a < b and c > d, x<y>z", true},
		{"elements without an end", claude, `keep <Foo bar="1"/> and <br> end`, `keep <Foo bar="1"/> and <br> end`, true},
		{"the first line", claude, "do:…", lists, true},
		{"Markdown as it is", claude, marks, marks, true},
		{"another content", claude, "fix  there", "fix <div>x</div> here", false},
		{"other signs", claude, "a+b", "a-b", false},
		{"nothing", claude, "", "<b>bold</b>", false},

		{"a list", codex, "do:\nlists\nbold and it and u\nstar", lists, true},
		{"a list with numbers", codex, "one\nthree\nparen", "1. one\n3. three\n1) paren", true},
		{"code in a line", codex, "run make test now", "run `make test` now", true},
		{"a block of code", codex, "func a() {}\nthen", code, true},
		{"a link", codex, "see docs (https://example.invalid/a_b) and https://example.invalid/x_y_z", link, true},
		{"a picture", codex, "## pic pic and ---\nend", "pic ![pic](a.png) and ---\n---\nend", true},
		{"entities", codex, "snake_case_name and 234 and *esc* & <x>", marks, true},
		{"a title", codex, "# Title\ntext under gone", "# Title\ntext under ~~gone~~", true},
		{"a quote", codex, "quoted\nnot", "> quoted\nnot", true},
		{"a table", codex, " a      b\n━━━━━  ━━━━━\n 1      2", table, true},
		{"elements", codex, section, section, true},
		{"the beginning", codex, "run make…", "run `make test` now", true},
		{"other words", codex, "run make tests now", "run `make test` now", false},
		{"other signs without Markdown", codex, "a+b", "a-b", false},
		{"nothing", codex, "", "**", false},
	} {
		if got := tc.shows(tc.shown, tc.message); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}
