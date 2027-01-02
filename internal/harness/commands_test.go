package harness

import (
	"reflect"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestReadCommands(t *testing.T) {
	for name, tc := range map[string]struct {
		rt    store.Harness
		line  string
		want  []Command
		found bool
		fails bool
	}{
		"claude: something else first": {rt: store.HarnessClaude, line: `{"type":"system","subtype":"init"}`},
		"claude": {rt: store.HarnessClaude, line: `{"type":"control_response","response":{"subtype":"success","request_id":"commands","response":{"commands":[
			{"name":"compact","description":"Free up context","argumentHint":"<what to keep>"},{"name":"__own","description":"x"}]}}}`,
			want: []Command{{Name: "/compact", Description: "Free up context", Hint: "<what to keep>", Skill: true}}, found: true},
		"claude: an error":           {rt: store.HarnessClaude, line: `{"type":"control_response","response":{"subtype":"error","error":"no"}}`, fails: true},
		"claude: no JSON":            {rt: store.HarnessClaude, line: `oops`, fails: true},
		"codex: the answer before":   {rt: store.HarnessCodex, line: `{"id":1,"result":{"userAgent":"x"}}`},
		"codex: a message by itself": {rt: store.HarnessCodex, line: `{"method":"remoteControl/status","params":{}}`},
		"codex": {rt: store.HarnessCodex, line: `{"id":2,"result":{"data":[{"cwd":"/w","skills":[{"name":"plan","description":"Plan it","enabled":true},{"name":"off","enabled":false}]}]}}`,
			want: []Command{{Name: "$plan", Description: "Plan it", Skill: true}}, found: true},
		"codex: an error": {rt: store.HarnessCodex, line: `{"id":2,"error":{"code":1,"message":"no"}}`, fails: true},
	} {
		got, found, err := Commands(tc.rt).Read([]byte(tc.line))
		if !reflect.DeepEqual(got, tc.want) || found != tc.found || (err != nil) != tc.fails {
			t.Errorf("%s: %+v %v %v", name, got, found, err)
		}
	}
}
