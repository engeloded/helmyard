package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/legacy"
)

func TestTheLoginOfTheEarlierNameIsTakenOverOnce(t *testing.T) {
	s := &Server{cfg: Config{Port: "7171"}}
	earlier, name := legacy.CookieName("7171"), s.cookieName()
	var seen string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.adoptLogin(w, r)
		seen = r.Header.Get("Cookie")
	})
	for sent, want := range map[string]struct {
		passed string
		set    int
	}{
		earlier + "=abc; other=1":          {name + "=abc; other=1", 2},
		name + "=new; " + earlier + "=abc": {name + "=new; " + earlier + "=abc", 1},
		"other=1":                          {"other=1", 0},
	} {
		r, w := httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder()
		r.Header.Set("Cookie", sent)
		handler.ServeHTTP(w, r)
		set := w.Header().Values("Set-Cookie")
		if seen != want.passed || len(set) != want.set {
			t.Errorf("%q: passed on %q, set %q", sent, seen, set)
		}
		if want.set > 0 && !strings.HasPrefix(set[0], earlier+"=; ") {
			t.Errorf("%q: the earlier cookie stays: %q", sent, set[0])
		}
	}
}
