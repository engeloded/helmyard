package transcript

import "testing"

func TestWithoutPastes(t *testing.T) {
	const open, shut = `<pasted_content id="a">`, `</pasted_content id="a">`
	for name, tc := range map[string]struct{ in, want string }{
		"no paste":          {"one\ntwo", "one\ntwo"},
		"the whole text":    {open + "\none\ntwo\n" + shut, "one\ntwo"},
		"the old end":       {open + "\none\n</pasted_content>", "one"},
		"after photo marks": {"[Image #1] \n\n" + open + "\none\n" + shut + "\n", "[Image #1] \n\none\n"},
		"text around":       {"see " + open + "one" + shut + " there", "see one there"},
		"two pastes": {open + "one" + shut + " or " + `<pasted_content id="b">two</pasted_content id="b">`,
			"one or two"},
		"tags in a paste": {open + `see <pasted_content id="b">x</pasted_content>` + shut,
			`see <pasted_content id="b">x</pasted_content>`},
		"without an id": {"<pasted_content>a <pasted_content>b</pasted_content></pasted_content>",
			"a <pasted_content>b</pasted_content>"},
		"unclosed":    {open + "one", open + "one"},
		"only an end": {"one</pasted_content>", "one</pasted_content>"},
		"a like tag":  {"<pasted_content_example>x</pasted_content_example>", "<pasted_content_example>x</pasted_content_example>"},
	} {
		if got := WithoutPastes(tc.in); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
