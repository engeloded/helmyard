// Package access checks the token that Cloudflare Access puts on each request it lets through. A tunnel alone is
// public. So SessionBay does not trust that an Access rule is there: without a good token nothing gets in, and
// a rule that is forgotten or removed closes the door.
package access

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// Header carries the token to who is behind the tunnel.
	Header = "Cf-Access-Jwt-Assertion"
	// cookie is the same token as the browser holds it. It is not looked at: only the header is said to come always.
	cookie = "CF_Authorization"

	maxToken = 16 << 10
	// leeway is for clocks that are not quite the same.
	leeway = 30 * time.Second
)

// ErrRefused is every token that is not good. Who sent it is not told why.
var ErrRefused = errors.New("access: no valid token of Cloudflare Access")

// Rule is which tokens are good. Nothing of it is a secret.
type Rule struct {
	// Team is the name of the user's Zero Trust organisation, as in TEAM.cloudflareaccess.com.
	Team string `json:"team"`
	// Audience is the tag of the one application.
	Audience string `json:"audience"`
	// Email is the address of the one person who may come in. An Access rule that lets in more people than the
	// user meant lets them in at Cloudflare only.
	Email string `json:"email"`
}

var (
	teamName    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	audienceTag = regexp.MustCompile(`^[0-9a-f]{64}$`)
	emailShape  = regexp.MustCompile(`^[^\s@<>",;:\\()\[\]*]+@([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9-]*[a-z0-9]$`)
)

const teamDomain = ".cloudflareaccess.com"

// ParseRule makes a rule of what the user typed, or says what is wrong with it.
func ParseRule(team, audience, email string) (Rule, error) {
	team = strings.ToLower(strings.TrimSpace(team))
	team = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(team, "https://"), "/"), teamDomain)
	// Before the rule is made: the team becomes the host that the keys are asked for at.
	if !teamName.MatchString(team) {
		return Rule{}, errors.New("the team is a name such as my-team, from my-team" + teamDomain)
	}
	rule := Rule{team, strings.ToLower(strings.TrimSpace(audience)), strings.ToLower(strings.TrimSpace(email))}
	switch {
	case !audienceTag.MatchString(rule.Audience):
		return Rule{}, errors.New("the Application Audience (AUD) Tag has 64 digits and letters from a to f")
	case len(rule.Email) > 254 || !emailShape.MatchString(rule.Email):
		return Rule{}, errors.New("the e-mail address is that of one person, such as me@example.com")
	}
	return rule, nil
}

// IsValid reports that ParseRule gave it.
func (r Rule) IsValid() bool {
	again, err := ParseRule(r.Team, r.Audience, r.Email)
	return err == nil && again == r
}

// Host is where the team signs in.
func (r Rule) Host() string { return r.Team + teamDomain }

func (r Rule) issuer() string { return "https://" + r.Host() }

// Checker checks tokens against one rule.
type Checker struct {
	rule   Rule
	keys   *keys
	parser *jwt.Parser
}

// New makes one. transport is nil but in tests, and now is the clock.
func New(rule Rule, transport http.RoundTripper, now func() time.Time) *Checker {
	return &Checker{rule: rule, keys: newKeys(rule.issuer()+"/cdn-cgi/access/certs", transport, now), parser: jwt.NewParser(
		// The one that Cloudflare documents. Neither "none" nor one that would take the public key for a password.
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(rule.issuer()), jwt.WithAudience(rule.Audience),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithLeeway(leeway), jwt.WithStrictDecoding(), jwt.WithTimeFunc(now),
	)}
}

type claims struct {
	jwt.RegisteredClaims
	Type  string `json:"type"`
	Email string `json:"email"`
}

// Check says until when the request may go on, its leeway included, or refuses it with ErrRefused. The keys come from the team's
// own address and never from what a token says.
func (c *Checker) Check(r *http.Request) (until time.Time, err error) {
	sent := r.Header.Values(Header)
	if len(sent) != 1 || len(sent[0]) > maxToken {
		return time.Time{}, ErrRefused
	}
	var said claims
	token, err := c.parser.ParseWithClaims(sent[0], &said, func(t *jwt.Token) (any, error) { return c.key(r.Context(), t) })
	if err != nil || !token.Valid || said.Type != "app" || !sameEmail(said.Email, c.rule.Email) {
		return time.Time{}, ErrRefused
	}
	return said.ExpiresAt.Add(leeway), nil
}

// sameEmail lets only A to Z stand for a to z. Some letters of other alphabets count as such to EqualFold, and are
// somebody else's address.
func sameEmail(a, b string) bool {
	return a == b || isASCII(a) && isASCII(b) && strings.EqualFold(a, b)
}

func isASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII })
}

func (c *Checker) key(ctx context.Context, t *jwt.Token) (any, error) {
	id, _ := t.Header["kid"].(string)
	if _, must := t.Header["crit"]; id == "" || must { // it asks for something that is not known here
		return nil, ErrRefused
	}
	if key := c.keys.get(ctx, id); key != nil {
		return key, nil
	}
	return nil, ErrRefused
}

// Ready fetches the keys, so that a wrong team is found before anything leads here.
func (c *Checker) Ready(ctx context.Context) error { return c.keys.fetch(ctx) }

// Strip takes the token out of a request once it was checked, so that no program to which the request goes on,
// such as the editor, can come in with it as the user.
func Strip(header http.Header) {
	header.Del(Header)
	var kept []string
	for _, line := range header["Cookie"] {
		parts := slices.DeleteFunc(strings.Split(line, ";"), func(part string) bool {
			name, _, _ := strings.Cut(part, "=")
			return strings.EqualFold(strings.TrimSpace(name), cookie)
		})
		if line = strings.TrimSpace(strings.Join(parts, ";")); line != "" {
			kept = append(kept, line)
		}
	}
	if header.Del("Cookie"); len(kept) > 0 {
		header["Cookie"] = kept
	}
}
