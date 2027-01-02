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

	"github.com/engeloded/sessionbay/internal/guard"
)

const (
	requestTimeout = 45 * time.Second
	maxAnswer      = 8 << 20
)

// unwanted are variables that would make gh print more, ask, or look at another repository.
var unwanted = []string{"GH_DEBUG", "DEBUG", "GH_REPO", "GH_FORCE_TTY", "CLICOLOR_FORCE"}

// quiet are those that keep it to the answer alone.
var quiet = []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_SPINNER_DISABLED=1", "GH_TELEMETRY=false", "NO_COLOR=1"}

// Client runs gh, which has the user's login. It only reads.
type Client struct {
	// Program finds gh as a session would.
	Program func() (string, error)
	// Env is the environment of a program that belongs to no session.
	Env func() []string
	// Dir is where it runs, a folder that is no repository.
	Dir string

	// timeout and now are set by tests only.
	timeout time.Duration
	now     func() time.Time
}

// answer is what one read found, the whole of it.
type answer struct {
	login       string
	mine        []node
	mineTotal   int
	review      []node
	reviewTotal int
	// partial says that some of it did not come, such as of an organization that wants single sign-on.
	partial bool
	// remaining is what is left of the quota, -1 when it is not told.
	remaining int
}

type gqlError struct {
	Type string            `json:"type"`
	Path []json.RawMessage `json:"path"`
}

type response struct {
	Data *struct {
		RateLimit *struct {
			Remaining int `json:"remaining"`
		} `json:"rateLimit"`
		Viewer *struct {
			Login string `json:"login"`
			Pulls struct {
				Total int     `json:"totalCount"`
				Nodes []*node `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"viewer"`
		Asked *struct {
			Total int     `json:"issueCount"`
			Nodes []*node `json:"nodes"`
		} `json:"asked"`
		Nodes []*node `json:"nodes"`
	} `json:"data"`
	Errors []gqlError `json:"errors"`
}

// guardedRead is read, and a panic in it is an answer that cannot be read.
func (c *Client) guardedRead(ctx context.Context) (found answer, failed *Error) {
	if guard.Do("reading the pull requests", func() error { found, failed = c.read(ctx); return nil }) != nil {
		return answer{}, failure(ReasonBadAnswer)
	}
	return found, failed
}

// read asks GitHub for all that is shown. It counts only as a whole: when one request fails, so does
// the read.
func (c *Client) read(ctx context.Context) (answer, *Error) {
	out := answer{remaining: -1}
	first, failed := c.query(ctx, listQuery, map[string]any{"asked": asked, "n": wanted}, &out)
	if failed != nil {
		return out, failed
	}
	if first.Data.Viewer == nil {
		return out, failure(ReasonBadAnswer)
	}
	viewer := first.Data.Viewer
	out.login, out.mineTotal = viewer.Login, viewer.Pulls.Total
	var ids []string
	for _, n := range viewer.Pulls.Nodes {
		if n != nil && !n.Repository.Archived {
			ids = append(ids, n.ID)
		}
	}
	if search := first.Data.Asked; search != nil {
		out.reviewTotal = search.Total
		for _, n := range search.Nodes {
			if n != nil && n.ID != "" {
				out.review = append(out.review, *n)
			}
		}
	}
	for some := range slices.Chunk(ids, batch) {
		next, failed := c.query(ctx, detailQuery, map[string]any{"ids": some}, &out)
		if failed != nil {
			return out, failed
		}
		for _, n := range next.Data.Nodes {
			// One that was closed meanwhile is not there, or says so.
			if n != nil && n.ID != "" && (n.OpenState == "" || n.OpenState == "OPEN") {
				out.mine = append(out.mine, *n)
			}
		}
	}
	return out, nil
}

// query is one request, with what its answer says of the quota and of missing parts noted in out.
func (c *Client) query(ctx context.Context, query string, variables map[string]any, out *answer) (response, *Error) {
	var parsed response
	input, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return parsed, failure(ReasonBadAnswer)
	}
	body, header, failed := c.run(ctx, input)
	if failed != nil {
		return parsed, failed
	}
	if json.Unmarshal(body, &parsed) != nil {
		return parsed, failure(ReasonBadAnswer)
	}
	for _, e := range parsed.Errors {
		switch {
		case e.Type == "RATE_LIMITED":
			return parsed, limited(header, c.clock())
		// A node that is not found was closed or removed meanwhile, which leaves nothing out.
		case e.Type != "NOT_FOUND" || len(e.Path) == 0 || string(e.Path[0]) != `"nodes"`:
			out.partial = true
		}
	}
	if parsed.Data == nil {
		return parsed, failure(ReasonBadAnswer)
	}
	if limit := parsed.Data.RateLimit; limit != nil {
		out.remaining = limit.Remaining
	}
	return parsed, nil
}

// bounded keeps the first bytes of what a program prints.
type bounded struct {
	bytes.Buffer
	over bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if room := maxAnswer - b.Len(); len(p) > room {
		b.over = true
		b.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

func (c *Client) environment() []string {
	env := slices.DeleteFunc(slices.Clone(c.Env()), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(unwanted, name)
	})
	return append(env, quiet...)
}

// run runs gh once and returns the body of a successful answer. What it prints is never logged.
func (c *Client) run(ctx context.Context, input []byte) ([]byte, http.Header, *Error) {
	program, err := c.Program()
	if err != nil {
		return nil, nil, failure(ReasonNoProgram)
	}
	timeout := c.timeout
	if timeout == 0 {
		timeout = requestTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "api", "-i", "graphql", "--input", "-")
	cmd.Dir, cmd.Env, cmd.Stdin = c.Dir, c.environment(), bytes.NewReader(input)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out := &bounded{}
	cmd.Stdout = out
	ran := cmd.Run()
	if out.over {
		return nil, nil, failure(ReasonBadAnswer)
	}
	// The answer is read first: with errors of GraphQL gh ends with 1 and still prints all of it.
	code, header, body, ok := splitAnswer(out.Bytes())
	switch {
	case ok:
		return body, header, statusError(code, header, body, c.clock())
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, nil, failure(ReasonTimeout)
	}
	var exit *exec.ExitError
	switch {
	case errors.As(ran, &exit) && exit.ExitCode() == 4:
		return nil, nil, failure(ReasonAuth)
	case ran == nil:
		return nil, nil, failure(ReasonBadAnswer)
	}
	return nil, nil, failure(ReasonUnreachable)
}

func (c *Client) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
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
