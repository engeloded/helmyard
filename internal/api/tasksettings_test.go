package api

import (
	"context"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// keeps is a source with the settings of one board.
type keeps struct {
	tracker.Source
	text, revision string
	refuse         *tracker.SettingsError
	saved, checked int
}

func (k *keeps) ReadSettings(_ context.Context, board string) (tracker.BoardSettings, error) {
	if board != "shop" {
		return tracker.BoardSettings{}, &tracker.SettingsError{Code: tracker.SettingsMissing, SettingsFault: tracker.SettingsFault{Message: "none"}}
	}
	return tracker.BoardSettings{File: "/made/up/shop.json", Text: &k.text, Revision: k.revision, Fixed: map[string]string{"root": "why"}}, nil
}

func (k *keeps) SaveSettings(_ context.Context, _, text, _ string, check bool) (string, error) {
	switch {
	case k.refuse != nil:
		return "", k.refuse
	case check:
		k.checked++
		return k.revision, nil
	}
	k.saved++
	k.text, k.revision = text, k.revision+"+"
	return k.revision, nil
}

func TestTheSettingsOfABoard(t *testing.T) {
	source := &keeps{text: `{"root":"/shop"}`, revision: "1"}
	r := newRigOf(t, func(c string) string { return c }, source)
	r.golden("GET", "/api/tasks/settings?project=AB&board=shop", "", 200,
		`{"file":"/made/up/shop.json","text":"{\"root\":\"/shop\"}","withheld":null,"revision":"1","error":null,"fixed":{"root":"why"}}`)
	r.golden("GET", "/api/tasks/settings?project=AB&board=other", "", 404, `{"error":"none","reason":"settings_missing"}`)
	const body = `{"project":"AB","board":"shop","text":"{marker-text}","revision":"1"}`
	r.golden("POST", "/api/tasks/settings/check", body, 200, `{"valid":true}`)
	if source.checked != 1 || source.saved != 0 {
		t.Errorf("%+v", source)
	}
	r.golden("PUT", "/api/tasks/settings", body, 200, `{"revision":"1+"}`)
	for _, one := range []string{`{"project":"AB","board":"shop","text":"x"}`, `{"project":"AB","board":"shop","revision":"1"}`} {
		if status, raw := r.call("PUT", "/api/tasks/settings", one); status != 400 {
			t.Error(one, status, raw)
		}
	}
	for code, status := range map[string]int{tracker.SettingsInvalid: 422, tracker.SettingsChanged: 409, tracker.SettingsBusy: 409} {
		source.refuse = &tracker.SettingsError{Code: code, SettingsFault: tracker.SettingsFault{Key: "ids.width", Message: "no"}}
		for _, route := range []string{"PUT /api/tasks/settings", "POST /api/tasks/settings/check"} {
			method, path, _ := strings.Cut(route, " ")
			r.golden(method, path, body, status, `{"error":"no","reason":"settings_`+code+`","key":"ids.width"}`)
		}
	}
	if source.saved != 1 {
		t.Errorf("saved %d times", source.saved)
	}
}

func TestASourceWithoutSettingsHasNone(t *testing.T) {
	r := newRig(t)
	r.golden("GET", "/api/tasks/settings?project=AB&board=mine", "", 404, `{"error":"The boards of this project have no settings of their own.","reason":"not_found"}`)
	if status, _ := r.call("GET", "/api/tasks/settings?project=none&board=mine", ""); status != 404 {
		t.Error(status)
	}
	for _, route := range []string{"PUT /api/tasks/settings", "POST /api/tasks/settings/check"} {
		method, path, _ := strings.Cut(route, " ")
		if status, _ := r.call(method, path, `{"project":"none","board":"shop","text":"x","revision":"1"}`); status != 404 {
			t.Error(route, status)
		}
	}
}
