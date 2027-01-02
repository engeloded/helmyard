package daemon

import (
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/config"
)

func TestBoardsOfAProjectThatLeftAreNotSent(t *testing.T) {
	home := t.TempDir()
	c, err := config.Parse([]byte(`experimental: {tasks: true}
projects:
  own: {folder: ~/own, tasks: {mode: builtin}}
  left: {folder: ~/left, tasks: {mode: "off"}}
  inner: {folder: ~/left/inner, tasks: {mode: builtin}}
  held: {folder: ~/held, tasks: {mode: jira}}
  silent: {folder: ~/silent}
`), filepath.Join(home, "config.yaml"), home)
	if err != nil {
		t.Fatal(err)
	}
	skips := leftBoards(c)
	for folder, want := range map[string]bool{
		"own": false, "left": true, "left/web": true, "left/inner": false, "held": true, "silent": false, "elsewhere": false,
	} {
		if got := skips(filepath.Join(home, folder)); got != want {
			t.Errorf("%s: %v", folder, got)
		}
	}
}
