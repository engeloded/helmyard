package agentconf

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestAPlanStandsForAllOfAText(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	text := func(last string) Changes {
		var b strings.Builder
		for i := range 200 {
			fmt.Fprintln(&b, "line", i)
		}
		return Changes{cl: {Instructions: &NewText{Text: b.String() + last + "\n", Revision: "none"}}}
	}
	plan, err := r.s.Preview(ctx, text("shown"))
	if err != nil {
		t.Fatal(err)
	}
	if lines := plan.Files[0].Lines; len(lines) != 201 || lines[200] != "+ shown" {
		t.Error("the whole change is shown", len(lines), lines[len(lines)-1])
	}
	if err := r.s.Save(ctx, text("other"), plan.ID); !errors.Is(err, ErrChanged) {
		t.Error(err)
	}
	// Also what no line tells: here only the end of the last line differs.
	end := func(s string) Changes {
		return Changes{cl: {Instructions: &NewText{Text: s, Revision: "none"}}}
	}
	a, _ := r.s.Preview(ctx, end("x"))
	b, _ := r.s.Preview(ctx, end("x\n"))
	if a.ID == b.ID {
		t.Error("two texts with one id")
	}
}

func TestLineEndsStay(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct{ was, sent, want string }{
		{"a\r\nb\r\nc\r\n", "a\nB\nnew\nc\n", "a\r\nB\r\nnew\r\nc\r\n"},
		{"a\r\nb\nc\r\n", "a\nb\nc\nd\n", "a\r\nb\nc\r\nd\r\n"},
		{"a\nb\n", "a\r\nB\r\n", "a\nB\n"},
		{"a\r\nb", "a\nb\nc", "a\r\nb\r\nc"},
		{"a\r\nb\r\n", "a\nb", "a\r\nb"},
	} {
		r.put(".claude/CLAUDE.md", c.was)
		r.save(Changes{cl: {Instructions: &NewText{Text: c.sent, Revision: r.agent(cl).Instructions.Revision}}})
		if got := r.get(".claude/CLAUDE.md"); got != c.want {
			t.Errorf("%q: %q, want %q", c.was, got, c.want)
		}
	}
	r.put(".claude/CLAUDE.md", "a\r\nb\r\n")
	same := Changes{cl: {Instructions: &NewText{Text: "a\nb\n", Revision: r.agent(cl).Instructions.Revision}}}
	if plan, err := r.s.Preview(context.Background(), same); err != nil || len(plan.Files) != 0 {
		t.Error("a browser's line ends are no change", plan, err)
	}
}

func TestEveryArgumentIsLookedAt(t *testing.T) {
	for _, arg := range []string{
		"postgres://me:pw@db/x", "--dsn=postgres://me:pw@db/x", "https://x.example/s/abcdef0123456789abcdef/mcp", "https://x.example/?k=abcdef0123456789abcdef",
		"abcdef0123456789abcdef", "--id=abcdef0123456789abcdef", "4f3c2b1a-aaaa-4bbb-8ccc-0123456789ab",
	} {
		c := ServerChange{Name: "n", Do: "add", Command: []string{"npx", "-y", "@a/b", arg, "last"}}
		if err := c.check(); err == nil || !strings.Contains(err.Error(), "hold a key") {
			t.Error(arg, err)
		}
	}
	fine := ServerChange{Name: "n", Do: "add", Command: []string{"/home/me/project2/bin/run", "@modelcontextprotocol/server-s3-files2", "mcp-server-sqlite3@1.2.3", "https://x.example/v1/mcp", "me@example.com"}}
	if err := fine.check(); err != nil {
		t.Error(err)
	}
}

func TestServersThatARuleBlocks(t *testing.T) {
	r := newRig(t)
	r.put(".claude.json", `{"mcpServers": {
		"cmd": {"command": "npx", "args": ["-y", "SECRET"]}, "cmd2": {"command": "npx", "args": ["-y"]},
		"web": {"type": "http", "url": "https://MCP.example.com/SECRET"}, "port": {"type": "http", "url": "https://mcp.example.com:8443/x"},
		"var": {"command": "${HOME}/x"}}}`)
	r.put(".claude/settings.json", `{"deniedMcpServers": [{"serverCommand": ["npx", "-y", "SECRET"]}, {"serverUrl": "https://mcp.example.com/*"}]}`)
	got := map[string]Server{}
	for _, s := range r.agent(cl).MCP {
		got[s.Name] = s
	}
	for name, blocked := range map[string]bool{"cmd": true, "cmd2": false, "web": true, "port": false, "var": false} {
		s := got[name]
		if s.Blocked != blocked || s.On == blocked || (s.Note != "") != (blocked || name == "var") || strings.Contains(s.Note, "SECRET") {
			t.Errorf("%+v", s)
		}
	}
	r.refused(Changes{cl: {MCP: []ServerChange{{Name: "web", Do: "on"}}}}, "in the file")
	r.save(Changes{cl: {MCP: []ServerChange{{Name: "web", Do: "remove"}}}})
	for _, c := range []struct {
		pattern, url string
		want         bool
	}{
		{"https://x.com", "https://x.com/any", true}, {"https://x.com", "https://x.com:8443/any", false}, {"https://x.com:*/*", "https://x.com:8443/a", true},
		{"https://*.x.com/*", "https://a.x.com:99/b", true}, {"https://*.x.com/*", "https://x.com/b", false}, {"*://x.com/*", "http://x.com/b", true},
		{"https://x.com/a", "https://x.com/A", false}, {"https://x.com/*", "http://x.com/a", false}, {"https://x.com./a", "https://x.com/a", true},
	} {
		if got, _ := matchesURL(c.pattern, c.url); got != c.want {
			t.Error(c.pattern, c.url, got)
		}
	}
}
