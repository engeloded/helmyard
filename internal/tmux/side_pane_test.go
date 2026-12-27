package tmux

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestViewIsWithoutTheAgentsSidePane(t *testing.T) {
	raw, err := os.ReadFile("../supervisor/testdata/side_pane_screens.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, screen, _ := strings.Cut(string(raw), "=== permission-wide-120 ")
	screen, _, _ = strings.Cut(screen, "=== ")
	head, styled, _ := strings.Cut(screen, "\n")
	var x, y int
	if _, err := fmt.Sscan(head, &x, &y); err != nil {
		t.Fatal(err)
	}
	shown := filepath.Join(t.TempDir(), "screen")
	text := strings.TrimSuffix(styled, "\n") + fmt.Sprintf("\x1b[%d;%dH", y+1, x+1)
	if err := os.WriteFile(shown, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.run("new-session", "-d", "-x", "120", "-y", "45", "-s", "agent", `LC_ALL=C.UTF-8 cat '`+shown+`'; exec sleep 60`)
	id := r.run("display-message", "-p", "-t", exactPane("agent"), "#{pane_id}")
	r.wait("the dialog without the pane", func() bool {
		view, err := r.View(context.Background(), Pane{ID: id})
		rows := strings.Join(view.Rows(), "\n")
		return err == nil && strings.Contains(rows, " ❯ 1. Yes") && strings.HasSuffix(strings.TrimRight(rows, " \n"), "esc to cancel")
	})
}
