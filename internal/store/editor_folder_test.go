package store

import (
	"path/filepath"
	"testing"
)

func TestEditorFolderChoice(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec(`INSERT INTO sessions(id,agent,harness,permission_mode,cwd,tmux_session,state,created_at,updated_at)
		VALUES('a','a','claude','ask','/w','t','dead','2030-01-01T00:00:00Z','2030-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	is := func(want string) {
		t.Helper()
		if got, err := s.EditorFolder("a"); err != nil || got != want {
			t.Errorf("%q %v, want %q", got, err, want)
		}
	}
	is("")
	for _, folder := range []string{"/w/one", "/w/two", "", "/w/three"} {
		if err := s.SetEditorFolder("a", folder); err != nil {
			t.Fatal(err)
		}
		is(folder)
	}
	if err := s.SetEditorFolder("nothing", "/w"); err == nil {
		t.Error("a session that is not there")
	}
	if _, err := s.db.Exec(`DELETE FROM sessions WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	is("")
}
