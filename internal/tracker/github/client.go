// Package github is the adapter for GitHub Issues. It asks through the program gh, which has the
// user's login, so that SessionBay holds none.
package github

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/textproto"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

const (
	requestTimeout = 30 * time.Second
	maxAnswer      = 16 << 20
	maxWait        = time.Hour
	minWait        = time.Minute
)

// unwanted are variables that would make gh print more, ask, or look at another repository.
var unwanted = []string{"GH_DEBUG", "DEBUG", "GH_REPO", "GH_FORCE_TTY", "CLICOLOR_FORCE"}

// quiet are those that keep it to the answer alone.
var quiet = []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_SPINNER_DISABLED=1", "GH_TELEMETRY=false", "NO_COLOR=1"}

// Client runs gh.
type Client struct {
	// Program finds gh as a session would.
	Program func() (string, error)
	// Env is the environment of a program that belongs to no session.
	Env func() []string
	// Dir is where it runs, a folder that is no repository.
	Dir string

	// Timeout is set by tests only.
	Timeout time.Duration
}

type gqlError struct {
	Type string `json:"type"`
	// alone says that no data came with it.
	alone bool
}

// whole are the types of the errors that say no to a part of the question. Any other means that
// GitHub failed, and what is missing in the data can be there.
var whole = []string{"NOT_FOUND", "FORBIDDEN", "INSUFFICIENT_SCOPES"}

// failure is the error for the errors that came beside data, nil if GitHub only said no.
func failure(errs []gqlError) error {
	if slices.ContainsFunc(errs, func(e gqlError) bool { return !slices.Contains(whole, e.Type) }) {
		return tracker.Fail(tracker.Broken, messageOwn)
	}
	return nil
}

// query sends one GraphQL request and reads its data into into. Parts that did not come are
// left empty, as GitHub answers for a repository that wants single sign-on.
func (c *Client) query(ctx context.Context, query string, variables map[string]any, into any) error {
	_, err := c.look(ctx, query, variables, into)
	return err
}

// look is query, and also returns the errors that came beside the data.
func (c *Client) look(ctx context.Context, query string, variables map[string]any, into any) ([]gqlError, error) {
	errs, err := c.ask(ctx, query, variables, into)
	if err != nil || len(errs) == 0 || !errs[0].alone {
		return errs, err
	}
	if err := failure(errs); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(errs, func(e gqlError) bool { return e.Type != "NOT_FOUND" }) {
		return nil, tracker.Fail(tracker.Forbidden, messageForbidden)
	}
	return nil, tracker.Fail(tracker.NotFound, messageNotFound)
}

// ask also returns the errors that came beside the data.
func (c *Client) ask(ctx context.Context, query string, variables map[string]any, into any) ([]gqlError, error) {
	body, err := c.run(ctx, map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return nil, broken()
	}
	for _, e := range answer.Errors {
		if e.Type == "RATE_LIMITED" {
			return nil, &tracker.Error{Reason: tracker.Limited, Message: messageLimited, Wait: minWait}
		}
	}
	if len(answer.Errors) > 0 && (len(answer.Data) == 0 || string(answer.Data) == "null") {
		for i := range answer.Errors {
			answer.Errors[i].alone = true
		}
		return answer.Errors, nil
	}
	if json.Unmarshal(answer.Data, into) != nil {
		return nil, broken()
	}
	return answer.Errors, nil
}

// unsure makes of an error one that says that the change may have happened all the same.
func unsure(err error) error {
	var e *tracker.Error
	if errors.As(err, &e) && (e.Reason == tracker.Timeout || e.Reason == tracker.Unreachable || e.Reason == tracker.Broken) {
		out := *e
		out.Unsure = true
		return &out
	}
	return err
}

// refusal is the error for a change that gave nothing.
func refusal(errs []gqlError) error {
	if len(errs) == 0 {
		return unsure(broken())
	}
	switch errs[0].Type {
	case "FORBIDDEN", "INSUFFICIENT_SCOPES":
		return tracker.Fail(tracker.Forbidden, messageForbidden)
	case "NOT_FOUND":
		return tracker.Fail(tracker.NotFound, messageNotFound)
	case "":
		return unsure(tracker.Fail(tracker.Broken, messageOwn))
	}
	return tracker.Fail(tracker.Invalid, messageInvalid)
}

// mutate makes one change and returns the issue as it is after it. call is the mutation, and node
// what its answer calls the issue. An error with Unsure says that it may have happened all the same.
func (c *Client) mutate(ctx context.Context, call, inputType, node string, input map[string]any) (*issue, error) {
	query := "mutation($i:" + inputType + "!){r:" + call + "(input:$i){n:" + node + "{... on Issue{" + writtenFields + "}}}}"
	var answer struct {
		R *struct {
			N *issue `json:"n"`
		} `json:"r"`
	}
	errs, err := c.ask(ctx, query, map[string]any{"i": input}, &answer)
	switch {
	case err != nil:
		return nil, unsure(err)
	case answer.R == nil:
		return nil, refusal(errs)
	// An error can stand beside an issue that was written: what it shows then counts.
	case answer.R.N == nil || answer.R.N.key() == "":
		return nil, unsure(broken())
	}
	return answer.R.N, nil
}

// say adds a comment to the issue of that id.
func (c *Client) say(ctx context.Context, id, text string) error {
	var answer struct {
		R *struct {
			Edge *struct {
				Node *struct {
					ID   string `json:"id"`
					Body string `json:"body"`
				} `json:"node"`
			} `json:"commentEdge"`
		} `json:"r"`
	}
	errs, err := c.ask(ctx, `mutation($i:AddCommentInput!){r:addComment(input:$i){commentEdge{node{id body}}}}`, map[string]any{"i": map[string]any{"subjectId": id, "body": text}}, &answer)
	switch {
	case err != nil:
		return unsure(err)
	case answer.R == nil:
		return refusal(errs)
	case answer.R.Edge == nil || answer.R.Edge.Node == nil || answer.R.Edge.Node.ID == "":
		return unsure(broken())
	case ends(answer.R.Edge.Node.Body) != ends(text):
		return &tracker.Error{Reason: tracker.Broken, Message: "GitHub has the comment, but not as it was written.", Unsure: true}
	}
	return nil
}

// bounded keeps the first bytes of what a program prints. The buffer is not embedded: io.Copy
// would use its ReadFrom, which knows no bound.
type bounded struct {
	kept bytes.Buffer
	over bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if room := maxAnswer - b.kept.Len(); len(p) > room {
		b.over = true
		b.kept.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return b.kept.Write(p)
}

func (c *Client) environment() []string {
	env := slices.DeleteFunc(slices.Clone(c.Env()), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(unwanted, name)
	})
	return append(env, quiet...)
}

// run sends one request to GraphQL, for changes too, through gh and returns the body of a successful answer. What is sent goes over its
// standard input, never into its arguments, and what it prints is never logged.
func (c *Client) run(ctx context.Context, in any) ([]byte, error) {
	program, err := c.Program()
	if err != nil {
		return nil, tracker.Fail(tracker.NotSetUp, messageNoProgram)
	}
	input, err := json.Marshal(in)
	if err != nil {
		return nil, broken()
	}
	timeout := c.Timeout
	if timeout == 0 {
		timeout = requestTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "api", "-i", "--hostname", "github.com", "graphql", "--input", "-")
	cmd.Dir, cmd.Env, cmd.Stdin = c.Dir, c.environment(), bytes.NewReader(input)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out := &bounded{}
	cmd.Stdout = out
	ran := cmd.Run()
	if out.over {
		return nil, broken()
	}
	// The answer is read first: with an error of GitHub's gh ends with 1 and still prints it.
	code, header, body, ok := splitAnswer(out.kept.Bytes())
	var exit *exec.ExitError
	switch {
	case ok:
		return body, statusError(code, header, body, time.Now())
	case ctx.Err() != nil:
		return nil, tracker.Fail(tracker.Timeout, "GitHub did not answer in time.")
	case errors.As(ran, &exit) && exit.ExitCode() == 4:
		return nil, tracker.Fail(tracker.Login, messageLogin)
	case ran == nil:
		return nil, broken()
	}
	return nil, tracker.Fail(tracker.Unreachable, "GitHub cannot be reached.")
}

// splitAnswer reads what "gh api -i" prints: the status line, the headers, an empty line, the body.
func splitAnswer(raw []byte) (code int, header http.Header, body []byte, ok bool) {
	reader := bufio.NewReader(bytes.NewReader(raw))
	text := textproto.NewReader(reader)
	line, err := text.ReadLine()
	fields := strings.Fields(line)
	if err != nil || len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
		return 0, nil, nil, false
	}
	if code, err = strconv.Atoi(fields[1]); err != nil {
		return 0, nil, nil, false
	}
	mime, err := text.ReadMIMEHeader()
	if err != nil && len(mime) == 0 {
		return code, http.Header{}, nil, true
	}
	var rest bytes.Buffer
	_, _ = rest.ReadFrom(reader)
	return code, http.Header(mime), rest.Bytes(), true
}

// The app's own texts: nothing of what gh or GitHub say is passed on.
const (
	messageNoProgram = "The program gh is not on this machine. Install it from cli.github.com, and log in with \"gh auth login\"."
	messageLogin     = "gh is not logged in, or GitHub refused the login. Run \"gh auth login\" on the machine that runs SessionBay."
	messageForbidden = "GitHub does not allow your login to do this."
	messageLimited   = "GitHub asks to wait: too many requests."
	messageNotFound  = "GitHub has no such issue, or your login may not see it."
	messageInvalid   = "GitHub refused these values."
	messageBroken    = "GitHub's answer cannot be read."
	messageOwn       = "GitHub has an error of its own."
)

func broken() *tracker.Error { return tracker.Fail(tracker.Broken, messageBroken) }

func statusError(code int, header http.Header, body []byte, now time.Time) error {
	limited := func() error {
		wait := minWait
		if seconds, err := strconv.ParseInt(header.Get("Retry-After"), 10, 32); err == nil {
			wait = time.Duration(seconds) * time.Second
		} else if at, err := strconv.ParseInt(header.Get("X-Ratelimit-Reset"), 10, 64); err == nil && header.Get("X-Ratelimit-Remaining") == "0" {
			wait = time.Unix(at, 0).Sub(now)
		}
		return &tracker.Error{Reason: tracker.Limited, Message: messageLimited, Wait: min(max(wait, minWait), maxWait)}
	}
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized:
		return tracker.Fail(tracker.Login, messageLogin)
	case code == http.StatusTooManyRequests:
		return limited()
	case code == http.StatusForbidden:
		if header.Get("Retry-After") != "" || header.Get("X-Ratelimit-Remaining") == "0" || strings.Contains(strings.ToLower(string(body)), "secondary rate limit") {
			return limited()
		}
		return tracker.Fail(tracker.Forbidden, messageForbidden)
	case code == http.StatusNotFound || code == http.StatusGone:
		return tracker.Fail(tracker.NotFound, messageNotFound)
	case code == http.StatusUnprocessableEntity || code == http.StatusBadRequest:
		return tracker.Fail(tracker.Invalid, messageInvalid)
	case code >= 500:
		return tracker.Fail(tracker.Broken, messageOwn)
	}
	return broken()
}
