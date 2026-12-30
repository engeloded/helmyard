package supervisor

import (
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

func TestFramedScreenChoiceChecksItsCaption(t *testing.T) {
	k := newTalk(t)
	const caption = "▔▔▔ Current settings apply to this report ▔"
	const question = "\n  What should happen next?\n\n  ❯ 1. Wait\n    2. Change settings\n\n  enter to confirm · esc to cancel\n"
	k.view = harness.Screen{Styled: "❯ Previous prompt\n  Earlier output…\n\n" + caption + question, Alternate: true, CursorHidden: true}
	screen, err := k.AgentScreen(ctx, k.row.ID)
	if err != nil || screen.Start || screen.Cut || screen.Text != caption+question || screen.StartupOptions == nil {
		t.Fatalf("framed choice: %+v, %v", screen, err)
	}
	seen := Seen{Text: screen.Text, Reading: screen.Reading}
	k.view.Styled = strings.Replace(k.view.Styled, "this report", "all reports", 1)
	if why, err := k.PressDialogKey(ctx, k.row.ID, "2", seen); why != store.RefusedQuestion || err != nil || len(k.keys) != 0 {
		t.Fatalf("changed caption: %q, %v; pressed %q", why, err, k.keys)
	}
	k.view.Styled = caption + question
	k.onKey = func(key string) error {
		if key == "Down" {
			k.view.Styled = strings.NewReplacer("❯ 1.", "  1.", "  2.", "❯ 2.", "this report", "all reports").Replace(k.view.Styled)
		}
		return nil
	}
	if why, err := k.PressDialogKey(ctx, k.row.ID, "2", seen); why != store.RefusedQuestion || err != nil || strings.Join(k.keys, " ") != "Down" {
		t.Fatalf("caption changed during selection: %q, %v; pressed %q", why, err, k.keys)
	}
}
