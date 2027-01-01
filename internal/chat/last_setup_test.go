package chat

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// lineAt is a line of Claude at that minute, without a time for a negative one.
func lineAt(minute int, fields string) string {
	if minute < 0 {
		return "{" + fields + "}"
	}
	return fmt.Sprintf(`{"timestamp":"2026-01-02T03:%02d:00Z",%s}`, minute, fields)
}

func modeLine(mode string) string {
	return lineAt(-1, `"type":"permission-mode","permissionMode":"`+mode+`"`)
}

func promptIn(minute int, mode string) string {
	return lineAt(minute, `"type":"user","permissionMode":"`+mode+`","message":{"content":"Hi"}`)
}

func answerOf(minute int, model, effort string) string {
	return lineAt(minute, `"type":"assistant","effort":"`+effort+`","message":{"model":"`+model+`","content":[]}`)
}

// toldOf is a command of the user and what Claude printed.
func toldOf(minute int, name, args, printed string) string {
	return lineAt(minute, `"type":"user","message":{"content":"<command-name>/`+name+`</command-name>\n<command-message>`+name+`</command-message>\n<command-args>`+args+`</command-args>"}`) + "\n" +
		lineAt(minute, `"type":"user","message":{"content":"<local-command-stdout>`+printed+`</local-command-stdout>"}`)
}

func TestLastSetup(t *testing.T) {
	claude, codex := runtime.TranscriptFormatClaude, runtime.TranscriptFormatCodex
	const opus, sonnet = "claude-opus-5-6", "claude-sonnet-4-6"
	codexAt := func(minute int, kind, rest string) string {
		return fmt.Sprintf(`{"timestamp":"2026-01-02T03:%02d:00Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol","reasoning_effort":"low","approval_policy":"on-request","approvals_reviewer":"user","permission_profile":{"type":"managed"},"sandbox_policy":{"type":%q}%s}}}`, minute, kind, rest)
	}
	for name, tc := range map[string]struct {
		format runtime.TranscriptFormat
		lines  []string
		want   LastSetup
	}{
		"a mode that a message was sent in": {claude, []string{promptIn(6, "default"), answerOf(7, opus, "high"), promptIn(8, "plan")}, LastSetup{Mode: "plan mode", Effort: "high"}},
		"a mode noted as Claude ended":      {claude, []string{promptIn(6, "default"), answerOf(7, opus, "high"), modeLine("acceptEdits")}, LastSetup{Mode: "accept edits", Effort: "high"}},
		"a mode without a time":             {claude, []string{promptIn(1, "plan"), answerOf(2, opus, "high"), modeLine("auto")}, LastSetup{Mode: "auto mode", ModeUnsure: true}},
		"a mode that is not known":          {claude, []string{promptIn(6, "plan"), promptIn(7, "someday")}, LastSetup{Mode: "someday"}},
		"all from before it started":        {claude, []string{promptIn(1, "plan"), answerOf(2, opus, "high"), toldOf(3, "model", "opus", "Set model to `Opus 5.6` for this session only")}, LastSetup{}},
		"an effort by command":              {claude, []string{answerOf(6, opus, "high"), toldOf(7, "effort", "low", "Set effort level to low (saved as your default for new sessions): Quick")}, LastSetup{Effort: "low"}},
		"another model by itself":           {claude, []string{answerOf(6, opus, "high"), answerOf(7, sonnet, "high")}, LastSetup{Effort: "high"}},
		"an error and a subagent": {claude, []string{promptIn(6, "plan"), answerOf(6, opus, "high"), answerOf(7, claudeSynthetic, ""),
			lineAt(8, `"type":"assistant","isSidechain":true,"effort":"low","message":{"model":"claude-haiku-5-5","content":[]}`)}, LastSetup{Mode: "plan mode", Effort: "high"}},
		"a model by name":        {claude, []string{toldOf(6, "model", "opus[1m]", "Set model to `Opus 5.6` and saved as your default for new sessions")}, LastSetup{Chosen: &ChosenModel{Asked: "opus[1m]", Name: "Opus 5.6", Window: runtime.WindowUsual}}},
		"the default":            {claude, []string{toldOf(6, "model", "", "Set model to `Opus 5.6 (default)` and saved as your default for new sessions")}, LastSetup{Chosen: &ChosenModel{Usual: true, Name: "Opus 5.6", Window: runtime.WindowUsual}}},
		"a model not taken":      {claude, []string{toldOf(6, "model", "", "Kept model as `Opus 5.6`")}, LastSetup{}},
		"a model in the menu":    {claude, []string{toldOf(6, "model", "haiku", "Set model to `Haiku 5.5`"), toldOf(7, "model", "", "Set model to `Sonnet 4.6 (1M context)` for this session only with `low` effort"), promptIn(8, "plan"), answerOf(8, sonnet, "low")}, LastSetup{Mode: "plan mode", Effort: "low", Chosen: &ChosenModel{Name: "Sonnet 4.6", Window: runtime.WindowLarger, ID: sonnet}}},
		"a model with no answer": {claude, []string{promptIn(6, "plan"), answerOf(6, opus, "high"), toldOf(7, "model", "", "Set model to `Sonnet 4.6` for this session only")}, LastSetup{Mode: "plan mode", Effort: "high", Chosen: &ChosenModel{Name: "Sonnet 4.6", Window: runtime.WindowUsual}}},
		"codex":                  {codex, []string{codexTurn, codexAt(6, "workspace-write", "")}, LastSetup{Mode: "workspace access, asks first", Effort: "low", ModelID: "gpt-6.2-sol"}},
		"codex with a plan":      {codex, []string{codexAt(6, "read-only", `,"collaboration_mode":{"mode":"plan"}`)}, LastSetup{Mode: "read only, asks first", Effort: "low", ModelID: "gpt-6.2-sol"}},
		"codex from before":      {codex, []string{codexTurn}, LastSetup{}},
	} {
		t.Run(name, func(t *testing.T) {
			file := transcriptOf(t, tc.format, strings.Join(tc.lines, "\n")+"\n"+`{"type":"half`)
			file.Started = time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)
			got, err := ReadLastSetup(file, false)
			if got.Chosen != nil {
				if got.Chosen.At.Before(file.Started) {
					t.Errorf("chosen at %v", got.Chosen.At)
				}
				got.Chosen.At = time.Time{}
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%+v (chosen %+v), %v\nwant %+v (chosen %+v)", got, got.Chosen, err, tc.want, tc.want.Chosen)
			}
			if quick, err := ReadLastSetup(file, true); err != nil || quick.Mode != tc.want.Mode || quick.ModeUnsure != tc.want.ModeUnsure {
				t.Errorf("only the mode: %+v, %v", quick, err)
			}
		})
	}
}

// What is from before the agent was started is not read, whatever it is about: there can be a lot of it.
func TestLastSetupStopsAtTheStart(t *testing.T) {
	old := toldOf(-1, "model", "haiku", "Set model to `Haiku 5.5`") // without a time nothing tells its age
	for name, before := range map[string]string{
		"an answer":  answerOf(4, "claude-opus-5-6", "high"),
		"a snapshot": lineAt(4, `"type":"progress","data":{"timestamp":"2026-01-02T03:09:00Z"}`),
	} {
		file := transcriptOf(t, runtime.TranscriptFormatClaude, strings.Join([]string{old, before, promptIn(6, "plan"), answerOf(6, "claude-opus-5-6", "low")}, "\n")+"\n")
		file.Started = time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)
		if got, err := ReadLastSetup(file, false); err != nil || got.Chosen != nil || got.Effort != "low" {
			t.Errorf("%s: %+v (chosen %+v), %v", name, got, got.Chosen, err)
		}
	}
	// A time within a line is not that of the line.
	file := transcriptOf(t, runtime.TranscriptFormatClaude, strings.Join([]string{toldOf(6, "model", "haiku", "Set model to `Haiku 5.5`"),
		lineAt(-1, `"type":"file-history-snapshot","snapshot":{"timestamp":"2026-01-02T03:01:00Z"}`), promptIn(7, "plan"), answerOf(7, "claude-haiku-5-5", "low")}, "\n")+"\n")
	file.Started = time.Date(2026, 1, 2, 3, 5, 0, 0, time.UTC)
	if got, err := ReadLastSetup(file, false); err != nil || got.Chosen == nil || got.Chosen.Asked != "haiku" {
		t.Errorf("%+v, %v", got, err)
	}
}

// Lines are found wherever the parts end that the file is read in.
func TestLinesFromTheEnd(t *testing.T) {
	want := []string{"one", strings.Repeat("long", 30), "", "three"}
	for chunk := int64(1); chunk < 12; chunk++ {
		r, err := open(transcriptOf(t, runtime.TranscriptFormatClaude, strings.Join(want, "\n")+"\n"), limits{read: 1 << 20, chunk: chunk})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		err = r.eachBack(func(raw []byte) bool { got = append([]string{string(raw)}, got...); return true })
		if r.f.Close(); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%d at a time: %q, %v", chunk, got, err)
		}
	}
}
