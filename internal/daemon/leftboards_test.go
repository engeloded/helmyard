package daemon

import (
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
)

func TestBoardsOfAProjectThatLeftAreNotSent(t *testing.T) {
	home := t.TempDir()
	c, err := config.Parse([]byte(`projects:
  own: {folder: ~/own, tasks: {mode: builtin}}
  left: {folder: ~/left, tasks: {mode: "off"}}
  inner: {folder: ~/left/inner, tasks: {mode: builtin}}
  silent: {folder: ~/silent}
`), filepath.Join(home, "config.yaml"), home)
	if err != nil {
		t.Fatal(err)
	}
	skips := leftBoards(c)
	for folder, want := range map[string]bool{
		"own": false, "left": true, "left/web": true, "left/inner": false, "silent": false, "elsewhere": false,
	} {
		if got := skips(filepath.Join(home, folder)); got != want {
			t.Errorf("%s: %v", folder, got)
		}
	}
}

func TestBoardsInAnyFolderOfAProjectCount(t *testing.T) {
	home := t.TempDir()
	c, err := config.Parse([]byte(`projects:
  own: {folder: ~/own, folders: [~/left/mine], tasks: {mode: builtin}}
  left: {folder: ~/left, folders: [~/more], tasks: {mode: "off"}}
`), filepath.Join(home, "config.yaml"), home)
	if err != nil {
		t.Fatal(err)
	}
	skips := leftBoards(c)
	for folder, want := range map[string]bool{"left/mine": false, "left/web": true, "more": true} {
		if got := skips(filepath.Join(home, folder)); got != want {
			t.Errorf("%s: %v", folder, got)
		}
	}
}
