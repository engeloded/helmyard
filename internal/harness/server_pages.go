package harness

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

// ServerPages is how an agent shows its MCP servers in the terminal. Chat has them from there: any
// other way to ask would start the servers a second time.
type ServerPages struct {
	// Command opens that menu.
	Command string
	// Page reads the menu of the servers from the rows of a dialog, nil for any other. Only what is
	// known to be no secret gets into it. Any other text there can be a part of a command, an
	// address or a header, so nobody sends the rows themselves.
	Page func(rows []string) *ServersPage
	// Answer reads what the command wrote on the screen, nil when that is something else.
	Answer func(command, text string) *ServersPage
}

type ServersKind string

const (
	// ServersList has all servers, and ServersOne one of them with what can be done there.
	ServersList ServersKind = "list"
	ServersOne  ServersKind = "server"
	// ServersTools are the tools of one server, and ServersTool is one tool.
	ServersTools ServersKind = "tools"
	ServersTool  ServersKind = "tool"
	// ServersSignIn waits until the user signed in to a server with a browser.
	ServersSignIn ServersKind = "sign-in"
	// ServersLoading is there until the servers have answered the agent, and has nothing else.
	ServersLoading ServersKind = "loading"
	// ServersUnread is a page that can be one of them, but cannot be read.
	ServersUnread ServersKind = "unread"
)

// ServersPage is one page of the menu, or an answer that has all in one.
type ServersPage struct {
	Kind ServersKind `json:"kind"`
	// Title is the name of the server or tool.
	Title string `json:"title,omitempty"`
	// Notes is what the agent says there, such as why it could not connect.
	Notes   []string       `json:"notes,omitempty"`
	Servers []Server       `json:"servers,omitempty"`
	Facts   []ServerFact   `json:"facts,omitempty"`
	Actions []ServerAction `json:"actions,omitempty"`
	Tools   []ServerTool   `json:"tools,omitempty"`
	// Above and Below are so many lines of the list that are out of sight.
	Above int `json:"above,omitempty"`
	Below int `json:"below,omitempty"`
	// Earlier and Later say that the page itself goes on above or below the screen.
	Earlier bool `json:"earlier,omitempty"`
	Later   bool `json:"later,omitempty"`
	// Link is where the user signs in, "" while it is not known.
	Link string `json:"link,omitempty"`
	// TakesAddress says that the page has an empty field for the address where the sign-in ended.
	// FieldShown says that it is in sight, otherwise PageDown leads there, and FieldFull that it
	// has text.
	TakesAddress bool `json:"takes_address,omitempty"`
	FieldShown   bool `json:"-"`
	FieldFull    bool `json:"-"`
	// Cut says that the rest of the page has no room on the screen.
	Cut bool `json:"cut,omitempty"`
	// Mark tells an unread page from any other, and nothing else about it.
	Mark string `json:"mark,omitempty"`
	// More is the command that tells more than this answer.
	More string `json:"more,omitempty"`
}

type ServerState string

const (
	ServerOn         ServerState = "on"
	ServerConnecting ServerState = "connecting"
	ServerFailed     ServerState = "failed"
	ServerSignIn     ServerState = "sign-in"
	ServerOff        ServerState = "off"
)

type Server struct {
	Name string `json:"name"`
	// State is "" for one that is not known here. Then Note has the agent's word for it.
	State ServerState `json:"state,omitempty"`
	Note  string      `json:"note,omitempty"`
	// Group is where the server is configured.
	Group string `json:"group,omitempty"`
	// Line is the row that opens it, "" where nothing does, or where another one looks the same.
	Line  string   `json:"line,omitempty"`
	Tools []string `json:"tools,omitempty"`
}

type ServerTool struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
	Line string `json:"line,omitempty"`
}

type ServerFact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type ServerAction struct {
	Line string `json:"line"`
	// Reach says which other sessions it counts for, "" when only for this one.
	Reach string `json:"reach,omitempty"`
	// Loses says that the user should be asked first.
	Loses bool `json:"loses,omitempty"`
}

// Text stands for the page where a dialog has its rows: all that is told of it, and no more.
func (p *ServersPage) Text() string {
	text, _ := json.Marshal(p) // strings, numbers and bools only
	return string(text)
}

// Has says that the page offers that line to choose.
func (p *ServersPage) Has(line string) bool {
	for _, s := range p.Servers {
		if s.Line == line {
			return true
		}
	}
	for _, t := range p.Tools {
		if t.Line == line {
			return true
		}
	}
	for _, a := range p.Actions {
		if a.Line == line {
			return true
		}
	}
	return false
}

// edgeMark is at the right edge of the first or last row in sight, where a page goes on.
var edgeMark = regexp.MustCompile(`(?:^|\s)([↑↓])\s*$`)

// WithoutEdgeMarks are the rows as they are when all of the page is in sight.
func WithoutEdgeMarks(rows []string) []string {
	clean := make([]string, len(rows))
	for i, row := range rows {
		clean[i] = strings.TrimRight(edgeMark.ReplaceAllString(row, ""), " ")
	}
	return clean
}

// EndsSignIn says whether the address is where the sign-in behind that link ends, with its answer.
func EndsSignIn(link, address string) bool {
	from, err := url.Parse(link)
	if err != nil {
		return false
	}
	asked := from.Query()
	want, err := url.Parse(asked.Get("redirect_uri"))
	if err != nil || want.Host == "" {
		return false
	}
	at, err := url.Parse(address)
	if err != nil || at.Scheme != want.Scheme || at.Host != want.Host || at.Path != want.Path || at.User != nil {
		return false
	}
	got := at.Query()
	return (got.Has("code") || got.Has("error")) && got.Get("state") == asked.Get("state") &&
		!strings.ContainsFunc(address, func(r rune) bool { return r <= ' ' || r > '~' })
}
