package harness

import (
	"slices"
	"strings"
	"testing"
)

func TestEndsSignIn(t *testing.T) {
	const link = "https://login.example/authorize?client_id=c&redirect_uri=http%3A%2F%2Flocalhost%3A4978%2Fcallback&state=S1"
	for address, want := range map[string]bool{
		"http://localhost:4978/callback?code=C&state=S1":              true,
		"http://localhost:4978/callback?error=denied&state=S1":        true,
		"http://localhost:4978/callback?code=C&state=S2":              false,
		"http://localhost:4978/callback?state=S1":                     false,
		"http://localhost:4979/callback?code=C&state=S1":              false,
		"http://localhost:4978/other?code=C&state=S1":                 false,
		"https://localhost:4978/callback?code=C&state=S1":             false,
		"http://a@localhost:4978/callback?code=C&state=S1":            false,
		"http://localhost:4978/callback?code=C&state=S1#\x1b[201~\r1": false,
		"http://localhost:4978/callback?code=C&state=S1 1":            false,
		"rm -rf": false,
	} {
		if got := EndsSignIn(link, address); got != want {
			t.Errorf("%q: %t", address, got)
		}
	}
	if EndsSignIn("https://login.example/authorize", "?code=C&state=") || EndsSignIn("", "") {
		t.Error("a link that names no end")
	}
}

func TestCodexServers(t *testing.T) {
	short := "/mcp\n\n🔌  MCP Tools\n\n  • broken: failed (0 tools)\n  • calendar: authentication required (0 tools)\n  • docs: connected (3 tools)\n  • mail: disabled (0 tools)\n  • new: starting (0 tools)\n\n  Use /mcp verbose for tools and resources."
	page := codexServersAnswer("/mcp", short)
	if page == nil || page.More != "/mcp verbose" || len(page.Notes) != 1 || !strings.Contains(page.Notes[0], "codex mcp login calendar") {
		t.Fatalf("%+v", page)
	}
	want := []Server{{Name: "broken", State: ServerFailed}, {Name: "calendar", State: ServerSignIn}, {Name: "docs", State: ServerOn, Note: "3 tools"}, {Name: "mail", State: ServerOff}, {Name: "new", Note: "starting"}}
	if !slices.EqualFunc(page.Servers, want, func(a, b Server) bool {
		return a.Name == b.Name && a.State == b.State && a.Note == b.Note && a.Tools == nil
	}) {
		t.Fatalf("%+v", page.Servers)
	}

	// The first one has lost its name.
	verbose := "    • Tools: lost\n\n  • tui: connected (3 tools)\n    • Auth: Bearer token\n    • Tools: create_thread, fork_thread,\nlist_threads\n    • Resources: (none)\n\n  • mail: disabled (0 tools)\n    • Auth: Unsupported\n    • Tools: (none)"
	page = codexServersAnswer("/mcp", verbose)
	if page == nil || page.More != "" || len(page.Servers) != 2 || !slices.Equal(page.Servers[0].Tools, []string{"create_thread", "fork_thread", "list_threads"}) || page.Servers[1].Tools != nil {
		t.Fatalf("%+v", page)
	}
	for _, text := range []string{"• Loading MCP inventory…", "/mcp\n\n◦ Loading MCP inventory…", "• Loading MCP inventory…\n\n⚠ One is slow\n  • of them"} {
		if page = codexServersAnswer("/mcp", text); page == nil || page.Kind != ServersLoading || page.More != "" {
			t.Errorf("%q: %+v", text, page)
		}
	}
	if codexServersAnswer("/ps", short) != nil || codexServersAnswer("/mcp", "■ Usage: /mcp [verbose | login <name>]") != nil {
		t.Error("another answer is taken for the servers")
	}
}

// As Codex 0.180.0 writes it on a screen of 43 columns.
func TestCodexServersOnASmallScreen(t *testing.T) {
	const text = "🔌  MCP Tools\n\n  • calendar: authentication required (0\ntools)\n    • Auth: Unsupported\n    • Tools: (none)\n\n  • docs: connected (3 tools)\n    • Auth: Unsupported\n    • Tools: delete_page, read_page,\nsearch_docs\n    • Resources: (none)\n\n" +
		"  • mail: gone away: npx mail --key S1\n    • Tools: lost"
	page := codexServersAnswer("/mcp", text)
	if page == nil || len(page.Servers) != 2 || page.Servers[0].Name != "calendar" || page.Servers[0].State != ServerSignIn || page.Servers[0].Tools != nil {
		t.Fatalf("%+v", page)
	}
	if got := page.Servers[1].Tools; !slices.Equal(got, []string{"delete_page", "read_page", "search_docs"}) {
		t.Errorf("%q", got)
	}
	// Another version could write the command of a server there.
	unread := codexServersAnswer("/mcp", "🔌  MCP Tools\n\n  • docs\n    • Command: npx docs --key S1")
	if unread == nil || unread.Kind != ServersUnread || strings.Contains(unread.Text(), "S1") || strings.Contains(page.Text(), "S1") {
		t.Errorf("%+v", unread)
	}
}
