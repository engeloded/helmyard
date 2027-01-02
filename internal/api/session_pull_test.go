package api

import (
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestSessionPull(t *testing.T) {
	r, chats, _ := newChat(t)
	for _, id := range []string{"s1", "b"} {
		r.add(id, func(s *store.Session) { s.Cwd = t.TempDir() })
	}
	const path = "/api/sessions/s1/git/pull"
	const other = "/api/sessions/b/git/pull"
	const one = "https://github.com/example/shop/pull/1"
	const two = "https://github.com/example/shop/pull/2"
	file := chats.files["s1"]
	writeFile(t, file.Path, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"call","name":"Bash","input":{"command":"gh pr create"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"call","content":"`+one+`"}]}}
`)
	r.golden("GET", path, "", 200, `{"url":"`+one+`","source":"transcript"}`)
	first, err := r.store.SessionPull("s1")
	r.check(err)
	if first.URL.Valid || first.Scan == "" {
		t.Fatalf("expected a saved automatic checkpoint, got %+v", first)
	}
	r.golden("GET", path+"?agent=unrelated", "", 200, `{"url":"`+one+`","source":"transcript"}`)
	again, err := r.store.SessionPull("s1")
	r.check(err)
	if first != again {
		t.Fatal("an unchanged transcript changed its saved checkpoint")
	}
	r.golden("GET", other, "", 200, `{}`)
	r.golden("PUT", path, `{"url":"https://github.com.evil/example/shop/pull/1"}`, 400, `{"error":"enter a GitHub pull request URL"}`)
	r.golden("PUT", path, `{"url":"`+two+`"}`, 200, `{"url":"`+two+`","source":"manual"}`)
	r.golden("GET", path, "", 200, `{"url":"`+two+`","source":"manual"}`)
	r.golden("DELETE", path, "", 200, `{}`)
	r.golden("GET", path, "", 200, `{}`)
	r.golden("PUT", path, `{"url":"`+one+`"}`, 200, `{"url":"`+one+`","source":"manual"}`)
	r.golden("GET", other, "", 200, `{}`)
	r.golden("PUT", "/api/sessions/absent/git/pull", `{"url":"`+one+`"}`, 404, `{"error":"not found"}`)
}
