package pullurl

import "testing"

func TestCanonical(t *testing.T) {
	const want = "https://github.com/sample/my.repo/pull/42"
	if got := Canonical(" https://github.com/SAMPLE/My.Repo/pull/42/ "); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := Canonical("https://GitHub.com/sample/my.repo/pull/42?tab=conversation#discussion"); got != want {
		t.Errorf("pasted GitHub URL: got %q, want %q", got, want)
	}
	for _, bad := range []string{
		"http://github.com/sample/my.repo/pull/42",
		"https://github.com.evil.test/sample/my.repo/pull/42",
		"https://github.com@evil.test/sample/my.repo/pull/42",
		"https://github.com/sample/../pull/42",
		"https://github.com/sample/%2e%2e/pull/42",
		"https://github.com/sample/my.repo/issues/42",
		"https://github.com/sample/my.repo/pull/42\nother output",
	} {
		if got := Canonical(bad); got != "" {
			t.Errorf("accepted %q as %q", bad, got)
		}
	}
}
