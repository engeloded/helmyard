package main

import (
	"fmt"
	"strings"
)

const (
	quietEdge = 4 // light squares on each side, without which a camera may not find the code
	// The darkest and the lightest of the 256 colours. The first sixteen are whatever the theme of the
	// terminal makes of them.
	black, white = 16, 231
	maxSquares   = 177 // of the largest QR code there is
)

// picture draws the squares dark on light, two rows in each line of half blocks: the upper one is the
// colour of the letter, the lower one that behind it. It also returns how many columns it takes. It is
// false for rows that are no square of 0 and 1.
func picture(squares []string) (string, int, bool) {
	n := len(squares)
	if n == 0 || n > maxSquares {
		return "", 0, false
	}
	for _, row := range squares {
		if len(row) != n || strings.Trim(row, "01") != "" {
			return "", 0, false
		}
	}
	width := n + 2*quietEdge
	colour := func(x, y int) int {
		x, y = x-quietEdge, y-quietEdge
		if x >= 0 && x < n && y >= 0 && y < n && squares[y][x] == '1' {
			return black
		}
		return white
	}
	var out strings.Builder
	for y := 0; y < width; y += 2 {
		above, below := -1, -1 // every line sets both colours anew
		for x := range width {
			if top := colour(x, y); top != above {
				above = top
				fmt.Fprintf(&out, "\x1b[38;5;%dm", top)
			}
			if bottom := colour(x, y+1); bottom != below {
				below = bottom
				fmt.Fprintf(&out, "\x1b[48;5;%dm", bottom)
			}
			out.WriteString("▀")
		}
		out.WriteString("\x1b[0m\n")
	}
	return out.String(), width, true
}
