package access

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"maps"
	"math/big"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	team = "https://my-team.cloudflareaccess.com"
	me   = "me@example.com"
)

var (
	tag   = strings.Repeat("ab12", 16)
	start = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	mine  = newKey(2048)
	other = newKey(2048)
)

func newKey(bits int) *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		panic(err)
	}
	return key
}

func part(v any) string {
	raw, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func sign(key *rsa.PrivateKey, header, claims map[string]any) string {
	text := part(header) + "." + part(claims)
	sum := sha256.Sum256([]byte(text))
	raw, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return text + "." + base64.RawURLEncoding.EncodeToString(raw)
}

// rs512 is signed as it says, only not with the one algorithm that counts.
func rs512(key *rsa.PrivateKey) string {
	text := part(map[string]any{"alg": "RS512", "kid": "one", "typ": "JWT"}) + "." + part(body())
	sum := sha512.Sum512([]byte(text))
	raw, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA512, sum[:])
	if err != nil {
		panic(err)
	}
	return text + "." + base64.RawURLEncoding.EncodeToString(raw)
}

func with(m map[string]any, name string, value any) map[string]any {
	out := maps.Clone(m)
	if out[name] = value; value == nil {
		delete(out, name)
	}
	return out
}

func head() map[string]any { return map[string]any{"alg": "RS256", "kid": "one", "typ": "JWT"} }
func body() map[string]any {
	return map[string]any{
		"aud": []string{tag}, "email": me, "iss": team, "type": "app", "sub": "x",
		"iat": start.Unix(), "nbf": start.Unix(), "exp": start.Add(time.Hour).Unix(),
	}
}

// aTeam answers for the address of the keys, and fails at every other one.
type aTeam struct {
	t     *testing.T
	keys  map[string]*rsa.PrivateKey
	raw   string // in place of the keys
	fails atomic.Bool
	asked atomic.Int32
}

func jwk(id string, key *rsa.PrivateKey) map[string]any {
	return map[string]any{"kid": id, "kty": "RSA", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}
}

func (a *aTeam) RoundTrip(r *http.Request) (*http.Response, error) {
	a.asked.Add(1)
	if r.URL.String() != team+"/cdn-cgi/access/certs" {
		a.t.Errorf("asked %s", r.URL)
	}
	if a.fails.Load() {
		return nil, errors.New("no way")
	}
	text := a.raw
	if text == "" {
		var list []any
		for id, key := range a.keys {
			list = append(list, jwk(id, key))
		}
		raw, _ := json.Marshal(map[string]any{"keys": list, "public_certs": []any{}})
		text = string(raw)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(text))}, nil
}

type clock struct{ atomic.Int64 }

func (c *clock) now() time.Time { return start.Add(time.Duration(c.Load())) }

func newChecker(t *testing.T) (*Checker, *aTeam, *clock) {
	t.Helper()
	rule, err := ParseRule("my-team", tag, me)
	if err != nil {
		t.Fatal(err)
	}
	from, at := &aTeam{t: t, keys: map[string]*rsa.PrivateKey{"one": mine}}, &clock{}
	return New(rule, from, at.now), from, at
}

func ask(c *Checker, tokens ...string) (time.Time, error) {
	r, _ := http.NewRequest(http.MethodGet, "http://x/", nil)
	for _, token := range tokens {
		r.Header.Add(Header, token)
	}
	return c.Check(r)
}

func TestAGoodToken(t *testing.T) {
	c, from, _ := newChecker(t)
	for name, claims := range map[string]map[string]any{
		"as documented":     body(),
		"one audience":      with(body(), "aud", tag),
		"more audiences":    with(body(), "aud", []string{"other", tag}),
		"another case":      with(body(), "email", "Me@Example.com"),
		"no start":          with(body(), "nbf", nil),
		"a clock behind us": with(body(), "nbf", start.Add(20*time.Second).Unix()),
	} {
		if until, err := ask(c, sign(mine, head(), claims)); err != nil || !until.Equal(start.Add(time.Hour+leeway)) {
			t.Errorf("%s: %v %v", name, until, err)
		}
	}
	if from.asked.Load() != 1 {
		t.Errorf("the keys were asked for %d times", from.asked.Load())
	}
}

func TestEveryOtherTokenIsRefused(t *testing.T) {
	good := sign(mine, head(), body())
	parts := strings.Split(good, ".")
	public, _ := x509.MarshalPKIXPublicKey(&mine.PublicKey)
	hs := func(secret []byte) string {
		text := part(with(head(), "alg", "HS256")) + "." + parts[1]
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(text))
		return text + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}
	for name, tokens := range map[string][]string{
		"none":                  {},
		"empty":                 {""},
		"two":                   {good, good},
		"two in one":            {good + "," + good},
		"a word before":         {"Bearer " + good},
		"no token":              {"abc"},
		"too long":              {good + strings.Repeat("A", maxToken)},
		"expired":               {sign(mine, head(), with(body(), "exp", start.Add(-time.Minute).Unix()))},
		"no expiry":             {sign(mine, head(), with(body(), "exp", nil))},
		"expiry is a word":      {sign(mine, head(), with(body(), "exp", "never"))},
		"not yet valid":         {sign(mine, head(), with(body(), "nbf", start.Add(time.Minute).Unix()))},
		"from the future":       {sign(mine, head(), with(body(), "iat", start.Add(time.Minute).Unix()))},
		"another application":   {sign(mine, head(), with(body(), "aud", []string{strings.Repeat("cd", 32)}))},
		"no audience":           {sign(mine, head(), with(body(), "aud", nil))},
		"another team":          {sign(mine, head(), with(body(), "iss", "https://evil.cloudflareaccess.com"))},
		"a team like ours":      {sign(mine, head(), with(body(), "iss", team+".evil.example"))},
		"no issuer":             {sign(mine, head(), with(body(), "iss", nil))},
		"the team's own token":  {sign(mine, head(), with(body(), "type", "org"))},
		"no type":               {sign(mine, head(), with(body(), "type", nil))},
		"somebody else":         {sign(mine, head(), with(body(), "email", "you@example.com"))},
		"a service token":       {sign(mine, head(), with(with(body(), "email", nil), "common_name", "x.access"))},
		"another key":           {sign(other, head(), body())},
		"an unknown key id":     {sign(mine, with(head(), "kid", "two"), body())},
		"no key id":             {sign(mine, with(head(), "kid", nil), body())},
		"a key id of no text":   {sign(mine, with(head(), "kid", 1), body())},
		"its own key":           {sign(other, with(with(head(), "jwk", jwk("two", other)), "kid", "two"), body())},
		"its own address":       {sign(other, with(with(head(), "jku", "https://evil.example/certs"), "kid", "two"), body())},
		"something it asks for": {sign(mine, with(head(), "crit", []string{"x"}), body())},
		"alg none":              {part(with(head(), "alg", "none")) + "." + parts[1] + "."},
		"alg none, signed":      {part(with(head(), "alg", "none")) + "." + parts[1] + "." + parts[2]},
		"no signature":          {parts[0] + "." + parts[1] + "."},
		"other claims":          {parts[0] + "." + part(with(body(), "sub", "y")) + "." + parts[2]},
		"RS512":                 {rs512(mine)},
		"HMAC, public key PEM":  {hs(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))},
		"HMAC, public key DER":  {hs(public)},
		"HMAC, modulus":         {hs(mine.N.Bytes())},
	} {
		c, _, _ := newChecker(t)
		if until, err := ask(c, tokens...); !errors.Is(err, ErrRefused) || !until.IsZero() {
			t.Errorf("%s: %v %v", name, until, err)
		}
	}
	// Only the header counts.
	c, _, _ := newChecker(t)
	r, _ := http.NewRequest(http.MethodGet, "http://x/?"+Header+"="+good, nil)
	r.AddCookie(&http.Cookie{Name: cookie, Value: good})
	r.Header.Set("Authorization", "Bearer "+good)
	if _, err := c.Check(r); !errors.Is(err, ErrRefused) {
		t.Error(err)
	}
}

// No keys, no entry.
func TestTheKeys(t *testing.T) {
	good := sign(mine, head(), body())
	c, from, at := newChecker(t)
	from.fails.Store(true)
	for range 5 {
		if _, err := ask(c, good); err == nil {
			t.Fatal("let in without keys")
		}
	}
	if from.asked.Load() != 1 || c.Ready(t.Context()) == nil {
		t.Errorf("asked %d times in one moment", from.asked.Load())
	}
	from.fails.Store(false)
	at.Add(int64(fetchPause))
	if _, err := ask(c, good); err != nil {
		t.Fatal(err)
	}
	// Tokens with made-up key ids do not make us ask again and again.
	asked := from.asked.Load()
	for range 5 {
		_, _ = ask(c, sign(other, with(head(), "kid", "made-up"), body()))
	}
	if from.asked.Load() != asked {
		t.Errorf("asked %d times more", from.asked.Load()-asked)
	}
	// A new key is found, at the earliest after the pause.
	from.keys = map[string]*rsa.PrivateKey{"one": mine, "two": other}
	at.Add(int64(fetchPause))
	if _, err := ask(c, sign(other, with(head(), "kid", "two"), body())); err != nil {
		t.Error(err)
	}
	// Without an answer they stay good for a day and no longer.
	long := with(body(), "exp", start.Add(100*time.Hour).Unix())
	from.fails.Store(true)
	at.Add(int64(2 * time.Hour))
	if _, err := ask(c, sign(mine, head(), long)); err != nil {
		t.Error(err)
	}
	at.Add(int64(goodFor))
	for !c.keys.fetching.TryLock() { // until the one on the side is done
		time.Sleep(time.Millisecond)
	}
	c.keys.fetching.Unlock()
	if _, err := ask(c, sign(mine, head(), long)); err == nil {
		t.Error("let in with keys of long ago")
	}
}

// A key that is withdrawn goes within the time it takes to ask again.
func TestAWithdrawnKey(t *testing.T) {
	c, from, at := newChecker(t)
	long := sign(mine, head(), with(body(), "exp", start.Add(100*time.Hour).Unix()))
	if _, err := ask(c, long); err != nil {
		t.Fatal(err)
	}
	from.keys = map[string]*rsa.PrivateKey{"two": other}
	at.Add(int64(freshFor))
	_, _ = ask(c, long) // asks on the side
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if key, _ := c.keys.look("one"); key == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the key is still there")
		}
	}
	if _, err := ask(c, long); err == nil {
		t.Error("let in with a withdrawn key")
	}
}

func TestKeysThatAreNotTaken(t *testing.T) {
	small := newKey(1024)
	set := func(changes ...any) string {
		key := jwk("one", mine)
		for i := 0; i < len(changes); i += 2 {
			key[changes[i].(string)] = changes[i+1]
		}
		raw, _ := json.Marshal(map[string]any{"keys": []any{key}})
		return string(raw)
	}
	if _, err := parseKeys([]byte(set())); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"nothing": "", "a page": "<html>", "none": `{"keys":[]}`, "another algorithm": set("alg", "RS512"), "no algorithm": set("alg", ""),
		"another kind": set("kty", "oct", "k", "AAAA"), "to encrypt": set("use", "enc"), "no id": set("kid", ""), "a small one": set("n", jwk("", small)["n"]),
		"exponent 1": set("e", "AQ"), "even exponent": set("e", "AQAA"), "long exponent": set("e", "AQAAAAAB"), "no number": set("n", "!"),
		"too many": `{"keys":[` + strings.TrimSuffix(strings.Repeat("{},", maxKeys+1), ",") + `]}`,
	} {
		if known, err := parseKeys([]byte(raw)); err == nil {
			t.Errorf("%s: %v", name, known)
		}
	}
	c, from, _ := newChecker(t)
	from.raw = set() + strings.Repeat(" ", maxKeySet)
	if err := c.Ready(t.Context()); err == nil {
		t.Error("an endless answer was taken")
	}
}

func TestTheRule(t *testing.T) {
	want := Rule{"my-team", tag, me}
	for _, typed := range []string{"my-team", " My-Team ", "my-team.cloudflareaccess.com", "https://my-team.cloudflareaccess.com/"} {
		if got, err := ParseRule(typed, " "+strings.ToUpper(tag), "Me@example.com "); err != nil || got != want || !got.IsValid() {
			t.Errorf("%q: %+v %v", typed, got, err)
		}
	}
	for _, c := range [][3]string{
		{"", tag, me}, {"evil.example/x", tag, me}, {"a.b", tag, me}, {"my team", tag, me}, {"team@evil.example", tag, me}, {"evil.example#", tag, me}, {"-a", tag, me},
		{"my-team", "", me}, {"my-team", tag[1:], me}, {"my-team", tag + "0", me}, {"my-team", strings.Repeat("g", 64), me},
		{"my-team", tag, ""}, {"my-team", tag, "example.com"}, {"my-team", tag, "@example.com"}, {"my-team", tag, "*@example.com"}, {"my-team", tag, "a@b@example.com"},
		{"my-team", tag, "a@example.com,b@example.com"}, {"my-team", tag, "a@example"}, {"my-team", tag, "a b@example.com"}, {"my-team", tag, "a@example.com\nx"},
	} {
		if got, err := ParseRule(c[0], c[1], c[2]); err == nil {
			t.Errorf("%q: %+v", c, got)
		}
	}
	if (Rule{"My-Team", tag, me}).IsValid() || (Rule{}).IsValid() {
		t.Error("a rule that nobody gave is valid")
	}
}

// Letters that only count as K and S when case is ignored are of another address.
func TestAnAddressThatOnlyLooksTheSame(t *testing.T) {
	c, _, _ := newChecker(t)
	c.rule.Email = "kris@example.com"
	for email, in := range map[string]bool{"Kris@Example.com": true, "\u212aris@example.com": false, "kri\u017f@example.com": false} {
		if _, err := ask(c, sign(mine, head(), with(body(), "email", email))); (err == nil) != in {
			t.Errorf("%q: %v", email, err)
		}
	}
}

// Ages that a clock gives which was ahead before do not make old keys fresh, nor keep new ones from being asked for.
func TestAClockThatIsPutBack(t *testing.T) {
	good := sign(mine, head(), with(body(), "exp", start.Add(500*time.Hour).Unix()))
	c, from, at := newChecker(t)
	from.fails.Store(true)
	at.Store(int64(100 * time.Hour)) // the machine began with a clock that was ahead, and without a network
	_, _ = ask(c, good)
	from.fails.Store(false)
	at.Store(int64(time.Hour))
	if _, err := ask(c, good); err != nil {
		t.Errorf("an hour after the clock was put right: %v, asked %d times", err, from.asked.Load())
	}

	c, from, at = newChecker(t)
	at.Store(int64(100 * time.Hour))
	if _, err := ask(c, good); err != nil {
		t.Fatal(err)
	}
	from.keys = map[string]*rsa.PrivateKey{"two": other} // withdrawn
	at.Store(int64(time.Hour))
	_, _ = ask(c, good)
	at.Store(int64(50 * time.Hour)) // 49 h later
	_, _ = ask(c, good)
	if _, err := ask(c, good); err == nil {
		t.Errorf("a key that was withdrawn 49 h ago still opens, asked %d times", from.asked.Load())
	}
}
