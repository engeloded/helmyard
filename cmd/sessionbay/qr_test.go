package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/remote"
)

var colours = regexp.MustCompile("^\x1b\\[38;5;(16|231)m\x1b\\[48;5;(16|231)m|^\x1b\\[38;5;(16|231)m|^\x1b\\[48;5;(16|231)m")

// decode reads the drawn half blocks back as rows of squares.
func decode(t *testing.T, picture string) []string {
	t.Helper()
	var rows []string
	for _, line := range strings.Split(strings.TrimSuffix(picture, "\n"), "\n") {
		line, ok := strings.CutSuffix(line, "\x1b[0m")
		if !ok {
			t.Fatalf("no reset at the end of %q", line)
		}
		fg, bg := "", ""
		var top, bottom strings.Builder
		for line != "" {
			if m := colours.FindStringSubmatch(line); m != nil {
				if v := m[1] + m[3]; v != "" { // the letter's colour
					fg = v
				}
				if v := m[2] + m[4]; v != "" {
					bg = v
				}
				line = line[len(m[0]):]
				continue
			}
			rest, ok := strings.CutPrefix(line, "▀")
			if !ok || fg == "" || bg == "" {
				t.Fatalf("no half block with both colours at %q", line)
			}
			line = rest
			for at, colour := range map[*strings.Builder]string{&top: fg, &bottom: bg} {
				n, _ := strconv.Atoi(colour)
				at.WriteByte(map[bool]byte{true: '1', false: '0'}[n == 16])
			}
		}
		rows = append(rows, top.String(), bottom.String())
	}
	return rows
}

func TestPictureIsTheSquaresWithTheirEdge(t *testing.T) {
	real, err := remote.Squares("https://h.example.com/login#ABCD-EFGH")
	if err != nil {
		t.Fatal(err)
	}
	for _, squares := range [][]string{{"1"}, {"10", "01"}, {"101", "010", "111"}, real} {
		picture, width, ok := picture(squares)
		if !ok || width != len(squares)+8 {
			t.Fatalf("%v: %d %v", squares, width, ok)
		}
		light := strings.Repeat("0", width)
		want := []string{light, light, light, light}
		for _, row := range squares {
			want = append(want, "0000"+row+"0000")
		}
		want = append(want, light, light, light, light)
		if len(want)%2 == 1 {
			want = append(want, light)
		}
		if got := decode(t, picture); !slices.Equal(got, want) {
			t.Errorf("%v:\n%s", squares, strings.Join(got, "\n"))
		}
	}
}

func TestPictureOfNoSquares(t *testing.T) {
	for _, squares := range [][]string{nil, {""}, {"11"}, {"1", "1"}, {"10", "0"}, {"1\x1b", "00"}} {
		if _, _, ok := picture(squares); ok {
			t.Errorf("%q is drawn", squares)
		}
	}
}

func TestRemoteQR(t *testing.T) {
	const own = `POST /api/login/code {"origin":"https://own.example.com"}`
	for _, c := range []struct {
		name   string
		typed  *string
		width  int
		args   []string
		status string
		code   int
		asked  []string
		drawn  bool
		said   []string
	}{
		{name: "drawn", width: 80, status: allSet, code: exitOK, asked: []string{postCode}, drawn: true,
			said: []string{"ABCD-EFGH", "until", "https://h.example.com/login#ABCD-EFGH"}},
		{name: "a terminal that tells no width", width: 0, status: allSet, code: exitOK, asked: []string{postCode}, drawn: true},
		{name: "just fits", width: 11, status: allSet, code: exitOK, asked: []string{postCode}, drawn: true},
		{name: "too narrow", width: 10, status: allSet, code: exitOK, asked: []string{postCode},
			said: []string{"10 columns", "11", "ABCD-EFGH", "login#"}},
		{name: "no terminal", width: -1, status: allSet, code: exitOK, asked: []string{postCode}, said: []string{"ABCD-EFGH", "login#"}},
		{name: "chosen", typed: say("9\n1\n"), width: 80, status: twoSet, code: exitOK, asked: []string{own}, drawn: true},
		{name: "none chosen", typed: say("\n"), width: 80, status: twoSet, code: exitOK},
		{name: "cannot choose", width: -1, status: twoSet, code: exitFailed,
			said: []string{"https://own.example.com", "https://h.example.com"}},
		{name: "named", width: -1, args: []string{"HTTPS://Own.example.com/"}, status: twoSet, code: exitOK, asked: []string{own}},
		{name: "another", width: -1, args: []string{"https://else.example.com"}, status: twoSet, code: exitFailed,
			said: []string{"https://own.example.com"}},
		{name: "none", width: 80, status: nothingSet, code: exitFailed, said: []string{"sessionbay remote"}},
		{name: "not in force", width: 80, status: `{"way":"other","origin":"https://h.example.com","origins":[]}`, code: exitFailed,
			said: []string{"restart"}},
		{name: "two", width: 80, args: []string{"a", "b"}, status: twoSet, code: exitUsage},
	} {
		d := remoteIn(t, &remoteFake{status: c.status}, c.typed, c.width)
		code, out := command(append([]string{"remote", "qr"}, c.args...)...)
		if code != c.code || !slices.Equal(d.asked, c.asked) || strings.Contains(out, "▀") != c.drawn ||
			!c.drawn && strings.Contains(out, "\x1b") {
			t.Errorf("%s: %d %q\n%q", c.name, code, d.asked, out)
		}
		for _, said := range c.said {
			if !strings.Contains(out, said) {
				t.Errorf("%s: no %q in %q", c.name, said, out)
			}
		}
	}
}
