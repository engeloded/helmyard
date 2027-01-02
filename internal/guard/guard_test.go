package guard

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const private = "words of a conversation"

// logged is what do writes to the log.
func logged(t *testing.T, do func()) string {
	t.Helper()
	var out bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&out)
	noted.Clear()
	do()
	return out.String()
}

func breaks() error { panic(private) }

func TestAPanicBecomesAnError(t *testing.T) {
	var text []string
	for name, do := range map[string]func() error{
		"string":                 breaks,
		"*errors.errorString":    func() error { panic(errors.New(private)) },
		"runtime.boundsError":    func() error { return errors.New(text[len(text)]) },
		"*runtime.PanicNilError": func() error { panic(nil) },
	} {
		var err error
		said := logged(t, func() { err = Do("a test", do) })
		if !IsCrash(err) || err.Error() != "a test crashed ("+name+")" {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(said, private) || !strings.Contains(said, "guard.") || strings.Count(said, "\n") != 1 {
			t.Errorf("%s: logged %q", name, said)
		}
	}
}

func TestWithoutAPanicNothingChanges(t *testing.T) {
	wrong := errors.New("wrong")
	said := logged(t, func() {
		if err := Do("a test", func() error { return wrong }); err != wrong || IsCrash(err) {
			t.Error(err)
		}
		if err := Do("a test", func() error { return nil }); err != nil {
			t.Error(err)
		}
	})
	if said != "" {
		t.Errorf("logged %q", said)
	}
}

func TestAPlaceIsLoggedOnce(t *testing.T) {
	said := logged(t, func() {
		for range 3 {
			_ = Do("a test", breaks)
		}
		_ = Do("a test", func() error { panic(1) })
	})
	if strings.Count(said, "\n") != 2 || !strings.Contains(said, "guard.breaks:") {
		t.Errorf("logged %q", said)
	}
}

func TestKeepBeginsALoopAnew(t *testing.T) {
	before := again
	again = time.Millisecond
	defer func() { again = before }()
	runs := 0
	logged(t, func() {
		Keep(t.Context(), "a loop", func(context.Context) {
			if runs++; runs < 3 {
				panic(private)
			}
		})
	})
	if runs != 3 {
		t.Errorf("%d runs", runs)
	}
	again = time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	logged(t, func() { Keep(ctx, "a loop", func(context.Context) { cancel(); panic(private) }) }) // returns at once
}

func TestAHandlerThatPanicsIsCutOff(t *testing.T) {
	said := logged(t, func() {
		server := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/bad" {
				panic(private)
			}
		})))
		defer server.Close()
		if answer, err := http.Get(server.URL + "/bad"); err == nil {
			answer.Body.Close()
			t.Errorf("status %d", answer.StatusCode)
		}
		answer, err := http.Get(server.URL + "/good")
		if err != nil {
			t.Fatal(err)
		}
		answer.Body.Close()
	})
	if strings.Contains(said, private) || !strings.Contains(said, "a request crashed (string)") {
		t.Errorf("logged %q", said)
	}
}
