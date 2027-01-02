package jira

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	cloudAPI       = "https://api.atlassian.com/ex/jira/"
	requestTimeout = 10 * time.Second
	maxAnswer      = 8 << 20
	maxPages       = 5
	pageSize       = 100
	maxBulk        = 100
	maxDetail      = 300
)

// fields are all that is asked of a ticket in a list, and all that is kept on the disk.
// Descriptions and comments are asked for only by Read.
var fields = []string{"summary", "issuetype", "status", "labels", "project", "parent", "priority", "assignee", "created", "updated", "issuelinks"}

// Login is the email and token. They are held in a function, so that no printing of a value
// that holds a Login, however deep, shows them.
type Login struct{ header func() string }

// NewLogin returns the login of email and token.
func NewLogin(email, token string) Login {
	value := "Basic " + base64.StdEncoding.EncodeToString([]byte(email+":"+token))
	return Login{func() string { return value }}
}

// String hides the login.
func (Login) String() string { return "jira.Login(hidden)" }

// GoString hides the login.
func (l Login) GoString() string { return l.String() }

func (l Login) same(o Login) bool {
	return l.header != nil && o.header != nil && l.header() == o.header()
}

// Client is one site. What it writes is in write.go.
type Client struct {
	base    string
	http    *http.Client
	timeout time.Duration
	recent  *recent
}

// NewClient returns the client of the site, or of the cloud id when one is given: a token
// with scopes works only there. A nil transport is the usual one, with the environment's
// proxy. A zero timeout is the usual one.
func NewClient(site, cloudID string, transport http.RoundTripper, timeout time.Duration) *Client {
	base := strings.TrimRight(site, "/")
	if cloudID != "" {
		base = cloudAPI + cloudID
	}
	if timeout == 0 {
		timeout = requestTimeout
	}
	return &Client{base: base, timeout: timeout, recent: &recent{}, http: &http.Client{
		Transport: transport,
		// The token goes to the configured host and nowhere it points to.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// do sends one request and reads the JSON of a success into into.
func (c *Client) do(ctx context.Context, login Login, method, path string, in, into any) *Error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return failed(ReasonBadAnswer)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return failed(ReasonUnreachable)
	}
	req.Header.Set("Authorization", login.header())
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return transportError(err)
	}
	defer res.Body.Close()
	if lacksScope(res) {
		return failed(ReasonScope)
	}
	problem := statusError(res)
	if problem != nil && res.StatusCode != http.StatusBadRequest {
		return problem
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return transportError(err)
	}
	if problem != nil {
		problem.Detail = firstMessage(raw)
		return problem
	}
	if into == nil {
		return nil
	}
	if len(raw) > maxAnswer || json.Unmarshal(raw, into) != nil {
		return failed(ReasonBadAnswer)
	}
	return nil
}

// firstMessage is the first of the errorMessages of a refusal, cleaned and not yet cut.
func firstMessage(raw []byte) string {
	var refusal struct {
		Messages []string `json:"errorMessages"`
	}
	if json.Unmarshal(raw, &refusal) != nil || len(refusal.Messages) == 0 {
		return ""
	}
	return Clean(refusal.Messages[0], len(refusal.Messages[0]))
}

// Myself asks whether the login is accepted. What it says is dropped.
func (c *Client) Myself(ctx context.Context, login Login) error {
	var answer map[string]json.RawMessage
	if err := c.do(ctx, login, http.MethodGet, "/rest/api/3/myself", nil, &answer); err != nil {
		return err
	}
	if answer == nil {
		return failed(ReasonBadAnswer)
	}
	return nil
}

// IssueTypes are the names of the site's ticket types, cleaned, each once.
func (c *Client) IssueTypes(ctx context.Context, login Login) ([]string, error) {
	return c.names(ctx, login, "/rest/api/3/issuetype")
}

// Statuses are the names of the site's statuses, cleaned, each once.
func (c *Client) Statuses(ctx context.Context, login Login) ([]string, error) {
	return c.names(ctx, login, "/rest/api/3/status")
}

// names reads a list of named things.
func (c *Client) names(ctx context.Context, login Login, path string) ([]string, error) {
	var answer []struct {
		Name string `json:"name"`
	}
	if err := c.do(ctx, login, http.MethodGet, path, nil, &answer); err != nil {
		return nil, err
	}
	out := []string{}
	for _, one := range answer {
		if name := Clean(one.Name, maxText); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

type issueList struct {
	Issues *[]wireIssue `json:"issues"`
	Next   string       `json:"nextPageToken"`
}

// Search returns the tickets of the query in Jira's order. truncated says that there were
// more pages than are read. A bad query is an Error with ReasonBadQuery.
func (c *Client) Search(ctx context.Context, login Login, jql string) (found []Issue, truncated bool, err error) {
	body := map[string]any{"jql": jql, "fields": fields, "maxResults": pageSize}
	var seen []string
	// The same numbers go with every page.
	again := c.reconcile()
	if again != nil {
		body["reconcileIssues"] = again
	}
	for {
		var page issueList
		if problem := c.do(ctx, login, http.MethodPost, "/rest/api/3/search/jql", body, &page); problem != nil {
			// Here a 400 is about the user's own query.
			return nil, false, badQuery(problem)
		}
		if page.Issues == nil {
			return nil, false, failed(ReasonBadAnswer)
		}
		found = append(found, issues(*page.Issues)...)
		switch {
		case page.Next == "":
			return found, false, nil
		case slices.Contains(seen, page.Next) || len(seen)+1 >= maxPages:
			return found, true, nil
		}
		seen = append(seen, page.Next)
		body = map[string]any{"jql": jql, "fields": fields, "maxResults": pageSize, "nextPageToken": page.Next}
		if again != nil {
			body["reconcileIssues"] = again
		}
	}
}

// badQuery renames the refusal of a search that Jira could not understand.
func badQuery(e *Error) *Error {
	if e.status == http.StatusBadRequest && e.Reason == ReasonBadAnswer {
		return &Error{Reason: ReasonBadQuery, Detail: e.Detail}
	}
	return e
}

// Fetch returns the tickets of the keys. Those that are not found or not visible are left
// out, and a moved one comes back under its new key.
func (c *Client) Fetch(ctx context.Context, login Login, keys []string) ([]Issue, error) {
	var found []Issue
	for batch := range slices.Chunk(keys, maxBulk) {
		var answer issueList
		body := map[string]any{"issueIdsOrKeys": batch, "fields": fields}
		if err := c.do(ctx, login, http.MethodPost, "/rest/api/3/issue/bulkfetch", body, &answer); err != nil {
			return nil, err
		}
		if answer.Issues == nil {
			return nil, failed(ReasonBadAnswer)
		}
		found = append(found, issues(*answer.Issues)...)
	}
	return found, nil
}
