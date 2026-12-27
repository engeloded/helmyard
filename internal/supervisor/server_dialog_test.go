package supervisor

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

func claudePages(t *testing.T) (map[string]harness.Screen, func(name string) *harness.ServersPage) {
	t.Helper()
	screens := recordedScreens(t, "server_screens.txt")
	if len(screens) != 32 {
		t.Fatalf("%d screens", len(screens))
	}
	to := recipient{row: store.Session{Harness: store.HarnessClaude}}
	return screens, func(name string) *harness.ServersPage {
		rows, no := to.dialogIn(screens[name])
		if no != "" {
			t.Fatalf("%s: %q", name, no)
		}
		page := to.serversPage(rows)
		if page == nil {
			t.Fatalf("%s is not read", name)
		}
		return page
	}
}

func TestClaudeServerPages(t *testing.T) {
	_, read := claudePages(t)
	list := read("servers-list")
	var got []string
	for _, s := range list.Servers {
		if s.Group != "User MCPs" {
			t.Errorf("%+v has no group", s)
		}
		got = append(got, strings.TrimRight(s.Name+" "+string(s.State)+" "+s.Note, " "))
	}
	if want := []string{"broken failed", "calendar on 40 tools", "docs on 3 tools", "headers failed", "mail off"}; list.Kind != harness.ServersList || !slices.Equal(got, want) || list.Cut {
		t.Errorf("%q", got)
	}
	if s := read("servers-list-45").Servers[1]; s.State != harness.ServerSignIn || s.Note != "" || s.Line != "⚠ calendar   needs sign-in" {
		t.Errorf("%+v", s)
	}

	lines := func(p *harness.ServersPage) (all []string) {
		for _, a := range p.Actions {
			all = append(all, a.Line)
		}
		return all
	}
	for name, want := range map[string][]string{
		"server-failed":           {"Reconnect", "Disable in this project"},
		"server-connected":        {"View tools", "Reconnect", "Disable in this project"},
		"server-off":              {"Enable"},
		"server-login-45":         {"Authenticate", "Disable in this project"},
		"server-authenticated-45": {"View tools", "Re-authenticate", "Clear authentication", "Reconnect", "Disable in this project"},
	} {
		p := read(name)
		if p.Kind != harness.ServersOne || !slices.Equal(lines(p), want) || p.Facts[0].Name != "Status" {
			t.Errorf("%s: %q, %+v", name, lines(p), p.Facts)
		}
		for _, a := range p.Actions {
			if quiet := a.Line == "Reconnect" || a.Line == "View tools"; (a.Reach == "") != quiet || a.Loses != (a.Line == "Clear authentication") {
				t.Errorf("%s: %+v", name, a)
			}
		}
	}
	if p := read("server-headers-again"); len(p.Notes) != 1 || p.Notes[0] != "The agent says more about this in Terminal." {
		t.Errorf("%q", p.Notes)
	}

	if p := read("server-tools"); p.Title != "docs" || len(p.Tools) != 3 || p.Tools[2].Name != "delete_page" || p.Tools[2].Note != "destructive" {
		t.Errorf("%+v", p)
	}
	if p := read("server-tools-45"); len(p.Tools) != 15 || p.Above != 0 || p.Below != 25 {
		t.Errorf("%+v", p)
	}
	if p := read("server-tool"); p.Kind != harness.ServersTool || p.Title != "search_docs" || !strings.Contains(p.Notes[0], "q (required): string") {
		t.Errorf("%+v", p)
	}

	for name, takes := range map[string]bool{"login": true, "login-45": true, "login-pasted": false, "login-refused": true, "login-46x28": true, "login-46x28-end": true} {
		p := read(name)
		if p.Kind != harness.ServersSignIn || (p.Title != "calendar") != (name == "login-46x28-end") || !strings.HasSuffix(p.Link, "resource=http%3A%2F%2F127.0.0.1%3A48732%2Fmcp") || p.TakesAddress != takes || p.FieldShown == (name == "login-45") || p.Cut {
			t.Errorf("%s: %+v", name, p)
		}
	}
	if p := read("login-refused"); len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "did not take that address") {
		t.Errorf("%q", p.Notes)
	}
	if p := read("reconnecting"); p.Kind != harness.ServersSignIn || p.Link != "" || p.TakesAddress {
		t.Errorf("before the link is there: %+v", p)
	}
}

// Pages that are higher or wider than the screen say what is in sight, and go on.
func TestServerPagesOnASmallScreen(t *testing.T) {
	_, read := claudePages(t)
	for name, want := range map[string]struct {
		kind           harness.ServersKind
		title          string
		lines          int
		earlier, later bool
	}{
		"long-43":                {harness.ServersOne, "", 0, true, true},
		"long-43-middle":         {harness.ServersOne, "", 0, true, true},
		"long-43-top":            {harness.ServersOne, "longargs", 0, false, true},
		"long-34":                {harness.ServersOne, "", 0, true, true},
		"long-26-only-arguments": {harness.ServersUnread, "", 0, true, true},
		"long-name-34":           {harness.ServersOne, "a-server-with-a-very-long-name-that-ends-in-a", 3, false, false},
		"long-name-tools-34":     {harness.ServersTools, "a-server-with-a-very-long-name-that-ends-in-a", 3, false, false},
		"many-tools-43":          {harness.ServersTools, "many", 13, false, false},
	} {
		p := read(name)
		if p.Kind != want.kind || p.Title != want.title || len(p.Actions)+len(p.Tools) != want.lines || p.Earlier != want.earlier || p.Later != want.later || p.Cut {
			t.Errorf("%s: %+v", name, p)
		}
	}
	for name, below := range map[string]int{"many-servers-43": 10, "many-servers-43-scrolled": 10, "names-alike-43": 0} {
		p := read(name)
		if p.Kind != harness.ServersList || p.Below != below || len(p.Servers) < 9 || p.Servers[2].Line == "" {
			t.Errorf("%s: %+v", name, p)
		}
		// The first two differ only in what is cut off.
		if p.Servers[0].Line != "" || p.Servers[1].Line != "" || len(p.Notes) != 1 || !strings.Contains(p.Notes[0], "cut off alike") {
			t.Errorf("%s: %+v, %q", name, p.Servers[:2], p.Notes)
		}
	}
	// A notice of Claude covers most of the rule above the menu, such as after many arrows.
	if p := read("many-servers-43-notice"); p.Kind != harness.ServersList || p.Above != 8 || p.Servers[1].Name != "srv01" {
		t.Errorf("below a notice: %+v", p)
	}
	// Of any list only the title can be out of sight.
	screens, _ := claudePages(t)
	to := recipient{row: store.Session{Harness: store.HarnessClaude}}
	for name, kind := range map[string]harness.ServersKind{"many-servers-43-scrolled": harness.ServersList, "many-tools-43": harness.ServersTools} {
		rows := screens[name].Rows()
		part := dialogPart(rows)
		if p := to.serversPage(append([]string{strings.Repeat("▔", 40)}, part[3:]...)); p == nil || p.Kind != kind || p.Below == 0 {
			t.Errorf("%s without its title: %+v", name, p)
		}
	}
}

// Two servers can look the same but for the name. What was seen of the one does nothing in the
// other, and without the name in sight nothing can be chosen.
func TestServerActionsNeedTheName(t *testing.T) {
	screens, _ := claudePages(t)
	k := newTalk(t)
	claudeSays(t, "waiting", "dialog open")
	const line = "Disable in this project"
	first, other := screens["server-login-45"], screens["server-login-45"]
	other.Styled = strings.ReplaceAll(other.Styled, "calendar", "calendas")
	k.view = first
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || got.Servers == nil || got.Servers.Title != "calendar" || !got.Servers.Has(line) {
		t.Fatalf("%+v, %v", got, err)
	}
	k.view = other
	if why, err := k.ChooseDialogLine(ctx, k.row.ID, line, Seen{Text: got.Text, Reading: got.Reading}); why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
		t.Fatalf("in the other server: %q, %v, %q", why, err, k.keys)
	}

	rows := first.Rows()
	to := recipient{row: store.Session{Harness: store.HarnessClaude}}
	part := dialogPart(rows)
	named := slices.IndexFunc(part, func(row string) bool { return strings.Contains(row, "calendar") })
	for name, cut := range map[string][]string{
		"the end of a name":   append([]string{"  dar ↑"}, part[named+1:]...),
		"all but the name":    append([]string{part[named+1] + " ↑"}, part[named+2:]...),
		"a list of its tools": {"  ❯ search_docs   read-only ↑", "    delete_page   destructive", "", "  enter to view · esc to go back"},
	} {
		p := to.serversPage(append([]string{strings.Repeat("▔", 40)}, cut...))
		if p == nil || p.Title != "" || p.Has(line) || p.Has("Authenticate") || p.Has("delete_page   destructive") || !slices.ContainsFunc(p.Notes, func(n string) bool { return strings.Contains(n, "out of sight") }) {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

// Where a server is and what starts it can hold keys. Whatever part of a page is in sight, the
// browser gets none of that, and never the rows themselves.
func TestServerSecretsStayInTheTerminal(t *testing.T) {
	screens, _ := claudePages(t)
	to := recipient{row: store.Session{Harness: store.HarnessClaude}}
	// Parts of the commands, addresses, paths and errors that are in the recorded screens.
	secret := regexp.MustCompile(`SECRE|TVAL|CRET|aaaa|nonsense|--|key=|REDACTED|Bearer|/home|/usr|python|\.json|\.cache|48732/mcp|sys\.|config:`)
	shown := 0
	for name, view := range screens {
		if name == "other-43" {
			continue
		}
		rows := view.Rows()
		part := dialogPart(rows)
		if strings.Contains(strings.Join(part, "\n"), "SECRE") {
			shown++
		}
		for from := range part {
			for end := from + 1; end <= len(part); end++ {
				cut := slices.Clone(part[from:end])
				if from > 0 && !strings.HasSuffix(cut[0], "↑") {
					cut[0] += " ↑" // as Claude marks it
				}
				page := to.serversPage(append([]string{strings.Repeat("▔", 40)}, cut...))
				if page == nil {
					if from > 0 || end > 4 {
						t.Fatalf("%s: rows %d to %d would be sent as they are:\n%s", name, from, end, strings.Join(cut, "\n"))
					}
					continue // the title alone
				}
				page.Link = "" // the sign-in needs all of it
				if found := secret.FindString(page.Text()); found != "" {
					t.Fatalf("%s: rows %d to %d tell %q: %s", name, from, end, found, page.Text())
				}
			}
		}
	}
	if shown < 11 {
		t.Errorf("only %d screens had a secret", shown)
	}
	for name, view := range recordedScreens(t, "dialog_screens.txt") {
		if rows := view.Rows(); to.serversPage(rows) != nil {
			t.Errorf("%s is taken for a page of the servers", name)
		}
	}
	if rows := screens["other-43"].Rows(); to.serversPage(rows) != nil {
		t.Error("/status is taken for a page of the servers")
	}
}

// A request that comes while the menu is open is behind it. The menu stays what it is.
func TestServersMenuBeforeARequest(t *testing.T) {
	screens, _ := claudePages(t)
	for _, name := range []string{"server-failed", "long-43", "long-26-only-arguments"} {
		k := newTalk(t)
		claudeSays(t, "waiting", "permission prompt")
		k.view = screens[name]
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || got.Hold != HoldMenu || !got.Waits || got.Servers == nil || strings.Contains(got.Text, "SECRE") {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
		seen := Seen{Text: got.Text, Reading: got.Reading}
		if why, err := k.PressDialogKey(ctx, k.row.ID, "Enter", seen); why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
			t.Fatalf("%s: Enter: %q, %v, %q", name, why, err, k.keys)
		}
		// Once it is closed, the request has its own card.
		k.view = permissionShown
		if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", seen); why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
			t.Fatalf("%s: what was meant for the menu: %q, %v, %q", name, why, err, k.keys)
		}
		if got, err = k.AgentScreen(ctx, k.row.ID); err != nil || got.Hold != HoldRequest || got.Servers != nil || got.Waits {
			t.Fatalf("%s: then %+v, %v", name, got, err)
		}
	}
	// What a request is about can look like the menu.
	fake := permissionShown
	fake.Styled = strings.Replace(fake.Styled, "\n", "\n  MCP server\n  Config location:  x\n", 1)
	to := recipient{row: store.Session{Harness: store.HarnessClaude}}
	if rows := fake.Rows(); to.serversPage(rows) != nil {
		t.Error("a request is taken for the menu")
	}
}

// The sign that moves on the page of a sign-in makes no other page.
func TestServerPagesTakeKeys(t *testing.T) {
	screens, _ := claudePages(t)
	const ends = "http://localhost:59539/callback?code=C1&state=IfXclQim7YdUhnTbJWtUp-V2BMYBEd-RKgRa5aZG55M"
	for _, tc := range []struct {
		name, from, to, down string
		key, line, address   string
		keys                 []string
		pasted               bool
		want                 store.MessageRefusal
	}{
		{name: "back from a sign-in", from: "login", to: "login-refused", key: "Escape", want: store.RefusedQuestion},
		{name: "back while its sign moves", from: "login", key: "Escape", keys: []string{"Escape"}},
		{name: "a line", from: "server-login-45", line: "Authenticate", keys: []string{"Enter"}},
		{name: "a line of another page", from: "server-login-45", line: "View tools", want: store.RefusedQuestion},
		{name: "further down", from: "server-tools-45", key: "PageDown", keys: slices.Repeat([]string{"Down"}, 14+14)},
		{name: "no further down than it goes", from: "many-servers-43", key: "PageDown", keys: slices.Repeat([]string{"Down"}, 11+10)},
		{name: "back up", from: "many-tools-43", key: "PageUp", keys: slices.Repeat([]string{"Up"}, 12+2)},
		{name: "a page that goes on", from: "long-26-only-arguments", key: "PageDown", keys: []string{"PageDown"}},
		{name: "a line where the name of the server is out of sight", from: "long-34", line: "Disable in this project", want: store.RefusedQuestion},
		{name: "one of two that look the same", from: "names-alike-43", line: "✔ a-server-with-a-ve…   3 tools", want: store.RefusedQuestion},
		{name: "a row that is no choice", from: "long-43", line: "Capabilities:     3 tools", want: store.RefusedQuestion},
		{name: "a key of another menu", from: "servers-list", key: "Down", want: store.RefusedQuestion},
		{name: "nothing further down", from: "server-tools", key: "PageDown", want: store.RefusedQuestion},
		{name: "the address", from: "login", address: ends, pasted: true, keys: []string{"Enter"}},
		{name: "another address", from: "login", address: ends + "x", want: store.RefusedAddress},
		{name: "an address where the field is out of sight", from: "login-45", down: "login", address: ends, pasted: true, keys: []string{"PageDown", "Enter"}},
		{name: "one whose field does not come", from: "login-45", down: "login-45", address: ends, keys: []string{"PageDown"}, want: store.RefusedQuestion},
		{name: "a sign-in that ends meanwhile", from: "login-45", down: "servers-list", address: ends, keys: []string{"PageDown"}, want: store.RefusedQuestion},
		{name: "an address where the field has text", from: "login-pasted", address: ends, want: store.RefusedQuestion},
		{name: "an address on another page", from: "server-login-45", address: ends, want: store.RefusedQuestion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			shorten(t, map[*time.Duration]time.Duration{&dialogWait: 40 * time.Millisecond, &dialogPoll: time.Millisecond})
			claudeSays(t, "waiting", "dialog open")
			k.view = screens[tc.from]
			got, err := k.AgentScreen(ctx, k.row.ID)
			if err != nil || got.Hold != HoldMenu || got.Servers == nil || strings.Contains(got.Text, "SECRET") {
				t.Fatalf("%+v, %v", got, err)
			}
			seen := Seen{Text: got.Text, Reading: got.Reading}
			k.view.Styled = strings.Replace(k.view.Styled, "✻", "✶", 1)
			if tc.to != "" {
				k.view = screens[tc.to]
			}
			k.onKey = func(key string) error {
				if key == "PageDown" && tc.down != "" {
					k.view = screens[tc.down]
				}
				return nil
			}
			k.onPasteText = func(string) { k.view = screens["login-pasted"] }
			var why store.MessageRefusal
			switch {
			case tc.key != "":
				why, err = k.PressDialogKey(ctx, k.row.ID, tc.key, seen)
			case tc.line != "":
				why, err = k.ChooseDialogLine(ctx, k.row.ID, tc.line, seen)
			default:
				why, err = k.EnterSignInAddress(ctx, k.row.ID, tc.address, seen)
			}
			if err != nil || why != tc.want || !slices.Equal(k.keys, tc.keys) || (len(k.pastes) == 1) != tc.pasted {
				t.Fatalf("%q, want %q, %v; pressed %q, pasted %q", why, tc.want, err, k.keys, k.pastes)
			}
		})
	}
}

// A look at the screen can come while the agent still draws what an arrow did.
func TestCursorMovesInAHalfDrawnMenu(t *testing.T) {
	screens, _ := claudePages(t)
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&dialogWait: time.Second, &dialogPoll: time.Millisecond})
	claudeSays(t, "waiting", "dialog open")
	whole := screens["servers-list"]
	k.view = whole
	seen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil {
		t.Fatal(err)
	}
	half := false
	k.onKey = func(key string) error {
		if key == "Down" {
			// The recorded cursor is on the first server. It goes to the second one.
			whole.Styled = strings.Replace(strings.Replace(whole.Styled, "❯", " ", 1), "    \x1b[38;5;114m✔\x1b[39m calendar", "  ❯ \x1b[38;5;114m✔\x1b[39m calendar", 1)
			k.view, half = whole, true
		}
		return nil
	}
	k.onView = func(view harness.Screen) harness.Screen {
		if half {
			half = false
			view.Styled = strings.Replace(view.Styled, "mail", "", 1)
		}
		return view
	}
	why, err := k.ChooseDialogLine(ctx, k.row.ID, "✔ calendar   40 tools", Seen{Text: seen.Text, Reading: seen.Reading})
	if err != nil || why != "" || !slices.Equal(k.keys, []string{"Down", "Enter"}) {
		t.Fatalf("%q, %v, %q", why, err, k.keys)
	}
}

// While the terminal gets smaller, the page is cut at its top before Claude draws it anew, and has no
// mark that says so. It can begin in the middle of a command.
func TestServerPageCutByASmallerTerminal(t *testing.T) {
	screens, _ := claudePages(t)
	cut := func(name string, rows int) harness.Screen {
		view := screens[name]
		all := strings.Split(strings.TrimRight(view.Styled, "\n"), "\n")
		view.Styled = strings.Join(all[len(all)-rows:], "\n")
		return view
	}
	editor := harness.Screen{Styled: "a file\n~\n~\n\"notes\" 1L"}
	for _, tc := range []struct {
		name   string
		before func(t *testing.T, k *talk)
	}{
		{"a page was seen", func(_ *testing.T, k *talk) {
			k.view = screens["long-43-top"]
		}},
		// The message box is still there right after the command.
		{"the command was just sent", func(t *testing.T, k *talk) {
			if no := k.beforeMessage(ctx, k.row.ID, UserMessage{Text: "/mcp"}); no != "" {
				t.Fatal(no)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newTalk(t)
			claudeSays(t, "waiting", "dialog open")
			look := func() AgentScreen {
				t.Helper()
				got, err := k.AgentScreen(ctx, k.row.ID)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			look() // the message box
			tc.before(t, k)
			look()
			for _, name := range []string{"long-43-top", "long-43-middle", "long-43", "long-34"} {
				for _, rows := range []int{14, 10, 5} {
					k.view = cut(name, rows)
					if got := look(); got.Hold != HoldMenu || got.Servers == nil || got.Text != got.Servers.Text() || strings.Contains(got.Text, "SECRE") {
						t.Fatalf("%s in %d rows: %+v", name, rows, got)
					}
				}
			}
			k.view = cut("long-43-top", 14)
			got := look()
			// It takes no arrows, as another page does, not even from who saw its first row.
			for _, seen := range []string{got.Text, k.view.Styled} {
				if why, err := k.PressDialogKey(ctx, k.row.ID, "Right", Seen{Text: seen, Reading: got.Reading}); why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
					t.Fatalf("an arrow: %q, %v, %q", why, err, k.keys)
				}
			}
			if got.Servers.Kind != harness.ServersUnread {
				t.Fatalf("%+v", got)
			}
			if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", Seen{Text: got.Text, Reading: got.Reading}); why != "" || err != nil || !slices.Equal(k.keys, []string{"Escape"}) {
				t.Fatalf("closing: %q, %v, %q", why, err, k.keys)
			}
			// After the message box, or anything else that is known, a page is shown again.
			for name, known := range map[string]harness.Screen{"message box": claudeEmpty, "permission": permissionShown} {
				k.view = screens["long-43-top"]
				look()
				k.view = editor
				if got := look(); got.Servers == nil {
					t.Fatalf("before the %s: %+v", name, got)
				}
				k.view = known
				look()
				k.view = editor
				if got := look(); got.Hold != HoldPage || !strings.Contains(got.Text, "a file") {
					t.Fatalf("after the %s: %+v", name, got)
				}
			}
		})
	}
}

// The menu is in sight before the daemon knows what became of the command, and the keys are taken
// until then: the refusal is that, and not another screen.
func TestServersMenuIsBusyUntilItsCommandArrived(t *testing.T) {
	screens, _ := claudePages(t)
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&menuSettle: time.Second, &turnStartWait: 20 * time.Second, &dialogWait: 40 * time.Millisecond, &dialogPoll: time.Millisecond})
	const line = "Authenticate"
	choose := func() store.MessageRefusal {
		t.Helper()
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || got.Servers == nil || !got.Servers.Has(line) {
			t.Fatalf("%+v, %v", got, err)
		}
		why, err := k.ChooseDialogLine(ctx, k.row.ID, line, Seen{Text: got.Text, Reading: got.Reading})
		if err != nil {
			t.Fatal(err)
		}
		return why
	}
	k.pasted = harness.Screen{Styled: "────\n❯\u00a0/mcp\n────", CursorX: 7, CursorY: 1}
	opened := make(chan struct{})
	k.onSubmit = func() error {
		claudeSays(t, "waiting", "dialog open")
		k.view = screens["server-login-45"]
		close(opened)
		return nil
	}
	sent := make(chan Sent, 1)
	go func() {
		got, err := k.SendFromChat(ctx, k.row.ID, uuid.NewString(), UserMessage{Text: "/mcp"})
		if err != nil {
			t.Error(err)
		}
		sent <- got
	}()
	select {
	case <-opened:
	case got := <-sent:
		t.Fatalf("not sent: %+v", got)
	}
	if why := choose(); why != store.RefusedBusy {
		t.Fatalf("while the command is on its way: %q", why)
	}
	if got := <-sent; !got.OpenedMenu {
		t.Fatalf("%+v", got)
	}
	if why := choose(); why != "" {
		t.Fatalf("then: %q", why)
	}
}

// Nothing of an unread page is told, but a key for one goes to no other.
func TestUnreadPagesAreToldApart(t *testing.T) {
	screens, _ := claudePages(t)
	k := newTalk(t)
	claudeSays(t, "waiting", "dialog open")
	k.view = screens["long-43-top"]
	if _, err := k.AgentScreen(ctx, k.row.ID); err != nil {
		t.Fatal(err)
	}
	page := func(words string) harness.Screen {
		return harness.Screen{Styled: "● ok\n" + strings.Repeat("▔", 43) + "\n  ✻ SECRET " + words + "\n\n  esc to cancel", CursorY: 2}
	}
	k.view = page("one")
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || got.Servers == nil || got.Servers.Kind != harness.ServersUnread || got.Servers.Mark == "" || strings.Contains(got.Text, "SECRET") {
		t.Fatalf("%+v, %v", got, err)
	}
	seen := Seen{Text: got.Text, Reading: got.Reading}
	k.view = page("two")
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", seen); why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
		t.Fatalf("another page: %q, %v, %q", why, err, k.keys)
	}
	k.view = page("one")
	k.view.Styled = strings.Replace(k.view.Styled, "✻", "✶", 1)
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", seen); why != "" || err != nil || !slices.Equal(k.keys, []string{"Escape"}) {
		t.Fatalf("the same one: %q, %v, %q", why, err, k.keys)
	}
}

// A request that cannot be recognised is no page of a menu that was there long ago. What is on the
// screen may still be of that menu, so it is not shown either.
func TestRequestLongAfterTheServersMenu(t *testing.T) {
	screens, _ := claudePages(t)
	k := newTalk(t)
	claudeSays(t, "waiting", "permission prompt")
	k.view = screens["long-43-top"]
	if _, err := k.AgentScreen(ctx, k.row.ID); err != nil {
		t.Fatal(err)
	}
	k.view = harness.Screen{Styled: "● ok\n" + strings.Repeat("▔", 43) + "\n  SECRET\n\n  esc to cancel", CursorY: 2}
	look := func() AgentScreen {
		t.Helper()
		got, err := k.AgentScreen(ctx, k.row.ID)
		if err != nil || strings.Contains(got.Text, "SECRET") {
			t.Fatalf("%+v, %v", got, err)
		}
		return got
	}
	if got := look(); got.Hold != HoldMenu || got.Servers == nil || !got.Waits {
		t.Fatalf("right after the menu: %+v", got)
	}
	shorten(t, map[*time.Duration]time.Duration{&serversRecent: 0})
	got := look()
	if got.Hold != HoldRequest || got.Servers != nil || got.Text != "" {
		t.Fatalf("later: %+v", got)
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", Seen{Text: got.Text, Reading: got.Reading}); why != store.RefusedQuestion || err != nil || len(k.keys) > 0 {
		t.Fatalf("a key: %q, %v, %q", why, err, k.keys)
	}
}

// Many arrows take their time. What comes in the place of the menu meanwhile gets none of them.
func TestArrowsStopWhenTheServersMenuIsGone(t *testing.T) {
	screens, _ := claudePages(t)
	k := newTalk(t)
	claudeSays(t, "waiting", "dialog open")
	k.view = screens["server-tools-45"]
	got, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil {
		t.Fatal(err)
	}
	k.onKey = func(string) error {
		if len(k.keys) == 3 {
			k.view = permissionShown
		}
		return nil
	}
	why, err := k.PressDialogKey(ctx, k.row.ID, "PageDown", Seen{Text: got.Text, Reading: got.Reading})
	if why != store.RefusedQuestion || err != nil || len(k.keys) != 3 {
		t.Fatalf("%q, %v, pressed %d", why, err, len(k.keys))
	}
}
