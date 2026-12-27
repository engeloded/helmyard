package harness

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// sidePaneScreens are real ones: of each the end, with the cursor counted from its first row.
func sidePaneScreens(t *testing.T) map[string]Screen {
	t.Helper()
	raw, err := os.ReadFile("../supervisor/testdata/side_pane_screens.txt")
	if err != nil {
		t.Fatal(err)
	}
	views := map[string]Screen{}
	for _, screen := range strings.Split(string(raw), "=== ")[1:] {
		head, styled, _ := strings.Cut(screen, "\n")
		var name string
		view := Screen{Styled: styled}
		if _, err := fmt.Sscan(head, &name, &view.CursorX, &view.CursorY); err != nil {
			t.Fatal(err)
		}
		views[name] = view
	}
	return views
}

// inSidePane tells of which recorded screens the cursor is in the pane.
func inSidePane(name string) bool {
	return name == "comment-200" || strings.HasPrefix(name, "codex-focused-")
}

// column returns the rows of a recorded screen as its agent drew them, up to the known column of
// the pane, and the rows of the pane.
func column(v Screen, at int) (own, pane []string) {
	rows := (Screen{Styled: strings.TrimSuffix(v.Styled, "\n")}).Rows()
	for _, row := range rows {
		cells, cut := 0, len(row)
		for i, r := range row {
			if cells == at && r == sideBar {
				cut = i
				break
			}
			least, most := cellsOf(r)
			if r == '✅' {
				least = most
			}
			cells += least
		}
		own = append(own, strings.TrimRight(row[:cut], " "))
		pane = append(pane, strings.TrimLeft(row[cut:], "│ "))
	}
	return own, pane
}

func TestWithoutSidePane(t *testing.T) {
	columns := map[string]int{"119": 66, "120": 66, "130": 86, "200": 133}
	screens := sidePaneScreens(t)
	if len(screens) != 19 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, view := range screens {
		t.Run(name, func(t *testing.T) {
			view.Styled = strings.TrimSuffix(view.Styled, "\n")
			got := WithoutSidePane(view)
			if inSidePane(name) {
				if got != (Screen{Side: SideFocused}) {
					t.Fatalf("got %+v", got)
				}
				return
			}
			want, pane := column(view, columns[name[strings.LastIndex(name, "-")+1:]])
			if !slices.ContainsFunc(pane, func(row string) bool { return row != "" }) {
				t.Fatal("it was recorded without a pane")
			}
			rows := got.Rows()
			for i := range rows {
				rows[i] = strings.TrimRight(rows[i], " ")
			}
			if !slices.Equal(rows, want) || got.CursorX != view.CursorX || got.CursorY != view.CursorY {
				t.Fatalf("got\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
			}
			if again := WithoutSidePane(got); again != got {
				t.Error("a screen without a pane was cut")
			}
		})
	}
}
