package github

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// The app's own texts, each with what to do next: nothing of what gh or GitHub say is passed on.
// Those that end in Token are for a login that gh takes from a variable, with its name.
const (
	messageNoProgram  = "The program gh is not on this machine. Install it from cli.github.com, and log in with \"gh auth login\"."
	messageLogin      = "gh is not logged in, or GitHub refused the login. Run \"gh auth login\" on the machine that runs SessionBay."
	messageLoginToken = "GitHub refused the token in %[1]s. Put a valid one there and start SessionBay again, or take the variable away and run \"gh auth login\"."
	messageScope      = "The login of gh lacks the scope \"repo\". Run \"gh auth refresh -s repo\" on the machine that runs SessionBay."
	messageScopeToken = "The token in %[1]s lacks a right. Give it the scope \"repo\", or reading and writing of issues, in GitHub's settings."
	messageSSO        = "This organization wants single sign-on. Run \"gh auth refresh\" on the machine that runs SessionBay, and authorize the organization in the browser."
	messageSSOToken   = "This organization wants single sign-on. Authorize the token in %[1]s for it, in GitHub's settings for tokens."
	messageForbidden  = "GitHub does not allow your login to do this. Ask the owners of the repository for the right to triage issues."
	messageLimited    = "GitHub asks to wait: too many requests. Try again in %s."
	messageNotFound   = "GitHub has no such issue, or your login may not see it. Look at its address on GitHub."
	messageNoRepo     = "GitHub has no such repository, or your login may not see it. Look at its name in the configuration."
	messageRenamed    = "GitHub now calls the repository %s %s. Change its name in \"boards\" in the configuration, and try again."
	messageInvalid    = "GitHub refused these values. Change them, or try it on GitHub to see why."
	messageBroken     = "GitHub's answer cannot be read. Try again, and update gh if that does not help."
	messageOwn        = "GitHub has an error of its own. Try again in a few minutes, or look at githubstatus.com."
	messageTimeout    = "GitHub did not answer in time. Try again in a few minutes."
	messageOffline    = "GitHub cannot be reached. Look at the connection of the machine that runs SessionBay, and try again."
)

func broken() *tracker.Error { return tracker.Fail(tracker.Broken, messageBroken) }

// limited says how long to wait, in whole minutes.
func limited(wait time.Duration) string {
	minutes := int((wait + time.Minute - 1) / time.Minute)
	if minutes <= 1 {
		return fmt.Sprintf(messageLimited, "a minute")
	}
	return fmt.Sprintf(messageLimited, strconv.Itoa(minutes)+" minutes")
}

// words chooses what to tell: gh takes a token from a variable before its own login, and then
// logging in again changes nothing. Only the variable's name is looked at, and that it has a value.
func (c *Client) words(login, token string) string {
	env := c.Env()
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		last := ""
		for _, kv := range env { // of two with one name the last counts
			if value, ok := strings.CutPrefix(kv, name+"="); ok {
				last = value
			}
		}
		if last != "" {
			return fmt.Sprintf(token, name)
		}
	}
	return login
}

// locked is the error for a login that first has to be given a right, nil if that is not why.
func (c *Client) locked(errs []gqlError) error {
	for _, e := range errs {
		switch {
		case e.Extensions.SAML:
			return tracker.Fail(tracker.Login, c.words(messageSSO, messageSSOToken))
		case e.Type == "INSUFFICIENT_SCOPES":
			return tracker.Fail(tracker.Login, c.words(messageScope, messageScopeToken))
		}
	}
	return nil
}

// under are the errors for what lies at this place of the answer, or below it.
func under(errs []gqlError, place ...string) (out []gqlError) {
	for _, e := range errs {
		if len(e.Path) < len(place) {
			continue
		}
		if slices.EqualFunc(e.Path[:len(place)], place, func(at any, name string) bool { return at == name }) {
			out = append(out, e)
		}
	}
	return out
}

// missed are the fields of the issue at this place of the answer that an error names.
func missed(errs []gqlError, place ...string) (out []string) {
	for _, e := range under(errs, place...) {
		if len(e.Path) > len(place) {
			if name, ok := e.Path[len(place)].(string); ok {
				out = append(out, name)
			}
		}
	}
	return out
}

// lacksScope compares what GitHub wants with what the login has, where it tells both.
func lacksScope(header http.Header) bool {
	scopes := func(name string) []string {
		return strings.FieldsFunc(header.Get(name), func(r rune) bool { return r == ',' || r == ' ' })
	}
	wanted, has := scopes("X-Accepted-Oauth-Scopes"), scopes("X-Oauth-Scopes")
	return len(wanted) > 0 && len(header.Values("X-Oauth-Scopes")) > 0 && !slices.ContainsFunc(wanted, func(s string) bool { return slices.Contains(has, s) })
}

// tooMany is the error for a limit, with the wait that the headers ask for.
func tooMany(header http.Header, now time.Time) error {
	wait := minWait
	if seconds, err := strconv.ParseInt(header.Get("Retry-After"), 10, 32); err == nil {
		wait = time.Duration(seconds) * time.Second
	} else if at, err := strconv.ParseInt(header.Get("X-Ratelimit-Reset"), 10, 64); err == nil && header.Get("X-Ratelimit-Remaining") == "0" {
		wait = time.Unix(at, 0).Sub(now)
	}
	wait = min(max(wait, minWait), maxWait)
	return &tracker.Error{Reason: tracker.Limited, Message: limited(wait), Wait: wait}
}

func (c *Client) statusError(code int, header http.Header, body []byte, now time.Time) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized:
		return tracker.Fail(tracker.Login, c.words(messageLogin, messageLoginToken))
	case code == http.StatusTooManyRequests:
		return tooMany(header, now)
	case code == http.StatusForbidden:
		switch {
		case header.Get("Retry-After") != "" || header.Get("X-Ratelimit-Remaining") == "0" || strings.Contains(strings.ToLower(string(body)), "secondary rate limit"):
			return tooMany(header, now)
		// The header can also say "partial-results", which is no reason for a refusal.
		case strings.HasPrefix(header.Get("X-Github-Sso"), "required"):
			return tracker.Fail(tracker.Login, c.words(messageSSO, messageSSOToken))
		case lacksScope(header):
			return tracker.Fail(tracker.Login, c.words(messageScope, messageScopeToken))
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
