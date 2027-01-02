package doctor_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/doctor"
)

func TestTheScreenShowsNoKeys(t *testing.T) {
	// Put together here, so that no scanner takes this file for one that holds keys.
	secret := "sk-" + "ant-api03-Qw3rTyUiOpAsDfGhJkLz-xCvB"
	odd := "correct horse/battery"
	for name, text := range map[string]string{
		"whole":        "using " + secret + " now",
		"end":          "Detected a custom API key: sk-ant-..." + secret[len(secret)-20:],
		"short end":    "key ending in " + secret[len(secret)-4:],
		"start":        "key " + secret[:14] + "****",
		"broken":       "| " + secret[:20] + "\n| " + secret[20:],
		"hidden parts": "key " + secret[:9] + "\u200b" + secret[9:],
		"odd":          "it is " + odd + ".",
		"odd end":      "it ends in " + odd[len(odd)-7:],
	} {
		shown := strings.Join(doctor.Screen(text, []string{secret, odd, ""}), "\n")
		for _, whole := range []string{secret, odd} {
			for i := 0; i+6 <= len(whole); i++ {
				if strings.Contains(shown, whole[i:i+6]) {
					t.Errorf("%s: %q shows %q", name, shown, whole[i:i+6])
				}
			}
		}
		if strings.Contains(shown, "xCvB") || !strings.Contains(shown, "[redacted]") {
			t.Errorf("%s: %q", name, shown)
		}
	}
	// Keys that nobody told of.
	for _, key := range []string{"sk-" + "proj-abcdefgh", "sk-" + "ant-...Zx9Q", "gh" + "p_abcdefghijkl", "AK" + "IAABCDEFGHIJKL",
		"0123456789abcdef0123456789abcdef", "OTHER_API_KEY=hunter22", `"token": "hunter22"`, "Bearer hunter22", "****Zx9Q", "...Zx9Q",
		"ey" + "Jabc.def.ghi", "-----BEGIN PRIVATE" + " KEY-----\nabc\n-----END PRIVATE" + " KEY-----"} {
		shown := strings.Join(doctor.Screen("see "+key+" end", nil), "\n")
		if !strings.Contains(shown, "[redacted]") || !strings.HasSuffix(shown, " end") {
			t.Errorf("%q", shown)
		}
		for _, part := range []string{"hunter22", "Zx9Q", "abc", "ABCDEF", "0123"} {
			if strings.Contains(shown, part) {
				t.Errorf("%q shows %q", shown, part)
			}
		}
	}
}

func TestTheScreenStaysReadable(t *testing.T) {
	text := "Do you trust the files in this folder?\x1b\n\n  /home/someone/code/a-project  \nInvalid API key · Please run /login\nclaude-opus-4-5-20251101\nLoading...\n1. Yes"
	want := "Do you trust the files in this folder?|  /home/someone/code/a-project|Invalid API key · Please run /login|claude-opus-4-5-20251101|Loading...|1. Yes"
	if got := strings.Join(doctor.Screen(text, []string{"another-secret-0123"}), "|"); got != want {
		t.Errorf("%q", got)
	}
	var many strings.Builder
	for i := range 50 {
		fmt.Fprintf(&many, "line %d\n", i)
	}
	if got := doctor.Screen(many.String(), nil); len(got) != 20 || got[19] != "line 49" {
		t.Errorf("%q", got)
	}
	if got := doctor.Screen("", nil); len(got) != 0 {
		t.Errorf("%q", got)
	}
}
