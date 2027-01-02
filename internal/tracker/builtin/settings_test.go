package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// with is the settings file's text with one more key.
func with(t *testing.T, text, key string, value any) string {
	t.Helper()
	all := map[string]any{}
	if err := json.Unmarshal([]byte(text), &all); err != nil {
		t.Fatal(err)
	}
	all[key] = value
	out, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSettingsAreReadAndSaved(t *testing.T) {
	t.Parallel()
	ctx, b := context.Background(), newBoards(t)
	b.add("shop", true)
	b.create("shop", "First")
	s := b.source()
	was, err := s.ReadSettings(ctx, "shop")
	if err != nil || was.Text == nil || was.Error != nil || was.Withheld != nil || was.Fixed["ids.prefix"] == "" {
		t.Fatalf("%+v %v", was, err)
	}
	next := with(t, *was.Text, "backup", map[string]any{"keep": 2})
	if revision, err := s.SaveSettings(ctx, "shop", next, was.Revision, true); err != nil || revision == "" {
		t.Fatal(revision, err)
	}
	if same, _ := s.ReadSettings(ctx, "shop"); same.Revision != was.Revision {
		t.Error("a check wrote the file")
	}
	revision, err := s.SaveSettings(ctx, "shop", next, was.Revision, false)
	now, _ := s.ReadSettings(ctx, "shop")
	if err != nil || now.Revision != revision || *now.Text != next {
		t.Fatalf("%+v %v", now, err)
	}
	if list, err := s.List(ctx, "shop", tracker.Query{}); err != nil || len(list.Items) != 1 {
		t.Errorf("%+v %v", list, err)
	}

	for name, one := range map[string]struct{ board, text, revision, code, key string }{
		"a bad value":        {"shop", with(t, next, "backup", map[string]any{"keep": -1}), revision, tracker.SettingsInvalid, "backup.keep"},
		"a board that moves": {"shop", with(t, next, "root", "/"), revision, tracker.SettingsInvalid, "root"},
		"an old revision":    {"shop", next, was.Revision, tracker.SettingsChanged, ""},
		"no such board":      {"other", next, revision, tracker.SettingsMissing, ""},
		"a path":             {"../shop", next, revision, tracker.SettingsMissing, ""},
		"an option":          {"--help", next, revision, tracker.SettingsMissing, ""},
	} {
		var refused *tracker.SettingsError
		if _, err := s.SaveSettings(ctx, one.board, one.text, one.revision, false); !errors.As(err, &refused) || refused.Code != one.code || refused.Key != one.key || refused.Message == "" {
			t.Errorf("%s: %+v %v", name, refused, err)
		}
	}
	if kept, _ := s.ReadSettings(ctx, "shop"); *kept.Text != next {
		t.Error("something refused was written")
	}
}

func TestTheBoardIsReadAgainAfterItsSettingsChanged(t *testing.T) {
	t.Parallel()
	ctx, b := context.Background(), newBoards(t)
	b.add("shop", true)
	// Also behind a link, as somebody can keep these files elsewhere.
	file, kept := filepath.Join(b.settings, "shop.json"), filepath.Join(b.folder, "kept.json")
	if err := errors.Join(os.Rename(file, kept), os.Symlink(kept, file)); err != nil {
		t.Fatal(err)
	}
	s := b.source()
	look := func() int {
		if _, err := s.List(ctx, "shop", tracker.Query{}); err != nil {
			t.Fatal(err)
		}
		runs := b.runs
		b.runs = 0
		return runs
	}
	look()
	if runs := look(); runs != 0 {
		t.Errorf("%d runs for the same", runs)
	}
	was, err := s.ReadSettings(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSettings(ctx, "shop", with(t, *was.Text, "components", map[string]any{"acronyms": []string{"pos"}}), was.Revision, false); err != nil {
		t.Fatal(err)
	}
	b.runs = 0
	if runs := look(); runs != 2 {
		t.Errorf("%d runs, and not one for the projects and one for the board", runs)
	}
}

func TestRefusedSettingsCanStillBeRead(t *testing.T) {
	t.Parallel()
	ctx, b := context.Background(), newBoards(t)
	root := b.add("shop", true)
	if err := os.WriteFile(filepath.Join(b.settings, "shop.json"), []byte(`{"root": "`+root+`", "typo": 1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := b.source()
	boards, err := s.Boards(ctx)
	if err != nil || len(boards) != 1 || !boards[0].Settings || !strings.Contains(boards[0].Problem, "typo") {
		t.Errorf("%+v %v", boards, err)
	}
	if found, err := s.ReadSettings(ctx, "shop"); err != nil || found.Error == nil || found.Error.Key != "typo" {
		t.Errorf("%+v %v", found, err)
	}
}

func TestTheSettingsOfAnotherProjectsBoardAreNotThere(t *testing.T) {
	t.Parallel()
	ctx, b := context.Background(), newBoards(t)
	mine, _ := b.add("shop", true), b.add("office", true)
	all := b.source()
	theirs, err := all.ReadSettings(ctx, "office")
	if err != nil {
		t.Fatal(err)
	}
	s := b.source()
	s.Owns = func(root string) bool { return root == mine }
	if _, err := s.ReadSettings(ctx, "shop"); err != nil {
		t.Error(err)
	}
	var refused *tracker.SettingsError
	if _, err := s.ReadSettings(ctx, "office"); !errors.As(err, &refused) || refused.Code != tracker.SettingsMissing {
		t.Error(err)
	}
	next := with(t, *theirs.Text, "backup", map[string]any{"keep": 2})
	for _, check := range []bool{true, false} {
		if _, err := s.SaveSettings(ctx, "office", next, theirs.Revision, check); !errors.As(err, &refused) || refused.Code != tracker.SettingsMissing {
			t.Error(err)
		}
	}
	if now, _ := all.ReadSettings(ctx, "office"); now.Revision != theirs.Revision {
		t.Error("the settings of another project were changed")
	}
}
