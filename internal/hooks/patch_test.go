package hooks

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

// What another program or the user wrote stays byte for byte, whatever its order and spaces.
func TestOnlyTheAppsOwnEntriesAreWritten(t *testing.T) {
	const before = "{\n    \"zeta\" : [1,2 , 3],\n    \"hooks\": {\n        \"Stop\": [\n            { \"hooks\": [ {\"type\":\"command\", \"command\":\"other \\u00e9\"} ] }\n        ]\n    },\n    \"alpha\": \"\\u003c\"\n}"
	f := file(t, store.HarnessCodex, before)
	if _, err := Install(f, "/h", false); err != nil {
		t.Fatal(err)
	}
	raw, _ := contents(t, f)
	first, rest, _ := strings.Cut(before, "] }\n        ]\n    }")
	if !strings.HasPrefix(raw, first+"] },\n            {\n") || !strings.HasSuffix(raw, rest) {
		t.Fatal(raw)
	}
	// A stale entry is replaced where it stands, and nothing around it.
	if _, err := Install(f, "/new", false); err != nil {
		t.Fatal(err)
	}
	if now, _ := contents(t, f); now != strings.ReplaceAll(raw, "'/h'", "'/new'") {
		t.Fatal(now)
	}
	if _, err := Uninstall(f, false); err != nil {
		t.Fatal(err)
	}
	if now, _ := contents(t, f); now != before {
		t.Fatalf("not as before:\n%s", now)
	}
}

func TestOneLineAndTwoOfAKey(t *testing.T) {
	f := file(t, store.HarnessCodex, `{"b":1,"hooks":{"PermissionRequest":[],"Stop":[{"hooks":[]}]}, "a":2}`)
	if _, err := Install(f, "/h", false); err != nil {
		t.Fatal(err)
	}
	if raw, _ := contents(t, f); !strings.HasPrefix(raw, `{"b":1,"hooks":{`) || !strings.HasSuffix(raw, `}, "a":2}`) {
		t.Fatal(raw)
	}
	f = file(t, store.HarnessCodex, `{"hooks":{"Stop":[]},"hooks":{"Stop":[{"hooks":[{"command":"x"}]}]}}`)
	if _, err := Install(f, "/h", false); err != nil {
		t.Fatal(err)
	}
	if list := listOf(t, f, "Stop"); len(list) != 2 || commandOf(list[0]) != "x" {
		t.Fatal(list)
	}
}

// The entry that counts is the last, which can have fewer items than the first, or be of another kind.
func TestTwoOfAKeyOfDifferentShapes(t *testing.T) {
	for _, before := range []string{
		`{"hooks":{"Stop":[{"hooks":[]},{"hooks":[]},{"hooks":[]}],"Stop":[]}, "a":1}`,
		`{"hooks":{"Stop":[1,2]},"hooks":{},"a":1}`,
		`{"hooks":[1,2],"hooks":{"Stop":[{"hooks":[{"command":"x"}]}]},"a":1}`,
		`{"a":1,"hooks":{"Stop":[{"hooks":[{"command":"x"},{"command":"y"}],"hooks":[]}]}}`,
	} {
		f := file(t, store.HarnessCodex, before)
		if _, err := Install(f, "/h", false); err != nil {
			t.Fatal(before, err)
		}
		if on, err := Installed(f); err != nil || !on || !strings.Contains(readFile(t, f.Path), `"a":`) {
			t.Error(before, on, err)
		}
		if _, err := Install(f, "/new", false); err != nil {
			t.Fatal(before, err)
		}
	}
}

func randomValue(r *rand.Rand, depth int) any {
	switch kind := r.Intn(6); {
	case kind < 2 && depth > 0:
		out := map[string]any{}
		for range r.Intn(4) {
			out[string(rune('a'+r.Intn(5)))+`"\ `] = randomValue(r, depth-1)
		}
		return out
	case kind < 4 && depth > 0:
		out := []any{}
		for range r.Intn(4) {
			out = append(out, randomValue(r, depth-1))
		}
		return out
	case kind == 4:
		return json.Number(fmt.Sprint(r.Intn(5)))
	}
	return []any{"x,]}\"\\", "", true, nil}[r.Intn(4)]
}

// Whatever changes, the text says exactly that. Here nothing falls back to writing it all anew.
func TestAnyChangeOfAnyText(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := range 3000 {
		before, after := map[string]any{"k": randomValue(r, 4)}, map[string]any{"k": randomValue(r, 4)}
		raw, _ := json.Marshal(before)
		if i%2 == 0 {
			raw, _ = json.MarshalIndent(before, "", "\t")
		}
		out, err := merge(raw, scan(raw, 0), before, after)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := decode(out); err != nil || !reflect.DeepEqual(got, after) {
			t.Fatalf("%v\n%s\n%s", err, raw, out)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
