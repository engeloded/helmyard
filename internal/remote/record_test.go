package remote

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tailscale"
)

func TestTheRecord(t *testing.T) {
	dir := t.TempDir()
	if record, err := Load(dir); record != nil || err != nil {
		t.Fatalf("none: %+v %v", record, err)
	}
	if err := Save(dir, Record{Way: Other, Origin: "https://yard.example"}); err != nil {
		t.Fatal(err)
	}
	record, err := Load(dir)
	if err != nil || *record != (Record{Version: 1, Way: Other, Origin: "https://yard.example"}) {
		t.Fatalf("%+v %v", record, err)
	}
	if info, err := os.Stat(filepath.Join(dir, RecordFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
	for range 2 {
		if err := Remove(dir); err != nil {
			t.Error(err)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("%v", left)
	}
}

func TestARecordThatIsNotUnderstoodAddsNothing(t *testing.T) {
	for text, newer := range map[string]bool{
		"":                false,
		"{":               false,
		"null":            false,
		`{"version":0}`:   false,
		`{"version":"1"}`: false,
		`{"way":"other","origin":"https://yard.example"}`:                                                   false,
		`{"version":2,"way":"other","origin":"https://yard.example"}`:                                       true,
		`{"version":2,"way":["a"],"more":1}`:                                                                true,
		`{"version":1,"way":"pigeon","origin":"https://yard.example"}`:                                      false,
		`{"version":1,"way":"other"}`:                                                                       false,
		`{"version":1,"way":"other","origin":"http://yard.example"}`:                                        false,
		`{"version":1,"way":"other","origin":"https://Yard.example"}`:                                       false,
		`{"version":1,"way":"other","origin":"https://yard.example/x"}`:                                     false,
		`{"version":1,"way":"other","origin":"https://yard.example","extra":1}`:                             false,
		`{"version":1,"way":"other","origin":"https://yard.example` + strings.Repeat(" ", maxRecord) + `"}`: false,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, RecordFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		record, err := Load(dir)
		if record != nil || err == nil || errors.Is(err, ErrNewer) != newer {
			t.Errorf("%.80s: %+v %v", text, record, err)
		}
	}
}

func TestOrigins(t *testing.T) {
	record := &Record{Origin: "https://yard.example"}
	for _, c := range []struct {
		allowed []string
		record  *Record
		want    []string
	}{
		{nil, nil, nil},
		{nil, record, []string{"https://yard.example"}},
		{[]string{"http://b", "https://a"}, record, []string{"http://b", "https://a", "https://yard.example"}},
		{[]string{"https://Yard.example"}, record, []string{"https://Yard.example"}},
	} {
		if got := Origins(c.allowed, c.record); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v", c.allowed, got)
		}
	}
	if got := HTTPS([]string{"http://b", "https://A", "https://a", "https://c"}); !slices.Equal(got, []string{"https://a", "https://c"}) {
		t.Errorf("%v", got)
	}
}

func TestParseOrigin(t *testing.T) {
	for typed, want := range map[string]string{
		"https://yard.example":          "https://yard.example",
		" HTTPS://Yard.Example/ ":       "https://yard.example",
		"https://yard.example:443":      "https://yard.example",
		"https://yard.example:8443":     "https://yard.example:8443",
		"https://192.0.2.7":             "https://192.0.2.7",
		"https://192.168.1.5:8443":      "https://192.168.1.5:8443", // the user's own network is right
		"https://[2001:db8:0:0::1]":     "https://[2001:db8::1]",
		"https://a1.b2.c3":              "https://a1.b2.c3",
		"https://[2001:DB8::1]:8443":    "https://[2001:db8::1]:8443",
		"https://xn--bcher-kva.example": "https://xn--bcher-kva.example",
	} {
		got, err := ParseOrigin(typed)
		if err != nil || got != want {
			t.Errorf("%q: %q %v", typed, got, err)
		}
		if again, err := ParseOrigin(got); err != nil || again != got {
			t.Errorf("%q again: %q %v", got, again, err)
		}
	}
	for _, typed := range []string{
		"", "yard.example", "http://yard.example", "https://", "https:yard.example", "https://yard", "https://yard.example/x", "https://yard.example/?", "https://yard.example?a=b",
		"https://yard.example#x", "https://yard.example#", "https://me@yard.example", "https://yard.example:", "https://yard.example:0", "https://yard.example:99999",
		"https://localhost", "https://a.localhost", "https://127.0.0.1", "https://[::1]", "https://0.0.0.0", "https://bücher.example", "https://-a.example", "https://a..example",
		"https://yard.example.", "https://yard.example\r\nX: y", "https://*.example", "https://yard.example\\evil", "javascript:alert(1)", "https://127.1", "https://0x7f.1", "https://0177.0.0.1", "https://1.2.3.4.5", "https://a.0x", "https://[::ffff:192.0.2.7]", "https://yard .example",
		"https://" + strings.Repeat("a", 64) + ".example", "https://" + strings.Repeat("abcdefgh.", 30) + "example",
	} {
		if got, err := ParseOrigin(typed); err == nil {
			t.Errorf("%q: %q", typed, got)
		}
	}
}

// A list of another version can name what this one would not take away.
func TestAListThatIsNotKnownIsNoEmptyOne(t *testing.T) {
	place := tailscale.Place{Name: "yard.tail1234.ts.net", Port: 7443, To: "7171"}
	dir := t.TempDir()
	if err := SaveUndo(dir, []tailscale.Place{place}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, UndoFile)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "{", "{}", strings.Replace(string(good), `"version":1`, `"version":2`, 1), strings.Replace(string(good), "7443", "0", 1)} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if places, err := ToUndo(dir); err == nil {
			t.Errorf("%q: %v", text, places)
		}
	}
}
