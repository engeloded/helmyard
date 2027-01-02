// Package accesstest is a made-up team of Cloudflare Access for tests: its keys, and tokens signed with them.
package accesstest

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/engeloded/sessionbay/internal/access"
)

const keyID = "key-1"

// Team answers as the transport of whoever asks for its keys, and nothing else reaches it.
type Team struct {
	Rule access.Rule
	t    testing.TB
	key  *rsa.PrivateKey
}

// New makes a team with one application, for me@example.com.
func New(t testing.TB) *Team {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rule, err := access.ParseRule("my-team", strings.Repeat("ab12", 16), "me@example.com")
	if err != nil {
		t.Fatal(err)
	}
	return &Team{rule, t, key}
}

// RoundTrip gives the keys.
func (m *Team) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != "https://my-team.cloudflareaccess.com/cdn-cgi/access/certs" {
		return nil, errors.New("accesstest: nothing is there")
	}
	raw, err := json.Marshal(map[string]any{"keys": []any{map[string]string{
		"kid": keyID, "kty": "RSA", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(m.key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(m.key.E)).Bytes()),
	}}})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
}

// Token is what Access would send for this person from one moment to another.
func (m *Team) Token(email string, from, until time.Time) string {
	m.t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": "https://my-team.cloudflareaccess.com", "aud": []string{m.Rule.Audience}, "email": email, "type": "app", "sub": "someone",
		"iat": from.Unix(), "nbf": from.Unix(), "exp": until.Unix(),
	})
	token.Header["kid"] = keyID
	signed, err := token.SignedString(m.key)
	if err != nil {
		m.t.Fatal(err)
	}
	return signed
}
