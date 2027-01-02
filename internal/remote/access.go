package remote

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// CheckAccess asks at the address of a tunnel as a stranger does. OutcomeHere is that Access of this team stands
// before it and sends the stranger to its own page. refusal is what this SessionBay itself says to whoever comes
// without Access: an answer with it came the whole way through. via is nil but in tests.
func CheckAccess(ctx context.Context, origin, team, refusal string, via func(*http.Transport)) Outcome {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	res, done, err := get(ctx, origin+"/", via)
	if err != nil {
		var untrusted *tls.CertificateVerificationError
		if errors.As(err, &untrusted) {
			return OutcomeUntrusted
		}
		return OutcomeUnreachable
	}
	defer done()
	body, _ := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	switch {
	case strings.Contains(string(body), refusal):
		return OutcomeOpen
	case res.StatusCode >= 300 && res.StatusCode < 400:
		to, err := url.Parse(res.Header.Get("Location"))
		if err == nil && to.Scheme == "https" && strings.EqualFold(to.Host, team) {
			return OutcomeHere
		}
	case res.StatusCode >= 500: // Cloudflare itself, while the tunnel or the name is new
		return OutcomeUnreachable
	}
	return OutcomeOther
}
