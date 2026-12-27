package gateway

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const key = "very-secret"

func TestModelsAreListedWithTheKeyOfTheAgent(t *testing.T) {
	var asked []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization"))
		if r.URL.Path == "/v1/models" {
			http.Redirect(w, r, "/v1/models/", http.StatusTemporaryRedirect)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-5-6","display_name":" Claude  Sonnet 5.6 "},{"id":"team/fast-1"},{"id":"team/fast-1"},{"id":"--flag"},{"id":"a b"}]}`))
	}))
	defer s.Close()
	got, err := Endpoint{URL: s.URL + "/v1/models", Header: map[string]string{"Authorization": "Bearer " + key}, Query: map[string]string{"limit": "1000"}}.Models(t.Context())
	if want := []Model{{"claude-sonnet-5-6", "Claude Sonnet 5.6"}, {"team/fast-1", ""}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if want := []string{"GET /v1/models?limit=1000 Bearer " + key, "GET /v1/models/ Bearer " + key}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q", asked)
	}
}

func TestWhatIsRefusedNamesNoKey(t *testing.T) {
	others := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { others++ }))
	defer other.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, other.URL+"/"+key, http.StatusFound)
		case "/refused":
			http.Error(w, key, http.StatusUnauthorized)
		case "/long":
			_, _ = w.Write([]byte(`{"data":[{"id":"a"}],"more":"` + strings.Repeat("x", maxAnswer) + `"}`))
		case "/empty":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			_, _ = w.Write([]byte("<p>" + key))
		}
	}))
	defer s.Close()
	for _, at := range []string{s.URL + "/away", s.URL + "/refused", s.URL + "/long", s.URL + "/empty", s.URL + "/page", "http://gateway.example/v1/models",
		"ftp://127.0.0.1/", "https://me:" + key + "@gateway.example/", "http://127.0.0.1:1/" + key, "%" + key} {
		got, err := Endpoint{URL: at, Header: map[string]string{"X-Api-Key": key}, Query: map[string]string{"k": key}}.Models(t.Context())
		if err == nil || got != nil || strings.Contains(err.Error(), key) {
			t.Errorf("%s: %+v, %v", at, got, err)
		}
	}
	if others > 0 {
		t.Error("another host was asked")
	}
}
