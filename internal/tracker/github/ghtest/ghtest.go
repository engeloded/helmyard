// Package ghtest is a fake of the program gh, with a GitHub in a file. It answers "gh api graphql"
// only, and is strict about what it is asked.
package ghtest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// WorldEnv names the file.
const WorldEnv = "GHTEST_WORLD"

// Issue is one of the fake's.
type Issue struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Type      string    `json:"type"`
	Closed    string    `json:"closed"` // the reason, "" while open
	Labels    []string  `json:"labels"`
	People    []string  `json:"people"`
	Parent    string    `json:"parent"`
	Milestone string    `json:"milestone"`
	BlockedBy []string  `json:"blocked_by"`
	Comments  []Comment `json:"comments"`
	Events    []Event   `json:"events"`
	Created   string    `json:"created"`
	Updated   string    `json:"updated"`
	Locked    bool      `json:"locked"`
	// Edits are when the text was edited, the newest first.
	Edits []string `json:"edits"`
}

// Key is owner/repo#number.
func (i *Issue) Key() string { return i.Repo + "#" + strconv.Itoa(i.Number) }

// Comment is one on an issue.
type Comment struct{ Author, Text, At string }

// Event is one of an issue's timeline, by GitHub's name.
type Event struct {
	Type, Who, At, From, To string
}

// Repo is a repository.
type Repo struct {
	Name string `json:"name"`
	// Was is the name before a rename or a transfer. GraphQL follows it, and a search does not.
	Was        string   `json:"was"`
	Permission string   `json:"permission"`
	Labels     []string `json:"labels"`
	Milestones []string `json:"milestones"` // the open ones
	NoIssues   bool     `json:"no_issues"`
	Archived   bool     `json:"archived"`
}

// World is what the fake GitHub has, and how it behaves.
type World struct {
	Login  string   `json:"login"`
	Users  []string `json:"users"`
	Repos  []*Repo  `json:"repos"`
	Issues []*Issue `json:"issues"`
	// Mode is "", or how all requests fail: logged_out, refused, limited, limited_body, forbidden, sso, partial, scope, saml, broken, html,
	// offline, slow. null answers with an error and no data, and holes with one beside the data of the first.
	Mode string `json:"mode"`
	// ModeFrom is the number of the first request that meets Mode; 0 for all.
	ModeFrom int `json:"mode_from"`
	// NoLabels fails for the labels of an issue alone: they are null, with an error beside the data.
	NoLabels bool `json:"no_labels"`
	// Hole is a field of an issue that GitHub fails to tell: it is null, with an error for it beside the data.
	Hole string `json:"hole"`
	// Hidden are the keys of issues that the login may not see: they are counted in lists, and null.
	Hidden []string `json:"hidden"`
	// Left are the keys of issues that lists leave out in the same way, and that can be read by themselves.
	Left []string `json:"left"`
	// Next is what happens to the next write only: other (another blocker goes, and the wanted one is Left out), drop, silence, cut (only a part of a comment
	// arrives), no_labels (it is done, and the answer has none), hole:NAME (the answer has that Hole)
	// or mode:NAME (it is done, and all after it meet that Mode).
	Next     string `json:"next"`
	Requests int    `json:"requests"`
	Writes   int    `json:"writes"`
	// Wrong is what a request should not have been.
	Wrong []string `json:"wrong"`
	Clock int      `json:"clock"`
}

// Issue returns the one of that key, or nil.
func (w *World) Issue(key string) *Issue {
	for _, i := range w.Issues {
		if strings.EqualFold(i.Key(), key) {
			return i
		}
	}
	return nil
}

func (w *World) now() string {
	w.Clock++
	return time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC).Add(time.Duration(w.Clock) * time.Second).Format(time.RFC3339)
}

// Rename changes a title as somebody else would.
func (w *World) Rename(i *Issue, title, who string) {
	i.Events = append(i.Events, Event{Type: "RenamedTitleEvent", Who: who, At: w.now(), From: i.Title, To: title})
	i.Title, i.Updated = title, w.now()
}

// Update reads the world, lets change change it, and writes it. Others wait meanwhile.
func Update(file string, change func(w *World)) error {
	lock, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	w := &World{}
	raw, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(raw, w)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	change(w)
	if raw, err = json.MarshalIndent(w, "", "  "); err != nil {
		return err
	}
	return os.WriteFile(file, raw, 0o600)
}

var wantArgs = []string{"api", "-i", "--hostname", "github.com", "graphql", "--input", "-"}

// Main is the program: it answers one request and returns the exit code.
func Main(args []string, in io.Reader, out io.Writer) int {
	code := 1
	err := Update(os.Getenv(WorldEnv), func(w *World) {
		w.Requests++
		defer func() {
			if wrong := recover(); wrong != nil {
				w.Wrong = append(w.Wrong, fmt.Sprint(wrong))
			}
		}()
		if !slices.Equal(args, wantArgs) {
			panic(fmt.Sprintf("the arguments are %q", args))
		}
		code = w.serve(in, out)
	})
	if err != nil {
		return 1
	}
	return code
}

// play answers as GitHub or gh do when something is wrong with them or the login.
func play(mode string, say func(status, body string, headers ...string)) (code int, done bool) {
	const refusal = `{"message":"no"}`
	switch mode {
	case "logged_out":
		return 4, true
	case "offline":
		return 1, true
	case "slow":
		time.Sleep(time.Minute)
	case "refused":
		say("401 Unauthorized", refusal)
		return 1, true
	case "limited":
		say("403 Forbidden", refusal, "Retry-After: 120")
		return 1, true
	case "limited_body":
		say("200 OK", `{"data":null,"errors":[{"type":"RATE_LIMITED"}]}`)
		return 1, true
	case "limited_later":
		say("200 OK", `{"data":null,"errors":[{"type":"RATE_LIMITED"}]}`, "X-RateLimit-Remaining: 0", fmt.Sprint("X-RateLimit-Reset: ", time.Now().Add(20*time.Minute).Unix()))
		return 1, true
	case "null":
		say("200 OK", `{"data":null,"errors":[{"message":"Something went wrong"}]}`)
		return 1, true
	case "forbidden":
		say("403 Forbidden", refusal)
		return 1, true
	case "sso":
		say("403 Forbidden", refusal, "X-GitHub-SSO: required; url=https://github.com/orgs/demo/sso")
		return 1, true
	case "partial":
		say("403 Forbidden", refusal, "X-GitHub-SSO: partial-results; organizations=1")
		return 1, true
	case "scope":
		say("200 OK", `{"data":null,"errors":[{"type":"INSUFFICIENT_SCOPES"}]}`)
		return 1, true
	case "saml":
		say("200 OK", `{"data":{"repository":null},"errors":[{"type":"FORBIDDEN","path":["repository"],"extensions":{"saml_failure":true}}]}`)
		return 1, true
	case "broken":
		say("502 Bad Gateway", "")
		return 1, true
	case "html":
		say("200 OK", "<html>")
		return 0, true
	}
	return 0, false
}

func (w *World) serve(in io.Reader, out io.Writer) int {
	say := func(status, body string, headers ...string) {
		fmt.Fprintf(out, "HTTP/2.0 %s\r\n%s\r\n%s", status, strings.Join(append(headers, ""), "\r\n"), body)
	}
	mode := w.Mode
	if w.Requests < w.ModeFrom {
		mode = ""
	}
	if code, done := play(mode, say); done {
		return code
	}
	var request struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	decoder := json.NewDecoder(in)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		panic("the request is no JSON: " + err.Error())
	}
	kind, of := parse(request.Query, request.Variables)
	answer, failed, silent := w.run(kind, of)
	if silent {
		return 1
	}
	body := map[string]any{"data": answer}
	code := 0
	if data, ok := answer.(map[string]any); ok && w.Mode == "holes" {
		for name := range data {
			if name != "r0" {
				data[name] = nil
			}
		}
		failed = "SERVICE_UNAVAILABLE"
	}
	if w.NoLabels {
		failed = "SERVICE_UNAVAILABLE"
	}
	if w.Hole != "" {
		failed = "SERVICE_UNAVAILABLE"
		path := []any{of[0].alias}
		if len(of[0].of) > 0 {
			path = append(path, of[0].of[0].alias)
		}
		body["errors"], code = []any{map[string]any{"type": failed, "path": append(path, w.Hole)}}, 1
	} else if failed != "" {
		body["errors"], code = []any{map[string]any{"type": failed}}, 1
	}
	say("200 OK", text(body), "Content-Type: application/json")
	return code
}

type refused string

func (w *World) run(kind string, of []field) (data any, failed string, silent bool) {
	defer func() {
		if r := recover(); r != nil {
			kind, ok := r.(refused)
			if !ok {
				panic(r)
			}
			data, failed = map[string]any{of[0].alias: nil}, string(kind)
		}
	}()
	if kind == "mutation" {
		if len(of) != 1 {
			panic("more than one change in a request")
		}
		w.Writes++
		next := w.Next
		w.Next = ""
		mutations := w.mutations(next == "drop", next == "cut")
		if name, ok := strings.CutPrefix(next, "hole:"); ok {
			w.Hole = name
		}
		if name, ok := strings.CutPrefix(next, "mode:"); ok {
			w.Mode = name
		}
		if next == "other" {
			mutations = w.mutations(true, false)
			input := of[0].args["input"].(map[string]any)
			wanted := strings.TrimPrefix(input["blockingIssueId"].(string), "I_")
			w.Issue(strings.TrimPrefix(input["issueId"].(string), "I_")).BlockedBy = []string{wanted}
			w.Left = append(w.Left, wanted)
		}
		if before := w.NoLabels; next == "no_labels" {
			w.NoLabels = true
			defer func() { w.NoLabels = before }()
		}
		data = answer(mutations, of)
		return data, "", next == "silence"
	}
	root := object{"__typename": "Query", "viewer": object{"__typename": "User", "login": w.Login}}
	root["repository"] = resolver(func(args map[string]any) any {
		for _, r := range w.Repos {
			if asked := fmt.Sprint(args["owner"], "/", args["name"]); strings.EqualFold(r.Name, asked) || strings.EqualFold(r.Was, asked) {
				return w.repo(r)
			}
		}
		failed = "NOT_FOUND"
		return nil
	})
	root["user"] = resolver(func(args map[string]any) any {
		if login := args["login"].(string); slices.Contains(w.Users, login) {
			return object{"__typename": "User", "id": "U_" + login, "login": login}
		}
		failed = "NOT_FOUND"
		return nil
	})
	root["search"] = resolver(func(args map[string]any) any {
		if args["type"] != "ISSUE" {
			panic("a search for something else")
		}
		found := w.search(args["query"].(string))
		return connection(found)(map[string]any{"first": args["first"], "after": args["after"]})
	})
	return answer(root, of), failed, false
}

func (w *World) search(query string) []object {
	words, rest, quoted := query, "", false
	if before, after, ok := strings.Cut(query, `"`); ok {
		inside, end, closed := strings.Cut(after, `"`)
		if !closed || strings.Contains(end, `"`) {
			panic("a search with odd quotes: " + query)
		}
		words, rest, quoted = before+end, strings.ToLower(inside), true
	}
	keep := func(*Issue) bool { return true }
	repos := []string{} // one of them
	for _, word := range strings.Fields(words) {
		last := keep
		switch {
		case word == "is:issue" || word == "archived:false" || word == "sort:updated-desc":
		case word == "is:open":
			keep = func(i *Issue) bool { return last(i) && i.Closed == "" }
		case word == "assignee:@me":
			keep = func(i *Issue) bool { return last(i) && slices.Contains(i.People, w.Login) }
		case strings.HasPrefix(word, "repo:"):
			repos = append(repos, word[5:])
		default:
			panic("a search with the word " + word)
		}
	}
	found := []*Issue{}
	for _, i := range w.Issues {
		in := len(repos) == 0 || slices.ContainsFunc(repos, func(r string) bool { return strings.EqualFold(r, i.Repo) })
		if in && keep(i) && (!quoted || strings.Contains(strings.ToLower(i.Title+"\n"+i.Body), rest)) {
			found = append(found, i)
		}
	}
	slices.SortStableFunc(found, func(a, b *Issue) int { return strings.Compare(b.Updated, a.Updated) })
	out := []object{}
	for _, i := range found {
		out = append(out, w.issue(i))
	}
	return out
}

func (w *World) may(repo, what string) bool {
	i := slices.IndexFunc(w.Repos, func(r *Repo) bool { return r.Name == repo })
	order := []string{"READ", "TRIAGE", "WRITE", "MAINTAIN", "ADMIN"}
	return slices.Index(order, w.Repos[i].Permission) >= slices.Index(order, what)
}
