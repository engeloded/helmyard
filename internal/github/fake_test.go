package github

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGH is a gh of the test's own: it prints the answer of a file and ends with a code. No test can
// find the real one, since the Client is always given its program.
type fakeGH struct{ dir, program string }

const script = `#!/bin/sh
dir=$(dirname "$0")
n=$(($(cat "$dir/calls" 2>/dev/null || echo 0) + 1))
echo $n >"$dir/calls"
cat >"$dir/in.$n"
echo "$@" >"$dir/args"
env >"$dir/env"
pwd >"$dir/pwd"
[ -f "$dir/sleep" ] && { sleep 30 & echo $! >"$dir/child"; wait; }
if [ -f "$dir/answer.$n" ]; then cat "$dir/answer.$n"
elif grep -q '"ids"' "$dir/in.$n" && [ -f "$dir/details" ]; then cat "$dir/details"
else cat "$dir/answer" 2>/dev/null; fi
cat "$dir/stderr" >&2 2>/dev/null
exit $(cat "$dir/code.$n" 2>/dev/null || cat "$dir/code" 2>/dev/null || echo 0)
`

func newFake(t *testing.T) *fakeGH {
	t.Helper()
	f := &fakeGH{dir: t.TempDir()}
	f.program = filepath.Join(f.dir, "gh")
	if err := os.WriteFile(f.program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fakeGH) write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeGH) read(name string) string {
	raw, _ := os.ReadFile(filepath.Join(f.dir, name))
	return strings.TrimSpace(string(raw))
}

func (f *fakeGH) reset() {
	for _, pattern := range []string{"calls", "in.*", "answer*", "details", "code*", "stderr", "sleep"} {
		found, _ := filepath.Glob(filepath.Join(f.dir, pattern))
		for _, file := range found {
			_ = os.Remove(file)
		}
	}
}

func (f *fakeGH) client(env ...string) *Client {
	return &Client{
		Program: func() (string, error) { return f.program, nil },
		Env:     func() []string { return append([]string{"PATH=/usr/bin:/bin"}, env...) },
		Dir:     f.dir,
	}
}

func http200(body string) string {
	return "HTTP/2.0 200 OK\r\nContent-Type: application/json\r\n\r\n" + body
}

func marshal(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

// list is the answer to the first query.
func list(login string, total int, ids []string, reviews ...node) string {
	var nodes []map[string]any
	for _, id := range ids {
		nodes = append(nodes, map[string]any{"id": id, "repository": map[string]any{"isArchived": strings.HasPrefix(id, "OLD")}})
	}
	return http200(marshal(map[string]any{"data": map[string]any{
		"rateLimit": map[string]any{"remaining": 4000},
		"viewer":    map[string]any{"login": login, "pullRequests": map[string]any{"totalCount": total, "nodes": nodes}},
		"asked":     map[string]any{"issueCount": len(reviews), "nodes": reviews},
	}}))
}

// details is the answer of a batch.
func details(remaining int, nodes ...node) string {
	return http200(marshal(map[string]any{"data": map[string]any{"rateLimit": map[string]any{"remaining": remaining}, "nodes": nodes}}))
}

func named(n node, i int) node {
	n.ID, n.Number = fmt.Sprintf("PR_%d", i), i
	return n
}
